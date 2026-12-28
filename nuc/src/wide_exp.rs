//! Bit-exact vector exponential shared by attention and the gate.
use core::arch::x86_64::*;

// Vector form of activation.rs::exp. Keep each rounding point, including
// the real division at the start of the polynomial. Never use a horizontal
// sum or an FMA. Clamping discarded lanes protects the integer conversion.
#[target_feature(enable = "avx512f")]
#[inline]
pub(crate) unsafe fn exp16(x: __m512) -> __m512 {
    let splat = |x| _mm512_set1_ps(x);
    let lo = splat(-80.);
    let below = _mm512_cmp_ps_mask::<_CMP_LT_OQ>(x, lo);
    let x = _mm512_max_ps(_mm512_min_ps(x, splat(80.)), lo);
    let negative = _mm512_cmp_ps_mask::<_CMP_LT_OQ>(x, _mm512_setzero_ps());
    let offset = _mm512_mask_blend_ps(negative, splat(0.5), splat(-0.5));
    let i = _mm512_cvttps_epi32(_mm512_add_ps(
        _mm512_mul_ps(x, splat(core::f32::consts::LOG2_E)),
        offset,
    ));
    let n = _mm512_cvtepi32_ps(i);
    let r = _mm512_add_ps(
        _mm512_sub_ps(x, _mm512_mul_ps(n, splat(0.6933594))),
        _mm512_mul_ps(n, splat(0.00021219444)),
    );
    let scale = _mm512_castsi512_ps(_mm512_slli_epi32::<23>(_mm512_add_epi32(
        i,
        _mm512_set1_epi32(127),
    )));
    let mut p = _mm512_add_ps(splat(1. / 720.), _mm512_div_ps(r, splat(5040.)));
    for c in [1. / 120., 1. / 24., 1. / 6., 0.5, 1., 1.] {
        p = _mm512_add_ps(splat(c), _mm512_mul_ps(r, p));
    }
    _mm512_maskz_mov_ps(!below, _mm512_mul_ps(scale, p))
}
