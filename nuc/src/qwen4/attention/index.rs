//! Qwen4 text QSA. Keep KV in chronological order. Select complete blocks
//! with one pooled key each and leave the partial tail unmasked.
use super::{math, parallel, Result, Weights, MAX_CTX};
use alloc::{vec, vec::Vec};

mod probe;
pub(super) use probe::check_qsa;
#[cfg(target_arch = "x86_64")]
mod wide;

pub(super) const GROUP: usize = 4;
const DIM: usize = 128;
pub(super) type PooledKey = [f32; DIM];
const HEADS: usize = 4;
type Query = [f32; HEADS * DIM];
const KEEP: usize = 512;
pub(super) const DENSE: usize = GROUP * (KEEP + 1) - 1;
const BLOCKS: usize = MAX_CTX / GROUP;
const _: () = assert!(MAX_CTX % GROUP == 0 && BLOCKS > KEEP);

pub(in crate::qwen4) struct Index {
    pub(in crate::qwen4) enabled: bool,
    pooled: Vec<[f32; DIM]>,
    order: Vec<(f32, usize)>,
    keep: Vec<bool>,
}

impl Index {
    // A speculative suffix can complete and normalize a partially accumulated
    // block. Restore the exact partial sum. All newly started blocks will be
    // overwritten from their first row, and each query recomputes the mask.
    pub(super) fn partial(&self, end: usize) -> Option<&PooledKey> {
        (self.enabled && end % GROUP != 0).then(|| &self.pooled[end / GROUP])
    }

    pub(super) fn rewind(&mut self, end: usize, key: &PooledKey) {
        if self.enabled && end % GROUP != 0 {
            self.pooled[end / GROUP] = *key;
        }
    }

    pub(super) fn fixture(&mut self, len: usize) -> Result<()> {
        self.enabled = len > DENSE;
        if self.enabled {
            let mut query = [0.; HEADS * DIM];
            query[0] = 1.;
            for (i, key) in self.pooled.iter_mut().enumerate() {
                key.fill(0.);
                key[0] = ((i * 617) % BLOCKS) as f32;
            }
            self.rank(len / GROUP, &query, None)?;
            let n = len / GROUP;
            if self.keep[..n].iter().filter(|&&b| b).count() != KEEP {
                return Err("Q4 index budget");
            }
        }
        Ok(())
    }

    pub(super) fn new() -> Self {
        Self {
            enabled: false,
            pooled: vec![[0.; DIM]; BLOCKS],
            order: Vec::with_capacity(BLOCKS),
            keep: vec![false; BLOCKS],
        }
    }

    pub(super) fn update(
        &mut self,
        w: &mut impl Weights,
        layer: usize,
        pos: usize,
        x: &[f32],
    ) -> Result<()> {
        if !self.enabled {
            return if pos < DENSE {
                Ok(())
            } else {
                Err("Q4 missing long history")
            };
        }
        let mut key = [0.; DIM];
        w.mv(layer, "indexer.k_proj.weight", 0, x, &mut key)?;
        let slot = &mut self.pooled[pos / GROUP];
        if pos % GROUP == 0 {
            *slot = key;
        } else {
            for (a, b) in slot.iter_mut().zip(key) {
                *a += b;
            }
        }
        let mut scale = [0.; DIM];
        if (pos + 1) % GROUP == 0 {
            for v in slot.iter_mut() {
                *v *= 0.25;
            }
            w.read(layer, "indexer.k_norm.weight", 0, &mut scale)?;
            math::rms(slot, &scale);
            math::rope(slot, pos + 1 - GROUP);
        }
        if pos < DENSE {
            return Ok(());
        }
        let mut query = [0.; HEADS * DIM];
        w.mv(layer, "indexer.q_proj.weight", 0, x, &mut query)?;
        w.read(layer, "indexer.q_norm.weight", 0, &mut scale)?;
        for q in query.chunks_exact_mut(DIM) {
            math::rms(q, &scale);
            math::rope(q, pos);
        }
        self.rank((pos + 1) / GROUP, &query, w.work())
    }

    fn rank(&mut self, count: usize, query: &Query, run: Option<&parallel::Run>) -> Result<()> {
        let start = parallel::ticks();
        let scale = 1.0 / math::sqrt(DIM as f32);
        let keys = &self.pooled[..count];
        if let Some(r) = run.filter(|r| r.qsa() & 1 != 0) {
            // Split by complete keys. Write results at chronological offsets
            // so equal-score heap comparisons see exactly the scalar order.
            self.order.resize(count, (0., 0));
            #[cfg(target_arch = "x86_64")]
            let simd = r.simd();
            r.split(&mut self.order, 1, |_lane, first, rows| {
                let keys = &keys[first..][..rows.len()];
                #[cfg(target_arch = "x86_64")]
                if simd {
                    return wide::scores(_lane, query, keys, first, rows, scale);
                }
                for (i, (key, row)) in keys.iter().zip(rows).enumerate() {
                    *row = (scalar(query, key, scale)?, first + i);
                }
                Ok(())
            })?;
        } else {
            self.order.clear();
            for (id, key) in keys.iter().enumerate() {
                self.order.push((scalar(query, key, scale)?, id));
            }
        }
        if let Some(r) = run {
            r.record_qsa(0, start);
        }
        let start = parallel::ticks();
        super::super::rank::blocks(&mut self.order, KEEP);
        self.keep[..count].fill(false);
        for &(_, id) in &self.order[..KEEP] {
            self.keep[id] = true;
        }
        if let Some(r) = run {
            r.record_qsa(1, start);
        }
        Ok(())
    }

    pub(super) fn selected(&self, len: usize) -> Option<&[bool]> {
        (self.enabled && len > DENSE).then(|| &self.keep[..len / GROUP])
    }

    pub(super) fn mask(&self, dots: &mut [f32]) {
        if self.enabled && dots.len() > DENSE {
            for (block, &keep) in dots.chunks_exact_mut(GROUP).zip(&self.keep) {
                if !keep {
                    block.fill(f32::NEG_INFINITY);
                }
            }
        }
    }
}

fn scalar(query: &Query, key: &[f32; DIM], scale: f32) -> Result<f32> {
    let mut score = 0.;
    for head in query.chunks_exact(DIM) {
        let dot = math::dot(head, key);
        if !dot.is_finite() {
            return Err("Q4 invalid index dot");
        }
        score = math::fma(dot.max(0.), scale, score);
    }
    if !score.is_finite() {
        return Err("Q4 invalid index score");
    }
    Ok(score)
}

#[cfg(test)]
mod tests {
    use super::*;

    struct Input(f32);
    impl Weights for Input {
        fn read(&self, _: usize, _: &str, _: usize, dst: &mut [f32]) -> Result<()> {
            dst.fill(1.);
            Ok(())
        }
        fn mv(&mut self, _: usize, _: &str, _: usize, _: &[f32], dst: &mut [f32]) -> Result<()> {
            for (i, value) in dst.iter_mut().enumerate() {
                *value = self.0 + (i % 17) as f32;
            }
            Ok(())
        }
    }

    #[test]
    fn dense_checkpoint_can_branch_across_selection_boundary() {
        use super::super::Attention;

        const POS: usize = 1008;
        let mut layer = Attention::new();
        layer.tiled = true;
        layer.next = POS;
        assert!(layer.checkpoint(POS, false).is_err());
        let mut cold = Index::new();
        assert!(cold.update(&mut Input(0.), 3, DENSE, &[]).is_err());
        cold.enabled = true;
        layer.index.enabled = true;
        let input = |p| Input((p % 23) as f32);
        for p in 0..POS {
            layer.index.update(&mut input(p), 3, p, &[]).unwrap();
        }
        layer.checkpoint(POS, false).unwrap();
        // A rejected branch has written complete keys, a selection and a
        // partial sum. Replaying the suffix must overwrite all three.
        for p in POS..DENSE + 4 {
            layer.index.update(&mut Input(-5.), 3, p, &[]).unwrap();
        }
        layer.next = DENSE + 4;
        layer.checkpoint(POS, true).unwrap();
        assert!(layer.live_cursor(POS));
        for p in 0..DENSE + 6 {
            cold.update(&mut input(p), 3, p, &[]).unwrap();
            if p >= POS {
                layer.index.update(&mut input(p), 3, p, &[]).unwrap();
            }
            assert_eq!(layer.index.selected(p + 1).is_some(), p >= DENSE);
            assert_eq!(layer.index.selected(p + 1), cold.selected(p + 1));
        }
        for (a, b) in cold
            .pooled
            .iter()
            .zip(&layer.index.pooled)
            .take((DENSE + 6).div_ceil(GROUP))
        {
            assert_eq!(a.map(f32::to_bits), b.map(f32::to_bits));
        }
    }

    #[test]
    fn reject_suffix_that_finished_a_partial_qsa_block() {
        use super::super::{Attention, Rewind};

        let mut layer = Attention::new();
        layer.index.enabled = true;
        layer.tiled = true;
        let mut saved = Rewind::default();
        for end in 4093..=4096 {
            const FIRST: usize = 4092;
            for pos in FIRST..end {
                layer.index.update(&mut Input(1.), 3, pos, &[]).unwrap();
            }
            layer.next = end;
            let expected = layer.index.pooled[FIRST / GROUP];
            saved.save(&layer);
            for pos in end..end + 3 {
                layer.index.update(&mut Input(-3.), 3, pos, &[]).unwrap();
            }
            layer.next += 3;
            layer.finite_v = false;
            assert!(saved.restore(&mut layer, end, end + 2).is_err());
            saved.restore(&mut layer, end, end + 3).unwrap();
            assert!(layer.live_cursor(end) && layer.finite_v);
            assert_eq!(
                layer.index.pooled[FIRST / GROUP].map(f32::to_bits),
                expected.map(f32::to_bits)
            );
        }
    }

    #[test]
    fn selection_and_tail() {
        let mut idx = Index::new();
        assert!(idx.selected(MAX_CTX).is_none());
        idx.enabled = true;
        let mut query = [0.; 4 * DIM];
        query[0] = 1.;
        query[DIM + 1] = 1.;
        for (i, k) in idx.pooled.iter_mut().enumerate() {
            k[0] = i as f32;
            k[1] = -1e6;
        }
        for len in [
            2048,
            2049,
            2050,
            2051,
            2052,
            2053,
            2054,
            2055,
            4095,
            4096,
            4097,
            8192,
            16384,
            MAX_CTX - 1,
            MAX_CTX,
        ] {
            let n = len / GROUP;
            if n > KEEP {
                idx.rank(n, &query, None).unwrap();
            }
            assert_eq!(idx.selected(len), (len > DENSE).then(|| &idx.keep[..n]));
            let mut dots = vec![0.; len];
            idx.mask(&mut dots);
            let cut = n.saturating_sub(KEEP) * GROUP;
            assert!(dots[..cut].iter().all(|x| *x == f32::NEG_INFINITY));
            assert!(dots[cut..].iter().all(|x| *x == 0.));
            math::softmax(&mut dots);
            assert!(dots[..cut].iter().all(|x| *x == 0.));
            assert!(dots[cut..].iter().all(|x| *x > 0.));
        }
        idx.rank(BLOCKS, &[0.; 4 * DIM], None).unwrap();
        assert!(idx.keep.iter().enumerate().all(|(i, &ok)| ok == (i < KEEP)));
        idx.pooled[0][0] = f32::NAN;
        assert!(idx.rank(BLOCKS, &query, None).is_err());
    }
}
