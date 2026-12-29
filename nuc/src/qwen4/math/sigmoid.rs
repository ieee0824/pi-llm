//! SIMD sigmoid with the scalar libm profile. The SiLU polynomial
//! produces different FP32 values and cannot be substituted here.
use crate::qwen4::{parallel::Lane, Result};

pub(in crate::qwen4) fn sigmoid_batch(lane: &Lane, x: &mut [f32]) -> Result<()> {
    if x.len() > 8192 {
        return Err("Q4 sigmoid bounds");
    }
    #[cfg(target_arch = "x86_64")]
    if lane.wide() {
        // SAFETY: guard checks the wide ISA and restores the CPU before return.
        return lane.guard(|| unsafe { wide::sigmoid(x) });
    }
    #[cfg(not(target_arch = "x86_64"))]
    let _ = lane;
    scalar(x);
    Ok(())
}

fn scalar(x: &mut [f32]) {
    for v in x {
        *v = super::sigmoid(*v);
    }
}

#[cfg(target_arch = "x86_64")]
mod wide {
    use crate::qwen4::{math::PROFILE, portable, rounding};
    use core::arch::x86_64::*;

    // Match portable::exp_intermediate. Each multiply and add rounds
    // separately. FMA contraction, even in range reduction, is invalid.
    #[target_feature(enable = "avx2,avx512f")]
    #[inline]
    unsafe fn exp8(x: __m512d) -> __m512d {
        let sign = _mm512_and_si512(_mm512_castpd_si512(x), _mm512_set1_epi64(i64::MIN));
        let bias = _mm512_castsi512_pd(_mm512_or_si512(
            sign,
            _mm512_set1_epi64(0.5f64.to_bits() as i64),
        ));
        let z = _mm512_mul_pd(x, _mm512_set1_pd(core::f64::consts::LOG2_E));
        let n = _mm512_cvttpd_epi32(_mm512_add_pd(z, bias));
        let r = _mm512_sub_pd(
            x,
            _mm512_mul_pd(
                _mm512_cvtepi32_pd(n),
                _mm512_set1_pd(core::f64::consts::LN_2),
            ),
        );
        let mut p = _mm512_set1_pd(1. / 479001600.);
        for k in [
            39916800., 3628800., 362880., 40320., 5040., 720., 120., 24., 6., 2., 1., 1.,
        ] {
            p = _mm512_add_pd(_mm512_set1_pd(1. / k), _mm512_mul_pd(r, p));
        }
        let scale = _mm512_slli_epi64::<52>(_mm512_add_epi64(
            _mm512_cvtepi32_epi64(n),
            _mm512_set1_epi64(1023),
        ));
        _mm512_mul_pd(p, _mm512_castsi512_pd(scale))
    }

    // Only when every correction in this build's exp table passed
    // the bound can we remove lookups. Never discard a close lane.
    #[target_feature(enable = "avx2,avx512f")]
    #[inline]
    unsafe fn corrections(exp: __m512d) -> u8 {
        if PROFILE.is_empty() {
            return 0;
        }
        if !cfg!(q4_midpoint) {
            return u8::MAX;
        }
        let low = _mm512_and_si512(_mm512_castpd_si512(exp), _mm512_set1_epi64((1 << 29) - 1));
        let dist = _mm512_abs_epi64(_mm512_sub_epi64(low, _mm512_set1_epi64(1 << 28)));
        _mm512_cmple_epi64_mask(dist, _mm512_set1_epi64(portable::RADIUS))
    }

    #[target_feature(enable = "avx2,avx512f")]
    pub(super) unsafe fn sigmoid(x: &mut [f32]) {
        let mut chunks = x.chunks_exact_mut(8);
        for row in &mut chunks {
            // SAFETY: exactly eight elements. No alignment assumed.
            let src = unsafe { _mm256_loadu_ps(row.as_ptr()) };
            let arg = _mm256_xor_ps(src, _mm256_set1_ps(-0.));
            let mag = _mm256_andnot_ps(_mm256_set1_ps(-0.), arg);
            if _mm256_movemask_ps(_mm256_cmp_ps::<_CMP_LE_OQ>(
                mag,
                _mm256_set1_ps(portable::LIMIT),
            )) != 255
            {
                super::scalar(row);
                continue;
            }
            // SAFETY: all inputs finite and inside the checked normal domain.
            let e = unsafe { exp8(_mm512_cvtps_pd(arg)) };
            let mut mask = unsafe { corrections(e) };
            let mut y = _mm512_cvtpd_ps(e);
            if mask != 0 {
                let mut values = [0.; 8];
                // SAFETY: one full vector and each set bit indexes a real input.
                unsafe { _mm256_storeu_ps(values.as_mut_ptr(), y) };
                while mask != 0 {
                    let j = mask.trailing_zeros() as usize;
                    values[j] = rounding::apply(PROFILE, 0, -row[j], values[j]);
                    mask &= mask - 1;
                }
                y = unsafe { _mm256_loadu_ps(values.as_ptr()) };
            }
            let one = _mm256_set1_ps(1.);
            let v = _mm256_div_ps(one, _mm256_add_ps(one, y));
            // SAFETY: the current eight elements are disjoint from all others.
            unsafe { _mm256_storeu_ps(row.as_mut_ptr(), v) };
        }
        super::scalar(chunks.into_remainder());
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::qwen4::{portable, Run};
    #[test]
    fn cutoff_rejects_unverified_keys() {
        assert!(!portable::may_correct(0.));
        for x in [
            f32::from_bits(0x409b38c5),
            f32::from_bits(0xbab1a5c7),
            -101.,
            101.,
        ] {
            assert!(portable::may_correct(x));
        }
    }

    #[test]
    fn saturated_and_ordinary_sigmoids() {
        let run = Run::new("fast", 1, crate::qwen4::wide_available()).unwrap();
        let mut a = alloc::vec![0.;8193];
        assert!(sigmoid_batch(run.local(), &mut a).is_err());
        for n in (0..32).chain([127, 128, 129, 255, 256, 512, 8192]) {
            for (i, x) in a.iter_mut().enumerate() {
                *x = (i as f32 - 2000.) / 31.
            }
            let mut b = a.clone();
            scalar(&mut a[..n]);
            sigmoid_batch(run.local(), &mut b[..n]).unwrap();
            assert!(a.iter().zip(&b).all(|(k, v)| k.to_bits() == v.to_bits()));
        }
        run.validate().unwrap();
    }
}
