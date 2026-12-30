//! Independent streams and order-preserving selection on the BSP. x86-64
//! uses only the SSE2 baseline of this EFI. No change to CR4 or XCR0.
use super::{math, Result, D, VOCAB};

#[cfg(target_arch = "x86_64")]
use core::arch::x86_64::*;

pub(super) fn finite(x: &[f32]) -> bool {
    #[cfg(target_arch = "x86_64")]
    {
        let mut groups = x.chunks_exact(16);
        // SAFETY: SSE2 on the baseline target. All four unaligned loads
        // remain within a 16-word group. Test bits without comparing NaNs.
        unsafe {
            let mag = _mm_set1_epi32(i32::MAX);
            let max = _mm_set1_epi32(0x7f7fffff);
            for b in groups.by_ref() {
                let invalid = |at| {
                    let u = _mm_loadu_si128(b.as_ptr().add(at).cast());
                    _mm_cmpgt_epi32(_mm_and_si128(u, mag), max)
                };
                let ab = _mm_or_si128(invalid(0), invalid(4));
                let cd = _mm_or_si128(invalid(8), invalid(12));
                if _mm_movemask_epi8(_mm_or_si128(ab, cd)) != 0 {
                    return false;
                }
            }
        }
        groups.remainder().iter().all(|v| v.is_finite())
    }
    #[cfg(not(target_arch = "x86_64"))]
    x.iter().all(|v| v.is_finite())
}

/// Called only after the decoder's finite check. Any block whose values
/// never exceed the runner-up cannot affect either ID, even on exact ties.
pub(super) fn top(scores: &[f32]) -> Result<[u32; 2]> {
    if !(2..=VOCAB).contains(&scores.len()) {
        return Err("score dimensions");
    }
    let mut ids = [u32::MAX; 2];
    let mut high = [f32::NEG_INFINITY; 2];
    for (index, block) in scores.chunks(16).enumerate() {
        #[cfg(target_arch = "x86_64")]
        if block.len() == 16 {
            // SAFETY: complete block, SSE2 baseline, unaligned reads only.
            let any = unsafe {
                let m = _mm_set1_ps(high[1]);
                let gt = |at| _mm_cmpgt_ps(_mm_loadu_ps(block.as_ptr().add(at)), m);
                _mm_movemask_ps(_mm_or_ps(_mm_or_ps(gt(0), gt(4)), _mm_or_ps(gt(8), gt(12))))
            };
            if any == 0 {
                continue;
            }
        }
        for (j, &v) in block.iter().enumerate() {
            let id = (index * 16 + j) as u32;
            if v > high[0] {
                high = [v, high[0]];
                ids = [id, ids[0]];
            } else if v > high[1] {
                high[1] = v;
                ids[1] = id;
            }
        }
    }
    Ok(ids)
}

pub(super) fn rms4(x: &[f32], gamma: &[f32], dst: &mut [f32]) {
    assert!(x.len() == 4 * D && gamma.len() == x.len() && dst.len() == x.len());
    #[cfg(target_arch = "x86_64")]
    {
        let mut totals = [0f64; 4];
        // SAFETY: each stream has D entries, D is divisible by four. Use
        // packed doubles across streams only, never across columns.
        unsafe {
            let mut ab = _mm_setzero_pd();
            let mut cd = _mm_setzero_pd();
            for i in (0..D).step_by(4) {
                let sq = |r: usize| {
                    let v = _mm_loadu_ps(x.as_ptr().add(r * D + i));
                    _mm_mul_ps(v, v)
                };
                let (mut a, mut b, mut c, mut d) = (sq(0), sq(1), sq(2), sq(3));
                _MM_TRANSPOSE4_PS(&mut a, &mut b, &mut c, &mut d);
                for v in [a, b, c, d] {
                    ab = _mm_add_pd(ab, _mm_cvtps_pd(v));
                    cd = _mm_add_pd(cd, _mm_cvtps_pd(_mm_movehl_ps(v, v)));
                }
            }
            _mm_storeu_pd(totals.as_mut_ptr(), ab);
            _mm_storeu_pd(totals.as_mut_ptr().add(2), cd);
        }
        for (j, total) in totals.into_iter().enumerate() {
            let inv = 1. / math::sqrt((total / D as f64) as f32 + 1e-6);
            let group = j * D..(j + 1) * D;
            let (input, w) = (&x[group.clone()], &gamma[group.clone()]);
            for ((z, &v), &scale) in dst[group].iter_mut().zip(input).zip(w) {
                *z = (v * inv) * scale;
            }
        }
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        dst.copy_from_slice(x);
        for (v, g) in dst.chunks_mut(D).zip(gamma.chunks(D)) {
            math::rms(v, g)
        }
    }
}

#[cfg(test)]
mod tests {
    use super::super::decoder::best_two;
    use super::*;
    use alloc::{vec, vec::Vec};

    #[test]
    fn extrema_ties_cross_blocks_in_id_order() {
        let mut data: Vec<_> = (0..VOCAB + 2).map(|i| (i % 13) as f32 - 23.).collect();
        let x = &mut data[1..=VOCAB];
        for len in [0, 1, 2, 3, 15, 16, 17, 31, 32, 33, 127, VOCAB] {
            assert_eq!(top(&x[..len]), best_two(&x[..len]));
        }
        x.fill(-0.);
        x[2] = 0.;
        assert_eq!(top(x), Ok([0, 1]));
        x[15] = 1.;
        x[31] = 1.;
        x[32] = 2.;
        x[16384] = 1.;
        assert_eq!(top(x), Ok([32, 15]));
        for (j, v) in x.iter_mut().enumerate() {
            *v = j as f32;
        }
        assert_eq!(top(x), best_two(x));
        x.reverse();
        assert_eq!(top(x), best_two(x));
        let mut block = [f32::MAX; 49];
        for i in 0..block.len() {
            for v in [
                f32::NAN,
                f32::from_bits(0x7f800001),
                f32::INFINITY,
                f32::NEG_INFINITY,
            ] {
                block[i] = v;
                assert!(!finite(&block));
            }
            block[i] = -f32::MAX;
            assert!(finite(&block));
        }
    }

    #[test]
    fn preserve_each_rms_column_order_and_signed_zero() {
        let mut s = 0x33272a1bu32;
        let mut rand = || {
            s = s.wrapping_mul(1664525).wrapping_add(1013904223);
            f32::from_bits((s & 0x807fffff) | ((96 + (s % 59)) << 23))
        };
        let mut x: Vec<_> = (0..4 * D).map(|_| rand()).collect();
        let weights: Vec<_> = (0..x.len()).map(|_| rand()).collect();
        x[..D].fill(-0.);
        x[D + 3] = f32::from_bits(1);
        x[2 * D + 6] = 0.;
        let mut out = vec![f32::NAN; x.len()];
        rms4(&x, &weights, &mut out);
        for (v, g) in x.chunks_mut(D).zip(weights.chunks(D)) {
            math::rms(v, g);
        }
        for (a, b) in x.iter().zip(out) {
            assert_eq!(a.to_bits(), b.to_bits());
        }
    }
}

/// Exercise the generated BSP code as part of the small Q8 fixture. No
/// user input, no worker job, and no score leaves RAM.
pub(super) fn probe() -> Result<()> {
    use alloc::{vec, vec::Vec};
    let mut x: Vec<_> = (0..4 * D)
        .map(|i| (i as i32 % 451 - 225) as f32 * 0.00083)
        .collect();
    let mut w: Vec<_> = (0..4 * D)
        .map(|i| (i as i32 % 277 - 138) as f32 * 0.015)
        .collect();
    x[0] = -0.;
    x[2 * D..3 * D].fill(-0.);
    x[3 * D + 17] = f32::from_bits(1);
    w[121] = 0.;
    let mut y = vec![f32::NAN; 4 * D];
    rms4(&x, &w, &mut y);
    for (a, b) in x.chunks_mut(D).zip(w.chunks(D)) {
        math::rms(a, b);
    }
    if !finite(&y) || x.iter().zip(&y).any(|(a, b)| a.to_bits() != b.to_bits()) {
        return Err("Q4 RMS order");
    }
    for len in [2, 15, 16, 17, 31, 32, 33, 4 * D] {
        if top(&y[..len])? != super::decoder::best_two(&y[..len])? {
            return Err("Q4 top scores");
        }
    }
    y.fill(-0.);
    y[15] = 2.;
    y[32] = 2.;
    y[33] = 1.;
    if top(&y)? != [15, 32] {
        return Err("Q4 top ties");
    }
    for j in [0, 4, 9, 15, 16, 31, 4 * D - 1] {
        y[j] = f32::INFINITY;
        if finite(&y) {
            return Err("Q4 finite");
        }
        y[j] = 0.;
    }
    Ok(())
}
