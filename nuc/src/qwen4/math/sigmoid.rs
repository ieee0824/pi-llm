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

// Four consecutive HC streams for at most one quarter of the output.
// The caller initializes the sums and applies the scale after the last FMA.
pub(in crate::qwen4) fn sigmoid_mix(
    lane: &Lane,
    streams: [(&[f32], &[f32]); 4],
    out: &mut [f32],
) -> Result<()> {
    let n = out.len();
    if n == 0 || n > 512 || n % 8 != 0 || streams.iter().any(|(z, g)| z.len() != n || g.len() != n)
    {
        return Err("Q4 HC gate bounds");
    }
    #[cfg(target_arch = "x86_64")]
    if lane.wide() {
        // SAFETY: the lane checked AVX2, AVX-512F and FMA. All four
        // streams, including at most 2048 sigmoid inputs, share one guard.
        // No other guard is entered until the CPU is restored.
        return lane.guard(|| unsafe { wide::mix(streams, out) });
    }
    #[cfg(not(target_arch = "x86_64"))]
    let _ = lane;
    for (values, logits) in streams {
        for ((dst, &x), &g) in out.iter_mut().zip(values).zip(logits) {
            *dst = super::fma(x, super::sigmoid(g), *dst);
        }
    }
    Ok(())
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

    // Keep one audited implementation of the polynomial and corrections
    // for both the ordinary sigmoid and the HC accumulator.
    #[inline(never)]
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

    #[target_feature(enable = "avx2,avx512f,fma")]
    pub(super) unsafe fn mix(streams: [(&[f32], &[f32]); 4], out: &mut [f32]) {
        const BATCH: usize = 256;
        let mut buf = [0.; BATCH];
        for (values, logits) in streams {
            for ((dst, z), gates) in out
                .chunks_mut(BATCH)
                .zip(values.chunks(BATCH))
                .zip(logits.chunks(BATCH))
            {
                let tmp = &mut buf[..gates.len()];
                tmp.copy_from_slice(gates);
                // SAFETY: the calling CPU's guard is still active. Preserve
                // the original FP32 gate rounding before the fused update.
                unsafe { sigmoid(tmp) };
                for ((v, x), g) in dst
                    .as_chunks_mut::<8>()
                    .0
                    .iter_mut()
                    .zip(z.as_chunks::<8>().0)
                    .zip(tmp.as_chunks::<8>().0)
                {
                    // SAFETY: these are disjoint full eight-element chunks,
                    // with no requirement on their starting alignment.
                    let y = unsafe {
                        _mm256_fmadd_ps(
                            _mm256_loadu_ps(x.as_ptr()),
                            _mm256_loadu_ps(g.as_ptr()),
                            _mm256_loadu_ps(v.as_ptr()),
                        )
                    };
                    let mag = _mm256_andnot_ps(_mm256_set1_ps(-0.), y);
                    if _mm256_movemask_ps(_mm256_cmp_ps::<_CMP_LE_OQ>(
                        mag,
                        _mm256_set1_ps(f32::MAX),
                    )) == 255
                    {
                        // SAFETY: all eight destinations belong to this lane.
                        unsafe { _mm256_storeu_ps(v.as_mut_ptr(), y) };
                    } else {
                        // Keep reference handling of exceptional operands
                        // and overflow, using the original accumulator.
                        for i in 0..8 {
                            v[i] = crate::qwen4::math::fma(x[i], g[i], v[i]);
                        }
                    }
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::qwen4::{math, portable, Run};

    #[test]
    fn mix_matches_scalar_for_unaligned_inputs_corrections_and_cancellation() {
        let wide = crate::qwen4::wide_available();
        let run = Run::new("fast", 1, wide).unwrap();
        let mut norms = alloc::vec![0.; 1 + 4 * 512];
        let mut gates = norms.clone();
        for i in 1..norms.len() {
            norms[i] = (i * 31 % 367) as f32 / 17.0 - 11.;
            gates[i] = (i * 73 % 293) as f32 / 13.0 - 13.;
        }
        // The second stream must retain the nonzero rounding tail of an
        // FP32 product. Separate multiply/add would instead give zero.
        let x = f32::from_bits(1.0f32.to_bits() + 1);
        norms[1] = -(x * math::sigmoid(1.));
        gates[1] = 100.;
        norms[513] = x;
        gates[513] = 1.;
        norms[1025] = 0.;
        norms[1537] = 0.;
        gates[2..8].copy_from_slice(&[f32::INFINITY, f32::NEG_INFINITY, 80., -80., 0., -0.]);
        gates[9] = -f32::from_bits(0x409b38c5);
        gates[10] = -f32::from_bits(0xbab1a5c7);
        norms[3] = f32::INFINITY;
        norms[4] = -f32::INFINITY;
        norms[5] = f32::from_bits(1);
        for n in [8, 16, 248, 256, 264, 512] {
            let streams: [(&[f32], &[f32]); 4] = core::array::from_fn(|c| {
                let start = 1 + 512 * c;
                (&norms[start..start + n], &gates[start..start + n])
            });
            let mut got = alloc::vec![0.; n + 2];
            got[0] = -17.;
            got[n + 1] = 23.;
            sigmoid_mix(run.local(), streams, &mut got[1..=n]).unwrap();
            assert_eq!((got[0], got[n + 1]), (-17., 23.));
            assert_ne!(got[1], 0.);
            for i in 0..n {
                let mut expected = 0.;
                for (z, g) in streams {
                    expected = math::fma(z[i], math::sigmoid(g[i]), expected);
                }
                if expected.is_nan() {
                    assert!(got[i + 1].is_nan());
                } else {
                    assert_eq!(got[i + 1].to_bits(), expected.to_bits(), "n={n} i={i}");
                }
            }
        }
        run.validate().unwrap();
        assert_eq!(run.stats().entered[0], if wide { 6 } else { 0 });
    }

    #[test]
    fn mix_rejects_invalid_extents_before_guard_or_update() {
        let run = Run::new("fast", 1, crate::qwen4::wide_available()).unwrap();
        let a = [0.; 520];
        let mut out = [13.; 520];
        for n in [0, 7, 520] {
            assert!(sigmoid_mix(run.local(), [(&a[..n], &a[..n]); 4], &mut out[..n]).is_err());
        }
        let mut streams = [(&a[..8], &a[..8]); 4];
        streams[3].1 = &a[..7];
        assert!(sigmoid_mix(run.local(), streams, &mut out[..8]).is_err());
        assert!(out.iter().all(|&x| x == 13.));
        assert_eq!(run.stats().entered, [0; 4]);
        run.validate().unwrap();
    }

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
