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

/// The checked weight shift and scaled BF16 inputs make every product
/// exact. Use one ordered FP64 accumulator per row and position.
///
/// # Safety
/// A wide guard is live. Both operands passed the exact-panel exponent
/// checks, and each position is independent. No partial leaves the guard.
#[target_feature(enable = "avx2,fma,avx512f")]
#[inline(never)]
pub(in crate::qwen4) unsafe fn mix_exact<const N: usize>(
    x: &[f64],
    tile: &[u8],
    out: &mut Tile,
) -> bool {
    let cols = tile.len() / 16;
    if !matches!(N, 2 | 4)
        || !matches!(cols, 256 | 8192)
        || tile.len() != 16 * cols
        || x.len() != N * cols
    {
        return false;
    }
    let mut sums = [_mm512_setzero_pd(); N];
    let keep = _mm512_set1_epi64(0x87ff_ffff_ffff_ffffu64 as i64);
    let biased = _mm512_set1_epi64(0x3800_0000_0000_0000);
    for i in 0..cols {
        // SAFETY: one complete vector of eight shifted weights.
        let words = unsafe { _mm_loadu_si128(tile.as_ptr().add(16 * i).cast()) };
        let sign = _mm512_slli_epi64::<45>(_mm512_cvtepi16_epi64(words));
        let w = _mm512_castsi512_pd(_mm512_ternarylogic_epi64::<0xea>(sign, keep, biased));
        for p in 0..N {
            // SAFETY: each of N positions has exactly cols checked inputs.
            let a = _mm512_set1_pd(unsafe { *x.get_unchecked(p * cols + i) });
            sums[p] = _mm512_fmadd_pd(a, w, sums[p]);
        }
    }
    for p in 0..N {
        // SAFETY: each position owns eight contiguous rows.
        unsafe { _mm256_storeu_ps(out[p].as_mut_ptr(), _mm512_cvtpd_ps(sums[p])) };
    }
    true
}
