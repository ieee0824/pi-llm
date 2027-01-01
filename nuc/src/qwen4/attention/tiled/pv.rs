//! QSA can eliminate a complete V cache line only when all its 16
//! chronological positions are excluded. Keep the original lane number
//! and accumulator order even when also suppressing individual quartets.
use super::{math, parallel, History, Result, BLOCK, HEAD, KEY_BLOCK, LANES, MAX_CTX};
use alloc::vec::Vec;

const _: () = assert!(LANES == 16 && KEY_BLOCK == 4 && MAX_CTX / LANES <= u16::MAX as usize);

#[derive(Clone, Copy)]
pub(in crate::qwen4::attention) struct Tile {
    pub(super) id: u16,
    pub(super) live: u16,
}

#[derive(Clone, Copy)]
pub(super) struct Plan<'a> {
    pub(super) tiles: &'a [Tile],
    skipped: usize,
}

// Build once on the BSP. Every head uses the same sorted list. For mode
// one, partial tiles and tiles with any selected block run as before.
pub(super) fn schedule<'a>(
    tiles: &'a mut Vec<Tile>,
    len: usize,
    keep: &[bool],
    mode: u8,
    finite_v: bool,
) -> Option<Plan<'a>> {
    if !finite_v || !matches!(mode, 1 | 2) {
        return None;
    }
    debug_assert_eq!(keep.len(), len / KEY_BLOCK);
    debug_assert!(tiles.capacity() >= len.div_ceil(LANES));
    tiles.clear();
    let mut skipped = None;
    for first in (0..len).step_by(LANES) {
        let n = (len - first).min(LANES);
        let valid = u16::MAX >> (LANES - n);
        let blocks = &keep[first / KEY_BLOCK..][..n / KEY_BLOCK];
        let mut live = valid;
        if mode == 1 {
            if n == LANES && !blocks.iter().any(|&b| b) {
                live = 0;
            }
        } else {
            // A final incomplete quartet is never indexed or excluded.
            for (i, &selected) in blocks.iter().enumerate() {
                if !selected {
                    live &= !(0xfu16 << (i * KEY_BLOCK));
                }
            }
        }
        if skipped.is_none() && live != valid {
            skipped = Some(first + (valid ^ live).trailing_zeros() as usize);
        }
        if live != 0 {
            tiles.push(Tile {
                id: (first / LANES) as u16,
                live,
            });
        }
    }
    Some(Plan {
        tiles,
        skipped: skipped?,
    })
}

impl History<'_> {
    pub(super) fn try_selected_pool(
        &self,
        lane: &parallel::Lane,
        simd: bool,
        probs: &[f32],
        dst: &mut [f32],
        plan: Plan<'_>,
    ) -> Result<bool> {
        // All omitted logits in a head were set to -inf and share the
        // same softmax normalizer. An exceptional normalizer can make
        // even those probabilities NaN. In that case use the dense path.
        if probs
            .chunks_exact(self.stride)
            .any(|p| p[plan.skipped].to_bits() != 0)
        {
            return Ok(false);
        }
        #[cfg(target_arch = "x86_64")]
        if simd {
            self.pool_wide(lane, probs, dst, Some(plan.tiles))?;
        } else {
            self.selected_pool_scalar(probs, dst, plan.tiles);
        }
        #[cfg(not(target_arch = "x86_64"))]
        {
            let _ = (lane, simd);
            self.selected_pool_scalar(probs, dst, plan.tiles);
        }
        // In round-to-nearest, fma(+0, finite, sum) can turn -0 into
        // +0. A sign difference can survive only as a zero result. Replay
        // before gating in that rare case, and for exceptional outputs.
        Ok(dst.iter().all(|&v| v != 0.0 && v.is_finite()))
    }

    fn selected_pool_scalar(&self, probs: &[f32], dst: &mut [f32], tiles: &[Tile]) {
        for (p, y) in probs
            .chunks_exact(self.stride)
            .zip(dst.chunks_exact_mut(HEAD))
        {
            for (i, a) in y.iter_mut().enumerate() {
                let mut sums = [0.; LANES];
                let col = (self.start + i) * LANES;
                for tile in tiles {
                    let t = usize::from(tile.id);
                    let v = &self.values[t * BLOCK + col..][..LANES];
                    let weights = &p[t * LANES..][..LANES];
                    let mut live = tile.live;
                    while live != 0 {
                        let j = live.trailing_zeros() as usize;
                        sums[j] = math::fma(weights[j], v[j], sums[j]);
                        live &= live - 1;
                    }
                }
                *a = math::reduce16(sums);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::super::{scatter, GROUP, KV};
    use super::*;
    use alloc::vec;

    #[test]
    fn schedule_keeps_lane_numbers_and_never_revives_padding() {
        let mut tiles = Vec::with_capacity(4);
        let keep = [
            false, false, false, false, true, false, true, true, false, true, false, false, false,
            false, false, false,
        ];
        for len in (1..=64).rev() {
            for mode in [1, 2] {
                let blocks = &keep[..len / KEY_BLOCK];
                let plan = schedule(&mut tiles, len, blocks, mode, true);
                let mut got = [false; 64];
                if let Some(plan) = plan {
                    let mut prev = None;
                    for tile in plan.tiles {
                        assert!(prev.is_none_or(|id| id < tile.id));
                        prev = Some(tile.id);
                        for j in 0..LANES {
                            got[usize::from(tile.id) * LANES + j] = tile.live & (1 << j) != 0;
                        }
                    }
                } else {
                    got[..len].fill(true);
                }
                for (i, &live) in got.iter().enumerate() {
                    let tile = i / LANES;
                    let selected = if mode == 2 {
                        blocks.get(i / KEY_BLOCK).copied().unwrap_or(true)
                    } else {
                        tile >= len / LANES || keep[tile * 4..][..4].contains(&true)
                    };
                    assert_eq!(live, i < len && selected, "mode={mode} len={len} i={i}");
                }
            }
        }
    }

    #[test]
    fn signed_zero_and_nonfinite_inputs_replay_the_dense_path() {
        let keep = [true, true, true, true, false, false, false, false];
        let mut tiles = Vec::with_capacity(2);
        for wide in [false, true] {
            if wide && !crate::qwen4::wide_available() {
                continue;
            }
            let run = parallel::Run::new("kv", 1, wide).unwrap();
            let mut values = vec![1.0; 2 * BLOCK];
            values[..BLOCK].fill(-f32::from_bits(1));
            let hist = History {
                keys: &[],
                values: &values,
                len: 32,
                stride: 32,
                start: 0,
            };
            let mut probs = vec![0.; GROUP * 32];
            for p in probs.chunks_exact_mut(32) {
                p[..LANES].fill(1. / 16.);
            }
            let mut dst = vec![0.; GROUP * HEAD];
            let plan = schedule(&mut tiles, 32, &keep, 1, true).unwrap();
            // The first FMA rounds to -0. A later +0 product changes it
            // to +0. The selected result alone has the wrong sign.
            assert!(!hist
                .try_selected_pool(run.local(), wide, &probs, &mut dst, plan)
                .unwrap());
            assert!(dst.iter().all(|&x| x.to_bits() == (-0f32).to_bits()));
            hist.pool(run.local(), wide, &probs, &mut dst, Some(plan))
                .unwrap();
            assert!(dst.iter().all(|&x| x.to_bits() == 0));
            probs[LANES] = f32::NAN;
            hist.pool(run.local(), wide, &probs, &mut dst, Some(plan))
                .unwrap();
            assert!(dst[..HEAD].iter().all(|x| x.is_nan()));
            probs[LANES] = 0.;
            for bad in [f32::NAN, f32::INFINITY, f32::NEG_INFINITY] {
                let mut row = [1.; KV];
                row[0] = bad;
                let finite = scatter(&mut values, LANES, &row);
                assert!(!finite);
                let plan = schedule(&mut tiles, 32, &keep, 2, finite);
                assert!(plan.is_none());
                let hist = History {
                    keys: &[],
                    values: &values,
                    len: 32,
                    stride: 32,
                    start: 0,
                };
                hist.pool(run.local(), wide, &probs, &mut dst, plan)
                    .unwrap();
                assert!(dst[0].is_nan());
            }
            run.validate().unwrap();
        }
    }

    #[test]
    fn both_sparse_pv_modes_match_the_attention_oracle() {
        let wide = crate::qwen4::wide_available();
        for (mode, len) in [(1, 8193), (2, 4095)] {
            let mut run = parallel::Run::new("fast", 4, wide).unwrap();
            run.set_qsa(7).unwrap();
            run.set_opt(mode, 0).unwrap();
            super::super::super::probe::check(&run, len).unwrap();
            run.validate().unwrap();
            assert_eq!(run.stats().jobs, 1);
            let counts = run.opt_cost();
            assert_eq!(counts[6], len.div_ceil(LANES) as u64);
            assert!((1..=counts[6]).contains(&counts[7]));
        }
    }
}
