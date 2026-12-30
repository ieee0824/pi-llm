//! Broadcast each column of the same eight GGUF rows to independent
//! positions. The multiply rounds to FP32 and each row accumulates in FP64.
use crate::qwen4::decoder::prefill::Tile;
use core::arch::x86_64::*;

/// # Safety
/// AVX2 and AVX-512F enabled by a lane guard. Inputs must have been
/// rounded to BF16 first. Ranges for one tile must be contiguous in order.
#[target_feature(enable = "avx2,avx512f")]
#[inline(never)]
pub(in crate::qwen4) unsafe fn mix_bf16<const N: usize>(
    x: &[f32],
    tile: &[u8],
    out: &mut Tile,
    tmp: &mut [[f64; 8]; N],
    columns: core::ops::Range<usize>,
) -> bool {
    let cols = tile.len() / 16;
    if !matches!(N, 2 | 4)
        || !matches!(cols, 256 | 8192)
        || tile.len() != cols * 16
        || x.len() != cols * N
        || columns.start >= columns.end
        || columns.end > cols
    {
        return false;
    }
    let mut sums = [_mm512_setzero_pd(); N];
    if columns.start != 0 {
        for p in 0..N {
            // SAFETY: exactly eight doubles per position.
            sums[p] = unsafe { _mm512_loadu_pd(tmp[p].as_ptr()) };
        }
    }
    for i in columns.clone() {
        // SAFETY: the caller has provided a complete checked panel.
        let w = unsafe { _mm_loadu_si128(tile.as_ptr().add(16 * i).cast()) };
        let w = _mm256_castsi256_ps(_mm256_slli_epi32::<16>(_mm256_cvtepu16_epi32(w)));
        for p in 0..N {
            // SAFETY: p < N, i < cols. Each position has cols inputs.
            let v = unsafe { *x.get_unchecked(p * cols + i) };
            let product = _mm256_mul_ps(w, _mm256_set1_ps(v));
            sums[p] = _mm512_add_pd(sums[p], _mm512_cvtps_pd(product));
        }
    }
    for p in 0..N {
        // SAFETY: each row of tmp and out contains eight writable elements.
        unsafe {
            if columns.end == cols {
                _mm256_storeu_ps(out[p].as_mut_ptr(), _mm512_cvtpd_ps(sums[p]));
            } else {
                _mm512_storeu_pd(tmp[p].as_mut_ptr(), sums[p]);
            }
        }
    }
    true
}
