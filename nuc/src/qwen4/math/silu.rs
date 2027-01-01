//! SIMD form of the GGML vector exponential used by SiLU and softmax.
//! The scalar sigmoid uses a different exponential and must stay separate.
use crate::qwen4::{parallel::Lane, Result};

pub(in crate::qwen4) fn silu_batch(lane: &Lane, x: &mut [f32]) -> Result<()> {
    if x.len() > 8192 {
        return Err("Q4 SiLU bounds");
    }
    #[cfg(target_arch = "x86_64")]
    if lane.wide() {
        // SAFETY: guard verifies and preserves this CPU's wide state.
        return lane.guard(|| unsafe { wide::silu(x) });
    }
    #[cfg(not(target_arch = "x86_64"))]
    let _ = lane;
    for v in x {
        *v = super::silu(*v);
    }
    Ok(())
}

pub(in crate::qwen4) fn softmax_batch(lane: &Lane, x: &mut [f32]) -> Result<()> {
    softmax_impl::<false>(lane, x)
}

pub(in crate::qwen4) fn softmax_masked_batch(lane: &Lane, x: &mut [f32]) -> Result<()> {
    softmax_impl::<true>(lane, x)
}

fn softmax_impl<const MASKED: bool>(lane: &Lane, x: &mut [f32]) -> Result<()> {
    if x.len() > crate::qwen4::MAX_CTX {
        return Err("Q4 softmax bounds");
    }
    #[cfg(target_arch = "x86_64")]
    if lane.wide() {
        // SAFETY: guard verifies and preserves this CPU's wide state.
        return lane.guard(|| unsafe { wide::softmax::<MASKED>(x) });
    }
    #[cfg(not(target_arch = "x86_64"))]
    let _ = lane;
    super::softmax(x);
    Ok(())
}

#[cfg(target_arch = "x86_64")]
mod wide {
    use core::arch::x86_64::*;

    // Preserve the scalar profile corrections outside the polynomial's
    // domain, even if a block mixes normal and exceptional inputs.
    #[cold]
    #[target_feature(enable = "avx512f,fma")]
    unsafe fn repair(x: __m512, y: __m512, mut mask: u16) -> __m512 {
        let mut src = [0.; 16];
        let mut dst = [0.; 16];
        // SAFETY: both arrays hold exactly one ZMM register.
        unsafe {
            _mm512_storeu_ps(src.as_mut_ptr(), x);
            _mm512_storeu_ps(dst.as_mut_ptr(), y);
        }
        while mask != 0 {
            let i = mask.trailing_zeros() as usize;
            dst[i] = super::super::vector_exp(src[i]);
            mask &= mask - 1;
        }
        // SAFETY: all sixteen elements have been initialized.
        unsafe { _mm512_loadu_ps(dst.as_ptr()) }
    }

    #[inline]
    #[target_feature(enable = "avx512f,fma")]
    unsafe fn exp16(x: __m512) -> __m512 {
        let c = |bits| _mm512_set1_ps(f32::from_bits(bits));
        let shift = _mm512_set1_ps(12582912.);
        let z = _mm512_fmadd_ps(x, c(0x3fb8aa3b), shift);
        let n = _mm512_sub_ps(z, shift);
        let abs = _mm512_castsi512_ps(_mm512_and_si512(
            _mm512_castps_si512(n),
            _mm512_set1_epi32(i32::MAX),
        ));
        let normal = _mm512_cmp_ps_mask::<_CMP_LE_OQ>(abs, _mm512_set1_ps(126.));
        let n = _mm512_maskz_mov_ps(normal, n);
        let r = _mm512_fnmadd_ps(n, c(0x3f317200), _mm512_maskz_mov_ps(normal, x));
        let b = _mm512_fnmadd_ps(n, c(0x35bfbe8e), r);
        let u = _mm512_mul_ps(b, b);
        let lo = _mm512_fmadd_ps(c(0x3e2aaf33), b, c(0x3efffedb));
        let hi = _mm512_fmadd_ps(c(0x3c072010), b, c(0x3d2b9f17));
        let j = _mm512_fmadd_ps(
            _mm512_fmadd_ps(hi, u, lo),
            u,
            _mm512_mul_ps(c(0x3f7ffff6), b),
        );
        let scale = _mm512_castsi512_ps(_mm512_slli_epi32::<23>(_mm512_add_epi32(
            _mm512_cvttps_epi32(n),
            _mm512_set1_epi32(127),
        )));
        let y = _mm512_fmadd_ps(j, scale, scale);
        if normal == u16::MAX {
            y
        } else {
            // SAFETY: same CPU and enabled features as this function.
            unsafe { repair(x, y, !normal) }
        }
    }

    #[target_feature(enable = "avx512f,fma")]
    pub(super) unsafe fn silu(x: &mut [f32]) {
        for row in x.chunks_mut(16) {
            let mask = u16::MAX >> (16 - row.len());
            // SAFETY: only the row's actual elements are accessed, including
            // when a short final row ends immediately before a page boundary.
            unsafe {
                let a = _mm512_maskz_loadu_ps(mask, row.as_ptr());
                let neg = _mm512_castsi512_ps(_mm512_xor_si512(
                    _mm512_castps_si512(a),
                    _mm512_set1_epi32(i32::MIN),
                ));
                let d = _mm512_add_ps(_mm512_set1_ps(1.), exp16(neg));
                _mm512_mask_storeu_ps(row.as_mut_ptr(), mask, _mm512_div_ps(a, d));
            }
        }
    }

    #[target_feature(enable = "avx512f,fma")]
    pub(super) unsafe fn softmax<const MASKED: bool>(x: &mut [f32]) {
        let max = x.iter().copied().fold(f32::NEG_INFINITY, f32::max);
        let max = _mm512_set1_ps(max);
        let mut sum = 0.0f64;
        for row in x.chunks_mut(16) {
            let mask = u16::MAX >> (16 - row.len());
            // SAFETY: only the row's actual elements are accessed. Padding
            // lanes contribute +0.0 after exponentiation, as in math::softmax.
            let y = unsafe {
                let a = _mm512_maskz_loadu_ps(mask, row.as_ptr());
                let centered = _mm512_maskz_sub_ps(mask, a, max);
                let y = if MASKED {
                    // Test after subtraction: -inf - -inf is NaN and must
                    // still take the usual repair path. Only exp(-inf) is
                    // known to be +0, outside the rounding profile.
                    let excluded = _mm512_cmpeq_epi32_mask(
                        _mm512_castps_si512(centered),
                        _mm512_set1_epi32(f32::NEG_INFINITY.to_bits() as i32),
                    );
                    let live = mask & !excluded;
                    if live == 0 {
                        _mm512_setzero_ps()
                    } else {
                        let e = exp16(_mm512_maskz_mov_ps(live, centered));
                        _mm512_maskz_mov_ps(live, e)
                    }
                } else {
                    _mm512_maskz_mov_ps(mask, exp16(centered))
                };
                _mm512_mask_storeu_ps(row.as_mut_ptr(), mask, y);
                y
            };
            // Each 128-bit quarter computes (a + b) + (c + d) in FP32.
            // Keep the four results in order for the serial FP64 addition.
            let pairs = _mm512_add_ps(y, _mm512_permute_ps::<0xb1>(y));
            let groups = _mm512_add_ps(pairs, _mm512_permute_ps::<0x4e>(pairs));
            let packed = _mm512_maskz_compress_ps(0x1111, groups);
            let mut partial = [0.; 4];
            // SAFETY: the first four packed elements fit exactly.
            unsafe { _mm_storeu_ps(partial.as_mut_ptr(), _mm512_castps512_ps128(packed)) };
            for group in partial.into_iter().take(row.len().div_ceil(4)) {
                sum += group as f64;
            }
        }
        let inv = (1.0 / sum) as f32;
        for v in x {
            *v *= inv;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::qwen4::{math, Run};

    fn compare(lane: &Lane, input: &[f32]) {
        for softmax in [false, true] {
            let mut reference = input.to_vec();
            let mut padded = alloc::vec![123.5; input.len() + 2];
            let actual = &mut padded[1..1 + input.len()];
            actual.copy_from_slice(input);
            if softmax {
                math::softmax(&mut reference);
                softmax_batch(lane, actual).unwrap();
            } else {
                for v in &mut reference {
                    *v = math::silu(*v);
                }
                silu_batch(lane, actual).unwrap();
            }
            for (i, (a, b)) in actual.iter().zip(reference).enumerate() {
                assert_eq!(
                    a.to_bits(),
                    b.to_bits(),
                    "softmax={softmax} n={} i={i}",
                    input.len()
                );
            }
            assert_eq!(padded[0], 123.5);
            assert_eq!(padded[input.len() + 1], 123.5);
        }
    }

    fn compare_masked(lane: &Lane, input: &[f32]) {
        let mut reference = input.to_vec();
        softmax_batch(lane, &mut reference).unwrap();
        let mut guarded = alloc::vec![123.5; input.len() + 2];
        let actual = &mut guarded[1..1 + input.len()];
        actual.copy_from_slice(input);
        softmax_masked_batch(lane, actual).unwrap();
        for (i, (a, b)) in actual.iter().zip(reference).enumerate() {
            assert_eq!(a.to_bits(), b.to_bits(), "masked n={} i={i}", input.len());
        }
        assert_eq!(guarded[0], 123.5);
        assert_eq!(guarded[input.len() + 1], 123.5);
    }

    fn masked_cases(lane: &Lane) {
        let neg = f32::NEG_INFINITY;
        // Mix whole excluded rows, masked four-position groups, regular
        // scores, and finite values needing repair, with every tail length.
        let mut scores = [neg; 64];
        scores[0..4].copy_from_slice(&[-0., 0., -89., -104.]);
        scores[8..12].copy_from_slice(&[-1., -105., f32::MIN, -0.001]);
        scores[32..36].copy_from_slice(&[-2., 0., -f32::MIN_POSITIVE, -87.]);
        for n in 0..=scores.len() {
            compare_masked(lane, &scores[..n]);
        }
        compare_masked(lane, &[neg; 17]);
        compare_masked(lane, &[neg, 1., f32::INFINITY, f32::MIN]);
        compare_masked(lane, &[neg, f32::NAN, 0., -0.]);
        compare_masked(lane, &[f32::MIN, f32::MAX, neg, 0.]);
    }

    fn exercise(lane: &Lane) {
        masked_cases(lane);
        let edge = (126.5f32 * core::f32::consts::LN_2).to_bits();
        let mut v = alloc::vec![
            0.,
            -0.,
            f32::from_bits(1),
            -f32::from_bits(1),
            f32::MIN_POSITIVE,
            -f32::MIN_POSITIVE,
            -89.,
            -104.,
            -105.
        ];
        for bits in edge - 3..=edge + 3 {
            v.push(-f32::from_bits(bits));
        }
        compare(lane, &v);
        v.extend((edge - 3..=edge + 3).map(f32::from_bits));
        v.extend([89., 104., f32::MIN, f32::MAX]);
        compare(lane, &v);
        let mut seed = 0x7b0a19cdu32;
        for n in (0..=33).chain([127, 256, 511, 2048, 8191, 8192]) {
            let random: alloc::vec::Vec<_> = (0..n)
                .map(|_| {
                    seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                    (seed as i32) as f32 * (8. / 2147483648.)
                })
                .collect();
            compare(lane, &random);
        }
        let mut large = alloc::vec![1.; 8193];
        assert!(silu_batch(lane, &mut large).is_err());
        assert!(large.iter().all(|&v| v == 1.));
        for len in [
            8193,
            16384,
            crate::qwen4::MAX_CTX - 1,
            crate::qwen4::MAX_CTX,
        ] {
            let mut scores = alloc::vec![f32::NEG_INFINITY; len];
            scores[len - 2..].copy_from_slice(&[0., 1.]);
            compare_masked(lane, &scores);
            let mut expected = scores.clone();
            math::softmax(&mut expected);
            softmax_batch(lane, &mut scores).unwrap();
            assert!(scores
                .iter()
                .zip(expected)
                .all(|(a, b)| a.to_bits() == b.to_bits()));
        }
        large.resize(crate::qwen4::MAX_CTX + 1, 1.);
        assert!(softmax_batch(lane, &mut large).is_err());
        assert!(softmax_masked_batch(lane, &mut large).is_err());
        assert!(large.iter().all(|&v| v == 1.));
    }

    #[test]
    fn gate_batches_match_scalar_bits_including_tails() {
        exercise(&Lane::default());
        if crate::qwen4::wide_available() {
            let run = Run::new("rows", 1, true).unwrap();
            run.split(&mut [()], 1, |lane, _, _| {
                exercise(lane);
                Ok(())
            })
            .unwrap();
            run.validate().unwrap();
        }
    }
}
