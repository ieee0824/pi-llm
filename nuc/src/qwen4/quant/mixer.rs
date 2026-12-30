//! HC Q8 panels. Restore the original FP32 partials, including their
//! parity, across each CPU-state boundary in the 8192-column reduction.
use super::{finish, Block, Input, SCALES, WEIGHTS};
use crate::qwen4::decoder::prefill::Tile;
use core::arch::x86_64::*;

#[derive(Clone, Copy)]
pub(in crate::qwen4) struct Partial {
    even: [[f32; 16]; 2],
    odd: [[f32; 16]; 2],
}

impl Partial {
    pub(in crate::qwen4) const ZERO: Self = Self {
        even: [[0.; 16]; 2],
        odd: [[0.; 16]; 2],
    };
}

impl Input {
    /// # Safety
    /// AVX2, AVX-512F/VL/VNNI, FMA, F16C enabled inside the lane guard.
    /// Call successive chunks of the same tile in increasing column order.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    pub(in crate::qwen4) unsafe fn mix_q8<const N: usize>(
        q: &[Self; N],
        tile: &[u8],
        out: &mut Tile,
        tmp: &mut [Partial; N],
        columns: core::ops::Range<usize>,
    ) -> bool {
        let Some(cols) = q.first().map(|x| x.n) else {
            return false;
        };
        let blocks = cols / 32;
        if !matches!(N, 2 | 4)
            || !matches!(cols, 256 | 8192)
            || q.iter()
                .any(|x| x.k || x.n != cols || x.d.len() < blocks || x.q.len() < cols)
            || tile.len() != blocks * (SCALES + WEIGHTS)
            || columns.start >= columns.end
            || columns.end > cols
            || columns.start % 64 != 0
            || columns.end % 64 != 0
        {
            return false;
        }
        let (scales, bytes) = tile.split_at(blocks * SCALES);
        let first = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
        let last = _mm512_setr_epi32(4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7);
        let mut even = [[_mm512_setzero_ps(); 2]; N];
        let mut odd = even;
        if columns.start != 0 {
            for p in 0..N {
                for j in 0..2 {
                    // SAFETY: exactly one unaligned 16-float vector per field.
                    unsafe {
                        even[p][j] = _mm512_loadu_ps(tmp[p].even[j].as_ptr());
                        odd[p][j] = _mm512_loadu_ps(tmp[p].odd[j].as_ptr());
                    }
                }
            }
        }
        for i in (columns.start / 32..columns.end / 32).step_by(2) {
            // SAFETY: the checked range starts and ends at a pair boundary.
            unsafe {
                let lo = Block::load(scales, bytes, i);
                for p in 0..N {
                    lo.apply::<false>(&q[p], i, first, last, &mut even[p], &[]);
                }
                let hi = Block::load(scales, bytes, i + 1);
                for p in 0..N {
                    hi.apply::<false>(&q[p], i + 1, first, last, &mut odd[p], &[]);
                }
            }
        }
        for p in 0..N {
            if columns.end == cols {
                // SAFETY: only the last chunk reduces to eight final values.
                unsafe { _mm256_storeu_ps(out[p].as_mut_ptr(), finish(even[p], odd[p])) };
            } else {
                for j in 0..2 {
                    // SAFETY: both arrays have exactly 16 writable f32 values.
                    unsafe {
                        _mm512_storeu_ps(tmp[p].even[j].as_mut_ptr(), even[p][j]);
                        _mm512_storeu_ps(tmp[p].odd[j].as_mut_ptr(), odd[p][j]);
                    }
                }
            }
        }
        true
    }
}
