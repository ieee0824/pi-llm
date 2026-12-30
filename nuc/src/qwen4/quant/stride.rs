//! Decode-only experiments on the existing Q8_0 tiles. Nothing here
//! changes the stored model, the four integer sums or the rounding tree.
use super::{finish, Activation, Block, Input, ROWS, SCALES, WEIGHTS};
use crate::qwen4::parallel::Stride;
use core::arch::x86_64::*;

// Pairs of 256-byte blocks advance by 512 bytes. Trigger the hint once
// per 4096 bytes, just before a new region, with no pointer outside the
// extent owned by this worker. The block base need not be page-aligned.
#[inline]
fn boundary(address: usize) -> Option<usize> {
    let delta = address.wrapping_neg() & 4095;
    (513..=1024).contains(&delta).then_some(delta)
}

#[inline]
unsafe fn hint(bytes: &[u8], at: usize) {
    let Some(delta) = boundary(bytes.as_ptr().addr() + at) else {
        return;
    };
    if let Some(lines) = bytes.get(at + delta..at + delta + 128) {
        // SAFETY: two cache lines entirely inside this tile of weights.
        unsafe {
            _mm_prefetch::<_MM_HINT_T0>(lines.as_ptr().cast());
            _mm_prefetch::<_MM_HINT_T0>(lines.as_ptr().add(64).cast());
        }
    }
}

impl Input {
    /// # Safety
    /// Requires the same guarded SIMD features and complete Q8 tiles as
    /// panels_q8_twin. For Seed the table must belong to this input.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    pub(in crate::qwen4) unsafe fn panels_q8_stride(
        &self,
        mode: Stride,
        data: &[u8],
        out: &mut [f32],
        seeds: &[[i32; 4]],
    ) {
        assert!(!self.k && matches!(self.n, 256 | 512 | 2048 | 4096 | 8192));
        let blocks = self.n / 32;
        assert!(self.q.len() >= self.n && self.d.len() >= blocks);
        assert!(out.len() % ROWS == 0);
        let bytes = blocks * (SCALES + WEIGHTS);
        assert_eq!((out.len() / ROWS).checked_mul(bytes), Some(data.len()));
        assert_eq!(seeds.len(), if mode == Stride::Seed { blocks } else { 0 });
        // SAFETY: widths, input data, scale table, tile lengths and seed
        // extent checked once above. No worker or guard is added here.
        unsafe {
            match mode {
                Stride::Three => self.grouped_q8::<3, false, false>(data, out, seeds),
                Stride::Four => self.grouped_q8::<4, false, false>(data, out, seeds),
                Stride::Seed => self.grouped_q8::<2, true, false>(data, out, seeds),
                Stride::Page => self.grouped_q8::<2, false, true>(data, out, seeds),
            }
        }
    }

    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    unsafe fn grouped_q8<const N: usize, const SEEDED: bool, const HINT: bool>(
        &self,
        data: &[u8],
        out: &mut [f32],
        seeds: &[[i32; 4]],
    ) {
        let blocks = self.n / 32;
        let bytes = blocks * (SCALES + WEIGHTS);
        let first = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
        let last = _mm512_setr_epi32(4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7);
        let mut tiles = data.chunks_exact(N * bytes);
        let mut results = out.chunks_exact_mut(N * ROWS);
        for (group, dst) in tiles.by_ref().zip(results.by_ref()) {
            let parts: [(&[u8], &[u8]); N] =
                core::array::from_fn(|r| group[r * bytes..][..bytes].split_at(blocks * SCALES));
            let mut even = [[_mm512_setzero_ps(); 2]; N];
            let mut odd = [[_mm512_setzero_ps(); 2]; N];
            for i in (0..blocks).step_by(2) {
                if HINT {
                    for (_, w) in parts {
                        // SAFETY: complete block i, hints bounded in hint().
                        unsafe { hint(w, i * WEIGHTS) };
                    }
                }
                // SAFETY: an even block count, and each tile contains a
                // complete pair of scales and weights at i and i+1.
                unsafe {
                    let a = Activation::load::<SEEDED>(self, i, seeds);
                    for r in 0..N {
                        let (s, w) = parts[r];
                        Block::load(s, w, i).accumulate::<SEEDED>(a, first, last, &mut even[r]);
                    }
                    let b = Activation::load::<SEEDED>(self, i + 1, seeds);
                    for r in 0..N {
                        let (s, w) = parts[r];
                        Block::load(s, w, i + 1).accumulate::<SEEDED>(b, first, last, &mut odd[r]);
                    }
                }
            }
            for r in 0..N {
                // SAFETY: complete, disjoint 8-row groups in the output.
                unsafe {
                    _mm256_storeu_ps(dst.as_mut_ptr().add(ROWS * r), finish(even[r], odd[r]));
                }
            }
        }
        if !tiles.remainder().is_empty() {
            // SAFETY: 1 to N-1 complete tiles, the old kernel also handles
            // 1 or 3 tiles. Corrections are computed inline for any tail.
            unsafe { self.panels_q8_twin(tiles.remainder(), results.into_remainder()) }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn one_hint_per_region_for_every_alignment() {
        for offset in 0..4096 {
            let mut targets = (0..4096).step_by(512).filter_map(|at| {
                let pos = offset + at;
                boundary(pos).map(|d| pos + d)
            });
            let first = targets.next().unwrap();
            assert_eq!(first % 4096, 0);
            assert_eq!(targets.next(), None);
        }
    }
}
