//! Each job owns four Q heads, all sharing one K/V head. K remains
//! time-major. V stores a cache line of 16 chronological values per
//! channel, matching the scalar FMA lanes without duplicating history.
use super::{
    index::GROUP as KEY_BLOCK, math, parallel, Attention, Result, HEAD, HEADS, KV, KV_HEADS,
    MAX_CTX,
};
use core::ops::Range;

mod pv;
pub(super) use pv::Tile as PvTile;
#[cfg(target_arch = "x86_64")]
mod simd;

const GROUP: usize = 4;
pub(super) const LANES: usize = 16;
const BLOCK: usize = KV * LANES;
const _: () = assert!(MAX_CTX % LANES == 0 && HEADS % (KV_HEADS * GROUP) == 0);

pub(super) fn scatter(values: &mut [f32], pos: usize, row: &[f32]) -> bool {
    debug_assert_eq!(row.len(), KV);
    let block = &mut values[pos / LANES * BLOCK..][..BLOCK];
    let mut finite = true;
    for (dst, &v) in block.chunks_exact_mut(LANES).zip(row) {
        dst[pos % LANES] = v;
        finite &= v.is_finite();
    }
    finite
}

impl Attention {
    pub(super) fn attend_tiled(
        &mut self,
        run: &parallel::Run,
        pos: usize,
        qscale: &[f32],
        kscale: &[f32],
        trace: impl FnOnce(&[f32]),
    ) -> Result<()> {
        let rotation = math::Rotation::new(pos);
        let k = &mut self.keys[pos * KV..][..KV];
        for h in k.chunks_exact_mut(HEAD) {
            math::rms(h, kscale);
            rotation.apply(h);
        }
        trace(k);
        // A zero probability still propagates NaN/Inf from V. Check each
        // newly committed row, even if sparse PV is currently disabled.
        self.finite_v &= scatter(&mut self.values, pos, &self.pooled[..KV]);

        let len = pos + 1;
        let stride = len.next_multiple_of(LANES);
        let keys = &self.keys[..len * KV];
        let values = &self.values[..stride * KV];
        let qg = &self.qg;
        let index = &self.index;
        let simd = run.simd();
        let qsa = run.qsa();
        let pv = run.pv();
        let selected = if qsa & 6 != 0 || pv != 0 {
            index.selected(len)
        } else {
            None
        };
        let sparse_keys = selected.filter(|_| qsa & 2 != 0);
        let batch_softmax = run.silu();
        let masked_softmax = batch_softmax && selected.is_some() && qsa & 4 != 0;
        let plan = if let Some(keep) = selected.filter(|_| pv != 0) {
            let total = stride / LANES;
            let plan = pv::schedule(&mut self.pv_tiles, len, keep, pv, self.finite_v);
            run.record_pv(total, plan.map_or(total, |p| p.tiles.len()));
            plan
        } else {
            None
        };
        let vector_gate = run.vector_gate();
        run.split2(
            &mut self.pooled,
            GROUP * HEAD,
            &mut self.dots[..HEADS * stride],
            GROUP * stride,
            |lane, first, out, dots| {
                let groups = out
                    .chunks_exact_mut(GROUP * HEAD)
                    .zip(dots.chunks_exact_mut(GROUP * stride));
                for (i, (dst, probs)) in groups.enumerate() {
                    let head = (first + i) * GROUP;
                    let hist = History {
                        keys,
                        values,
                        len,
                        stride,
                        start: head / (HEADS / KV_HEADS) * HEAD,
                    };
                    let inputs = &qg[head * 2 * HEAD..][..GROUP * 2 * HEAD];
                    for (q, pair) in dst
                        .chunks_exact_mut(HEAD)
                        .zip(inputs.chunks_exact(2 * HEAD))
                    {
                        q.copy_from_slice(&pair[..HEAD]);
                        math::rms(q, qscale);
                        rotation.apply(q);
                    }
                    if let Some(keep) = sparse_keys {
                        hist.selected_scores(lane, simd, dst, probs, keep)?;
                    } else {
                        hist.scores(lane, simd, dst, probs)?;
                    }
                    for p in probs.chunks_exact_mut(stride) {
                        // Overwrite every skipped score (possibly a stale NaN)
                        // before any reduction. Never include stride padding.
                        index.mask(&mut p[..len]);
                        if masked_softmax {
                            math::softmax_masked_batch(lane, &mut p[..len])?;
                        } else if batch_softmax {
                            math::softmax_batch(lane, &mut p[..len])?;
                        } else {
                            math::softmax(&mut p[..len]);
                        }
                    }
                    hist.pool(lane, simd, probs, dst, plan)?;
                    for (y, pair) in dst
                        .chunks_exact_mut(HEAD)
                        .zip(inputs.chunks_exact(2 * HEAD))
                    {
                        if vector_gate {
                            let mut gate = [0.0; HEAD];
                            gate.copy_from_slice(&pair[HEAD..]);
                            math::sigmoid_batch(lane, &mut gate)?;
                            for (a, &g) in y.iter_mut().zip(&gate) {
                                *a *= g;
                            }
                        } else {
                            for (a, &g) in y.iter_mut().zip(&pair[HEAD..]) {
                                *a *= math::sigmoid(g);
                            }
                        }
                    }
                }
                Ok(())
            },
        )
    }
}

struct History<'a> {
    keys: &'a [f32],
    values: &'a [f32],
    len: usize,
    stride: usize,
    start: usize,
}

// Adjacent selected blocks share the dense QK loop. Only complete blocks
// have selection bits. The last one to three rows are always live.
fn selected_rows(keep: &[bool], len: usize) -> impl Iterator<Item = Range<usize>> + '_ {
    debug_assert_eq!(keep.len(), len / KEY_BLOCK);
    let mut pos = 0;
    core::iter::from_fn(move || {
        while pos / KEY_BLOCK < keep.len() && !keep[pos / KEY_BLOCK] {
            pos += KEY_BLOCK;
        }
        if pos >= len {
            return None;
        }
        let first = pos;
        pos += KEY_BLOCK;
        while pos < len && (pos / KEY_BLOCK == keep.len() || keep[pos / KEY_BLOCK]) {
            pos += KEY_BLOCK;
        }
        Some(first..pos.min(len))
    })
}

impl History<'_> {
    fn scores(
        &self,
        _lane: &parallel::Lane,
        _simd: bool,
        queries: &[f32],
        probs: &mut [f32],
    ) -> Result<()> {
        #[cfg(target_arch = "x86_64")]
        if _simd {
            return self.scores_wide(_lane, queries, probs);
        }
        for (q, p) in queries
            .chunks_exact(HEAD)
            .zip(probs.chunks_exact_mut(self.stride))
        {
            for (s, row) in p.iter_mut().zip(self.keys.chunks_exact(KV)) {
                *s = math::dot(q, &row[self.start..][..HEAD]) * (1.0 / 16.0);
            }
        }
        Ok(())
    }

    // The caller masks all omitted scores immediately after this returns.
    fn selected_scores(
        &self,
        _lane: &parallel::Lane,
        _simd: bool,
        queries: &[f32],
        probs: &mut [f32],
        keep: &[bool],
    ) -> Result<()> {
        #[cfg(target_arch = "x86_64")]
        if _simd {
            return self.selected_scores_wide(_lane, queries, probs, keep);
        }
        for rows in selected_rows(keep, self.len) {
            let keys = &self.keys[rows.start * KV..rows.end * KV];
            for (q, p) in queries
                .chunks_exact(HEAD)
                .zip(probs.chunks_exact_mut(self.stride))
            {
                for (s, row) in p[rows.clone()].iter_mut().zip(keys.chunks_exact(KV)) {
                    *s = math::dot(q, &row[self.start..][..HEAD]) * (1.0 / 16.0);
                }
            }
        }
        Ok(())
    }

    fn pool(
        &self,
        _lane: &parallel::Lane,
        _simd: bool,
        probs: &[f32],
        dst: &mut [f32],
        plan: Option<pv::Plan<'_>>,
    ) -> Result<()> {
        if let Some(plan) = plan {
            if self.try_selected_pool(_lane, _simd, probs, dst, plan)? {
                return Ok(());
            }
        }
        #[cfg(target_arch = "x86_64")]
        if _simd {
            return self.pool_wide(_lane, probs, dst, None);
        }
        for (p, y) in probs
            .chunks_exact(self.stride)
            .zip(dst.chunks_exact_mut(HEAD))
        {
            for (i, a) in y.iter_mut().enumerate() {
                let mut sums = [0.; LANES];
                let col = (self.start + i) * LANES;
                for (weights, block) in p[..self.len]
                    .chunks(LANES)
                    .zip(self.values.chunks_exact(BLOCK))
                {
                    for (j, &prob) in weights.iter().enumerate() {
                        sums[j] = math::fma(prob, block[col + j], sums[j]);
                    }
                }
                *a = math::reduce16(sums);
            }
        }
        Ok(())
    }
}

#[cfg(test)]
#[test]
fn sparse_qk_skips_empty_guards_and_keeps_partial_blocks() {
    // First 64 keys entirely excluded, second chunk fragmented, third
    // entirely selected. A partial block can follow any of the three.
    let keys: alloc::vec::Vec<_> = (0..195 * KV).map(|i| (i % 137) as f32 / 53.).collect();
    let q: [f32; GROUP * HEAD] = core::array::from_fn(|i| (i % 61) as f32 / 29. - 1.);
    let keep: [bool; 192 / KEY_BLOCK] =
        core::array::from_fn(|i| i >= 32 || (i >= 16 && i % 3 != 0));
    for wide in [false, true] {
        if wide && !super::super::wide_available() {
            continue;
        }
        let run = parallel::Run::new("kv", 1, wide).unwrap();
        for len in [63usize, 64, 65, 66, 67, 127, 128, 129, 130, 131, 192, 195] {
            let stride = len.next_multiple_of(LANES);
            let hist = History {
                keys: &keys[..len * KV],
                values: &[],
                len,
                stride,
                start: HEAD,
            };
            let mut dense = alloc::vec![f32::NAN; GROUP * stride];
            let mut got = dense.clone();
            hist.scores(run.local(), false, &q, &mut dense).unwrap();
            let selected = &keep[..len / KEY_BLOCK];
            let before = run.stats().entered[0];
            hist.selected_scores(run.local(), wide, &q, &mut got, selected)
                .unwrap();
            let guards = if wide {
                len.div_ceil(64) - usize::from(len >= 64)
            } else {
                0
            };
            assert_eq!(run.stats().entered[0] - before, guards);
            for (i, &score) in got.iter().enumerate() {
                let pos = i % stride;
                if pos < len && selected.get(pos / KEY_BLOCK).copied().unwrap_or(true) {
                    assert_eq!(score.to_bits(), dense[i].to_bits());
                } else {
                    assert!(score.is_nan());
                }
            }
        }
        run.validate().unwrap();
    }
}

#[cfg(test)]
#[test]
fn independent_qsa_paths_match_the_dense_oracle() {
    let wide = super::super::wide_available();
    // The probe poisons reused score and value lanes before each request.
    for (flags, len) in [(7, 2051), (2, 2052), (4, 2054), (6, 4095), (0, 4096)] {
        let mut run = parallel::Run::new("fast", 4, wide).unwrap();
        run.set_qsa(flags).unwrap();
        super::probe::check(&run, len).unwrap();
        run.validate().unwrap();
        assert_eq!(run.stats().jobs, 1);
    }
}

#[cfg(test)]
#[test]
fn fast_gates_match_the_oracle_without_nested_jobs() {
    let wide = super::super::wide_available();
    // The probe fills inactive lanes with NaNs and checks all output bits.
    for (width, len) in [
        (1, 1),
        (2, 15),
        (4, 16),
        (4, 17),
        (4, 40),
        (4, 65),
        (4, 8193),
        (4, MAX_CTX),
    ] {
        let run = parallel::Run::new("fast", width, wide).unwrap();
        assert!(run.kv());
        if wide {
            assert!(run.silu() && run.vector_gate());
        }
        super::probe::check(&run, len).unwrap();
        run.validate().unwrap();
        let stats = run.stats();
        assert_eq!(stats.jobs, usize::from(width > 1));
        assert_eq!(stats.work.iter().sum::<usize>(), HEADS / GROUP);
    }
}
