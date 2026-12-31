//! Qwen4 text QSA. Keep KV in chronological order. Select complete blocks
//! with one pooled key each and leave the partial tail unmasked.
use super::{math, Result, Weights, MAX_CTX};
use alloc::{vec, vec::Vec};

const GROUP: usize = 4;
const DIM: usize = 128;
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
    pub(super) fn fixture(&mut self, len: usize) -> Result<()> {
        self.enabled = len > DENSE;
        if self.enabled {
            let mut query = [0.; 4 * DIM];
            query[0] = 1.;
            for (i, key) in self.pooled.iter_mut().enumerate() {
                key.fill(0.);
                key[0] = ((i * 617) % BLOCKS) as f32;
            }
            self.rank(len / GROUP, &query)?;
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
        let mut query = [0.; 4 * DIM];
        w.mv(layer, "indexer.q_proj.weight", 0, x, &mut query)?;
        w.read(layer, "indexer.q_norm.weight", 0, &mut scale)?;
        for q in query.chunks_exact_mut(DIM) {
            math::rms(q, &scale);
            math::rope(q, pos);
        }
        self.rank((pos + 1) / GROUP, &query)
    }

    fn rank(&mut self, count: usize, query: &[f32]) -> Result<()> {
        self.order.clear();
        let scale = 1.0 / math::sqrt(DIM as f32);
        for (id, key) in self.pooled[..count].iter().enumerate() {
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
            self.order.push((score, id));
        }
        super::super::rank::blocks(&mut self.order, KEEP);
        self.keep[..count].fill(false);
        for &(_, id) in &self.order[..KEEP] {
            self.keep[id] = true;
        }
        Ok(())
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn selection_and_tail() {
        let mut idx = Index::new();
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
                idx.rank(n, &query).unwrap();
            }
            let mut dots = vec![0.; len];
            idx.mask(&mut dots);
            let cut = n.saturating_sub(KEEP) * GROUP;
            assert!(dots[..cut].iter().all(|x| *x == f32::NEG_INFINITY));
            assert!(dots[cut..].iter().all(|x| *x == 0.));
            math::softmax(&mut dots);
            assert!(dots[..cut].iter().all(|x| *x == 0.));
            assert!(dots[cut..].iter().all(|x| *x > 0.));
        }
        idx.rank(BLOCKS, &[0.; 4 * DIM]).unwrap();
        assert!(idx.keep.iter().enumerate().all(|(i, &ok)| ok == (i < KEEP)));
        idx.pooled[0][0] = f32::NAN;
        assert!(idx.rank(BLOCKS, &query).is_err());
    }
}
