//! Guard a bounded chunk on its owning CPU. All floating-point partial
//! sums stay within a single guard, with the reference lane numbering.
use super::{
    math, parallel::Lane, selected_rows, History, PvTile, Result, BLOCK, GROUP, HEAD, KEY_BLOCK,
    KV, LANES,
};
use core::arch::x86_64::*;
use core::ops::Range;

const GUARD_FLOATS: usize = (128 << 10) / size_of::<f32>();
const COLS: usize = 4;
const _: () = assert!(HEAD % COLS == 0 && HEAD % LANES == 0);
const _: () = assert!(GUARD_FLOATS / KV > 0 && (GUARD_FLOATS / KV) % KEY_BLOCK == 0);

impl History<'_> {
    pub(super) fn scores_wide(
        &self,
        lane: &Lane,
        queries: &[f32],
        probs: &mut [f32],
    ) -> Result<()> {
        let rows = GUARD_FLOATS / KV;
        for (chunk, keys) in self.keys.chunks(rows * KV).enumerate() {
            // SAFETY: guard enables and restores AVX-512 state for this worker.
            lane.guard(|| unsafe { self.qk(keys, chunk * rows, queries, probs) })?;
        }
        Ok(())
    }

    pub(super) fn selected_scores_wide(
        &self,
        lane: &Lane,
        queries: &[f32],
        probs: &mut [f32],
        keep: &[bool],
    ) -> Result<()> {
        let rows = GUARD_FLOATS / KV;
        for (chunk, keys) in self.keys.chunks(rows * KV).enumerate() {
            let first = chunk * rows;
            let len = keys.len() / KV;
            let blocks = &keep[first / KEY_BLOCK..][..len / KEY_BLOCK];
            let mut runs = selected_rows(blocks, len);
            let Some(start) = runs.next() else {
                continue;
            };
            // At most one guard per original chunk, none if fully masked.
            // SAFETY: all QK work stays inside this worker's AVX-512 guard.
            lane.guard(|| unsafe {
                for r in core::iter::once(start).chain(runs) {
                    self.qk(
                        &keys[r.start * KV..r.end * KV],
                        first + r.start,
                        queries,
                        probs,
                    );
                }
            })?;
        }
        Ok(())
    }

    pub(super) fn pool_wide(
        &self,
        lane: &Lane,
        probs: &[f32],
        dst: &mut [f32],
        tiles: Option<&[PvTile]>,
    ) -> Result<()> {
        // Each four-column tile streams four V and four probability
        // vectors per block. Keep the entire time reduction in registers.
        let columns = COLS * (GUARD_FLOATS / ((COLS + GROUP) * self.stride)).max(1);
        for col in (0..HEAD).step_by(columns) {
            let range = col..HEAD.min(col + columns);
            // SAFETY: same worker guard as QK, no allocation or firmware calls.
            lane.guard(|| unsafe {
                match tiles {
                    Some(tiles) => self.pv::<true>(probs, dst, range, tiles),
                    None => self.pv::<false>(probs, dst, range, &[]),
                }
            })?;
        }
        Ok(())
    }

    #[target_feature(enable = "avx512f,fma")]
    unsafe fn qk(&self, keys: &[f32], first: usize, queries: &[f32], probs: &mut [f32]) {
        for (j, row) in keys.chunks_exact(KV).enumerate() {
            let k = &row[self.start..][..HEAD];
            let mut sums = [_mm512_setzero_ps(); GROUP];
            for i in (0..HEAD).step_by(LANES) {
                // SAFETY: each 16-element range is present in this 256-element head.
                let key = unsafe { _mm512_loadu_ps(k[i..][..LANES].as_ptr()) };
                for h in 0..GROUP {
                    let q = &queries[h * HEAD + i..][..LANES];
                    let query = unsafe { _mm512_loadu_ps(q.as_ptr()) };
                    sums[h] = _mm512_fmadd_ps(query, key, sums[h]);
                }
            }
            for h in 0..GROUP {
                probs[h * self.stride + first + j] = unsafe { reduce(sums[h]) } * (1. / 16.);
            }
        }
    }

    #[target_feature(enable = "avx512f,fma")]
    unsafe fn pv<const SELECTED: bool>(
        &self,
        probs: &[f32],
        dst: &mut [f32],
        columns: Range<usize>,
        tiles: &[PvTile],
    ) {
        let full = self.len / LANES;
        let tail = self.len % LANES;
        for col in columns.step_by(COLS) {
            let mut sums = [[_mm512_setzero_ps(); GROUP]; COLS];
            let offset = (self.start + col) * LANES;
            if SELECTED {
                for tile in tiles {
                    let t = usize::from(tile.id);
                    let v = &self.values[t * BLOCK + offset..][..COLS * LANES];
                    let p = &probs[t * LANES..];
                    // SAFETY: tile.live excludes both the unused tail and
                    // any skipped quartets. Never compact across FMA lanes.
                    if tile.live == u16::MAX {
                        unsafe { self.block::<false>(&mut sums, v, p, u16::MAX) };
                    } else {
                        unsafe { self.block::<true>(&mut sums, v, p, tile.live) };
                    }
                }
            } else {
                for t in 0..full {
                    let v = &self.values[t * BLOCK + offset..][..COLS * LANES];
                    // SAFETY: full vectors, one 16-position block shared by four heads.
                    unsafe { self.block::<false>(&mut sums, v, &probs[t * LANES..], u16::MAX) };
                }
                if tail != 0 {
                    let v = &self.values[full * BLOCK + offset..][..COLS * LANES];
                    // A previous sequence can leave NaNs in the unused lanes.
                    // Mask the loads *and* leave those accumulators unchanged.
                    let live = u16::MAX >> (LANES - tail);
                    unsafe { self.block::<true>(&mut sums, v, &probs[full * LANES..], live) };
                }
            }
            for c in 0..COLS {
                for h in 0..GROUP {
                    dst[h * HEAD + col + c] = unsafe { reduce(sums[c][h]) };
                }
            }
        }
    }

    #[inline]
    #[target_feature(enable = "avx512f,fma")]
    unsafe fn block<const PARTIAL: bool>(
        &self,
        sums: &mut [[__m512; GROUP]; COLS],
        v: &[f32],
        probs: &[f32],
        live: __mmask16,
    ) {
        let mut p = [_mm512_setzero_ps(); GROUP];
        for h in 0..GROUP {
            // SAFETY: the exact-size slices are valid even on the last
            // block. Each head has a stride rounded up to 16 elements.
            let ptr = probs[h * self.stride..][..LANES].as_ptr();
            p[h] = if PARTIAL {
                unsafe { _mm512_maskz_loadu_ps(live, ptr) }
            } else {
                unsafe { _mm512_loadu_ps(ptr) }
            };
        }
        for c in 0..COLS {
            let ptr = v[c * LANES..][..LANES].as_ptr();
            let x = if PARTIAL {
                unsafe { _mm512_maskz_loadu_ps(live, ptr) }
            } else {
                unsafe { _mm512_loadu_ps(ptr) }
            };
            for h in 0..GROUP {
                sums[c][h] = if PARTIAL {
                    _mm512_mask3_fmadd_ps(p[h], x, sums[c][h], live)
                } else {
                    _mm512_fmadd_ps(p[h], x, sums[c][h])
                };
            }
        }
    }
}

#[inline]
#[target_feature(enable = "avx512f,fma")]
unsafe fn reduce(sum: __m512) -> f32 {
    // _mm512_reduce_add_ps does not specify the scalar oracle's tree.
    let mut lanes = [0.0; LANES];
    // SAFETY: destination is exactly one complete vector.
    unsafe { _mm512_storeu_ps(lanes.as_mut_ptr(), sum) };
    math::reduce16(lanes)
}
