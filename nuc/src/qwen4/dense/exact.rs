//! BF16 x BF16 has at most 16 significant bits. With the checked
//! exponents, the FP32 product is exact and the *only* rounding to
//! reproduce within the column loop is the ordered FP64 addition.
use core::arch::x86_64::*;

/// # Safety
/// Requires the active wide state, AVX2/FMA and AVX-512F. All weights
/// have been divided by eight in exact::shift. Inputs passed convert.
#[target_feature(enable = "avx2,fma,avx512f")]
#[inline(never)]
pub(in crate::qwen4) unsafe fn exact_panels(bits: bool, x: &[f64], data: &[u8], out: &mut [f32]) {
    assert!(matches!(x.len(), 256 | 2048 | 8192) && out.len() % 8 == 0);
    let stride = 16 * x.len();
    assert_eq!((out.len() / 8).checked_mul(stride), Some(data.len()));
    for (src, y) in data.chunks(4 * stride).zip(out.chunks_mut(32)) {
        // SAFETY: up to four complete 8-row tiles. Each sum owns a row.
        unsafe {
            match (bits, y.len() / 8) {
                (true, 4) => group::<4, true>(x, src, y),
                (true, 3) => group::<3, true>(x, src, y),
                (true, 2) => group::<2, true>(x, src, y),
                (true, 1) => group::<1, true>(x, src, y),
                (false, 4) => group::<4, false>(x, src, y),
                (false, 3) => group::<3, false>(x, src, y),
                (false, 2) => group::<2, false>(x, src, y),
                (false, 1) => group::<1, false>(x, src, y),
                _ => unreachable!(),
            }
        }
    }
}

#[target_feature(enable = "avx2,fma,avx512f")]
#[inline]
unsafe fn group<const N: usize, const BITS: bool>(x: &[f64], data: &[u8], out: &mut [f32]) {
    let stride = x.len() * 16;
    let mut acc = [_mm512_setzero_pd(); N];
    let keep = _mm512_set1_epi64(0x87ff_ffff_ffff_ffffu64 as i64);
    let biased = _mm512_set1_epi64(0x3800_0000_0000_0000);
    for (base, cols) in x.chunks_exact(4).enumerate() {
        for (j, &v) in cols.iter().enumerate() {
            let a = _mm512_set1_pd(v);
            for (r, total) in acc.iter_mut().enumerate() {
                // SAFETY: all N complete tiles use the original 16-byte column.
                let words = unsafe {
                    _mm_loadu_si128(data.as_ptr().add(r * stride + (base * 4 + j) * 16).cast())
                };
                let w = if BITS {
                    // Sign-extend to retain bit 63, move fractions to
                    // bits 45..51 and replace the fixed exponent prefix.
                    let sign = _mm512_slli_epi64::<45>(_mm512_cvtepi16_epi64(words));
                    _mm512_castsi512_pd(_mm512_ternarylogic_epi64::<0xea>(sign, keep, biased))
                } else {
                    let old = _mm256_slli_epi32::<16>(_mm256_cvtepu16_epi32(words));
                    _mm512_cvtps_pd(_mm256_castsi256_ps(old))
                };
                *total = _mm512_fmadd_pd(a, w, *total);
            }
        }
    }
    for (dst, s) in out.chunks_exact_mut(8).zip(acc) {
        // SAFETY: one 8-row output, original terminal f64-to-f32 conversion.
        unsafe { _mm256_storeu_ps(dst.as_mut_ptr(), _mm512_cvtpd_ps(s)) }
    }
}
