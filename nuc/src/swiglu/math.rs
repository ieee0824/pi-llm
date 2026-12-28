//! Exact SiLU followed by multiplication. No cross-element dependences.
use crate::wide_exp::exp16;
use core::arch::x86_64::*;
pub const F: usize = 11008;
pub type Row = [f32; F];

#[inline(always)]
unsafe fn low(x: __m128) -> __m128 {
    // Keep the signed zero of the negated input, clip discarded lanes
    // before conversion, then follow the scalar Horner chain.
    unsafe {
        let c = |v| _mm_set1_ps(v);
        let z = _mm_xor_ps(x, c(-0.));
        let below = _mm_cmplt_ps(z, c(-80.));
        let z = _mm_max_ps(_mm_min_ps(z, c(80.)), c(-80.));
        let offset = _mm_or_ps(
            _mm_and_ps(_mm_cmplt_ps(z, _mm_setzero_ps()), c(-0.)),
            c(0.5),
        );
        let i = _mm_cvttps_epi32(_mm_add_ps(
            _mm_mul_ps(z, c(core::f32::consts::LOG2_E)),
            offset,
        ));
        let n = _mm_cvtepi32_ps(i);
        let r = _mm_add_ps(
            _mm_sub_ps(z, _mm_mul_ps(n, c(0.6933594))),
            _mm_mul_ps(n, c(0.00021219444)),
        );
        let scale = _mm_castsi128_ps(_mm_slli_epi32::<23>(_mm_add_epi32(i, _mm_set1_epi32(127))));
        let mut p = _mm_add_ps(c(1. / 720.), _mm_div_ps(r, c(5040.)));
        for a in [1. / 120., 1. / 24., 1. / 6., 0.5, 1., 1.] {
            p = _mm_add_ps(c(a), _mm_mul_ps(r, p));
        }
        let e = _mm_andnot_ps(below, _mm_mul_ps(scale, p));
        _mm_div_ps(x, _mm_add_ps(c(1.), e))
    }
}

#[inline(never)]
pub fn narrow(gate: &mut Row, up: &Row) {
    // SAFETY: x86-64 baseline SSE2. Four complete FP32 elements per chunk.
    for (chunk, mul) in gate
        .as_chunks_mut::<4>()
        .0
        .iter_mut()
        .zip(up.as_chunks::<4>().0)
    {
        unsafe {
            let act = low(_mm_loadu_ps(chunk.as_ptr()));
            _mm_storeu_ps(
                chunk.as_mut_ptr(),
                _mm_mul_ps(act, _mm_loadu_ps(mul.as_ptr())),
            );
        }
    }
}

#[target_feature(enable = "avx512f")]
#[inline]
unsafe fn high(x: __m512) -> __m512 {
    let neg = _mm512_castsi512_ps(_mm512_xor_si512(
        _mm512_castps_si512(x),
        _mm512_set1_epi32(i32::MIN),
    ));
    let exp = unsafe { exp16(neg) };
    _mm512_div_ps(x, _mm512_add_ps(_mm512_set1_ps(1.), exp))
}

/// SAFETY: Caller enables AVX-512F with full state. The input spans exactly F floats.
#[target_feature(enable = "avx512f")]
#[inline(never)]
pub unsafe fn wide<const N: usize>(gate: &mut Row, up: &Row) {
    const {
        assert!((N == 1 || N == 2) && F % (N * 16) == 0);
    }
    for i in (0..F).step_by(N * 16) {
        unsafe {
            let mut act = [_mm512_setzero_ps(); N];
            for j in 0..N {
                act[j] = high(_mm512_loadu_ps(gate.as_ptr().add(i + 16 * j)));
            }
            for j in 0..N {
                let other = _mm512_loadu_ps(up.as_ptr().add(i + 16 * j));
                _mm512_storeu_ps(
                    gate.as_mut_ptr().add(i + 16 * j),
                    _mm512_mul_ps(act[j], other),
                );
            }
        }
    }
}
