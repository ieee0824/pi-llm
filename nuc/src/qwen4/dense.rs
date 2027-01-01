//! Dense GGUF rows in their original layout. The F32 reduction is across
//! columns. BF16 has a serial FP64 sum, so SIMD lanes must be separate rows.
#![cfg(target_arch = "x86_64")]

mod bf16;
mod exact;
pub(super) use exact::exact_panels;
mod mixer;
use super::math::reduce16;
pub(super) use bf16::panels_bf16;
use core::arch::x86_64::*;
pub(super) use mixer::{mix_bf16, mix_exact};

/// # Safety
/// AVX2, FMA and AVX-512F are available and the caller holds this CPU's
/// wide state guard. BF16 inputs have already been rounded by the caller.
#[target_feature(enable = "avx2,fma,avx512f")]
#[inline(never)]
pub(super) unsafe fn batch(bf16: bool, x: &[f32], data: &[u8], stride: usize, dst: &mut [f32]) {
    assert!(!x.is_empty() && x.len() <= 8192 && x.len() % 16 == 0);
    assert_eq!(stride, x.len() * if bf16 { 2 } else { 4 });
    assert!(data.len() % stride == 0 && data.len() / stride == dst.len());
    if bf16 {
        for (b, y) in data.chunks(8 * stride).zip(dst.chunks_mut(8)) {
            // For a short final tile repeat a valid row in unused lanes.
            // No full-width load ever extends into the next row or page.
            let rows: [*const u8; 8] =
                core::array::from_fn(|r| b[r.min(y.len() - 1) * stride..].as_ptr());
            let mut sum = _mm512_setzero_pd();
            for (i, xs) in x.chunks_exact(8).enumerate() {
                // SAFETY: each row has 2*x.len() bytes. Each load takes
                // exactly eight consecutive BF16 values at column 8*i.
                let load = |r: usize| unsafe {
                    _mm256_set_m128i(
                        _mm_loadu_si128(rows[r + 4].add(16 * i).cast()),
                        _mm_loadu_si128(rows[r].add(16 * i).cast()),
                    )
                };
                let (a, b, c, d) = (load(0), load(1), load(2), load(3));
                // Transpose an 8x4 tile of pairs. Each dword now has the
                // low and high BF16 weights of two consecutive columns.
                let ab0 = _mm256_unpacklo_epi32(a, b);
                let ab1 = _mm256_unpackhi_epi32(a, b);
                let cd0 = _mm256_unpacklo_epi32(c, d);
                let cd1 = _mm256_unpackhi_epi32(c, d);
                let pairs = [
                    _mm256_unpacklo_epi64(ab0, cd0),
                    _mm256_unpackhi_epi64(ab0, cd0),
                    _mm256_unpacklo_epi64(ab1, cd1),
                    _mm256_unpackhi_epi64(ab1, cd1),
                ];
                for (j, pair) in pairs.into_iter().enumerate() {
                    let lo = _mm256_slli_epi32::<16>(pair);
                    let hi = _mm256_and_si256(pair, _mm256_set1_epi32(-65536));
                    let p0 = _mm256_mul_ps(_mm256_set1_ps(xs[2 * j]), _mm256_castsi256_ps(lo));
                    let p1 = _mm256_mul_ps(_mm256_set1_ps(xs[2 * j + 1]), _mm256_castsi256_ps(hi));
                    // Round each product to FP32 before widening, then keep
                    // the exact left-to-right FP64 addition dependency.
                    sum = _mm512_add_pd(sum, _mm512_cvtps_pd(p0));
                    sum = _mm512_add_pd(sum, _mm512_cvtps_pd(p1));
                }
            }
            let mut result = [0.0; 8];
            // SAFETY: result has room for all eight narrowed lanes.
            unsafe { _mm256_storeu_ps(result.as_mut_ptr(), _mm512_cvtpd_ps(sum)) };
            y.copy_from_slice(&result[..y.len()]);
        }
    } else {
        let n = dst.len() / 4 * 4;
        let (body, tail) = dst.split_at_mut(n);
        for (b, y) in data[..n * stride]
            .chunks_exact(4 * stride)
            .zip(body.chunks_exact_mut(4))
        {
            // SAFETY: all four rows are complete, checked above.
            unsafe { f32_rows::<4, false>(x, b, stride, y) };
        }
        for (b, y) in data[n * stride..]
            .chunks_exact(stride)
            .zip(tail.chunks_exact_mut(1))
        {
            // SAFETY: one complete row, including a one-row shared gate.
            unsafe { f32_rows::<1, false>(x, b, stride, y) };
        }
    }
}

#[target_feature(enable = "avx2,fma,avx512f")]
#[inline]
unsafe fn f32_rows<const N: usize, const UPPER: bool>(
    x: &[f32],
    data: &[u8],
    stride: usize,
    dst: &mut [f32],
) {
    let mut sums = [_mm512_setzero_ps(); N];
    for (i, xs) in x.chunks_exact(16).enumerate() {
        // SAFETY: exactly 16 consecutive inputs per group.
        let v = unsafe { _mm512_loadu_ps(xs.as_ptr()) };
        for (r, s) in sums.iter_mut().enumerate() {
            // SAFETY: exactly N rows. The compact layout was checked
            // byte for byte, including signed zero, before publication.
            let w = unsafe {
                let base = data.as_ptr().add(r * stride);
                if UPPER {
                    let words = _mm256_loadu_si256(base.add(i * 32).cast());
                    _mm512_castsi512_ps(_mm512_slli_epi32::<16>(_mm512_cvtepu16_epi32(words)))
                } else {
                    _mm512_loadu_ps(base.add(i * 64).cast())
                }
            };
            *s = _mm512_fmadd_ps(v, w, *s);
        }
    }
    for (y, s) in dst.iter_mut().zip(sums) {
        let mut lanes = [0.0; 16];
        // SAFETY: lanes has exactly 16 elements. Use the reference reduction
        // tree, which is different from a generic horizontal FP32 addition.
        unsafe { _mm512_storeu_ps(lanes.as_mut_ptr(), s) };
        *y = reduce16(lanes);
    }
}

/// # Safety
/// AVX2, AVX-512F and FMA must be enabled under this CPU's wide guard.
#[target_feature(enable = "avx2,fma,avx512f")]
#[inline(never)]
pub(super) unsafe fn router16(x: &[f32], data: &[u8], out: &mut [f32]) {
    assert!(x.len() == super::D && out.len() % 8 == 0);
    let stride = 2 * super::D;
    assert_eq!(out.len().checked_mul(stride), Some(data.len()));
    for (b, y) in data.chunks_exact(8 * stride).zip(out.chunks_exact_mut(8)) {
        // SAFETY: eight complete rows. Input remains unrounded FP32.
        unsafe { f32_rows::<8, true>(x, b, stride, y) };
    }
}

#[cfg(all(test, not(target_os = "uefi")))]
mod tests {
    use super::super::quant::fma;
    use super::*;
    use alloc::vec;

    #[test]
    fn dense_matches_scalar_including_odd_unaligned_tiles() {
        extern crate std;
        if !(std::is_x86_feature_detected!("avx2")
            && std::is_x86_feature_detected!("fma")
            && std::is_x86_feature_detected!("avx512f"))
        {
            return;
        }
        let mut seed = 0x28a1_7bbc_u32;
        let mut rnd = || {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            seed as i32 as f32 / 123456789.
        };
        let trunc = |x: f32| f32::from_bits(x.to_bits() & 0xffff_0000);
        for bf in [false, true] {
            for (cols, rows) in [(16, 1), (32, 4), (256, 7), (2048, 9), (8192, 13)] {
                let stride = cols * if bf { 2 } else { 4 };
                let x: alloc::vec::Vec<_> = (0..cols)
                    .map(|_| if bf { trunc(rnd()) } else { rnd() })
                    .collect();
                let mut storage = vec![0u8; 1 + stride * rows];
                let data = &mut storage[1..];
                let mut expected = vec![0f32; rows];
                for (row, y) in data.chunks_exact_mut(stride).zip(&mut expected) {
                    let mut sum = 0.0f64;
                    let mut lanes = [0.0f32; 16];
                    for (j, &v) in x.iter().enumerate() {
                        let w = rnd();
                        if bf {
                            row[2 * j..][..2].copy_from_slice(&w.to_le_bytes()[2..]);
                            sum += (v * trunc(w)) as f64;
                        } else {
                            row[4 * j..][..4].copy_from_slice(&w.to_le_bytes());
                            lanes[j % 16] = fma(v, w, lanes[j % 16]);
                        }
                    }
                    *y = if bf { sum as f32 } else { reduce16(lanes) };
                }
                let mut got = vec![f32::NAN; rows + 2];
                // SAFETY: the host feature checks include OS support.
                unsafe { batch(bf, &x, data, stride, &mut got[1..=rows]) };
                assert!(got[0].is_nan() && got[rows + 1].is_nan());
                for (i, (&a, b)) in got[1..=rows].iter().zip(expected).enumerate() {
                    assert_eq!(a.to_bits(), b.to_bits(), "bf16={bf} cols={cols} row={i}");
                }
            }
        }

        // If the column order changes, 2^60 + 1 - 2^60 can become 1.
        let mut row = [0u8; 32];
        for (j, w) in [1u64 << 60, 1, 1u64 << 60].into_iter().enumerate() {
            let v = if j == 2 { -(w as f32) } else { w as f32 };
            row[2 * j..][..2].copy_from_slice(&v.to_le_bytes()[2..]);
        }
        let mut out = [1.0f32; 1];
        // SAFETY: same feature checks, one full row.
        unsafe { batch(true, &[1.0; 16], &row, 32, &mut out) };
        assert_eq!(out[0].to_bits(), 0);

        // Two products of 2^-150 each round to zero in f32. Widening
        // the operands instead would leave the smallest subnormal.
        let tiny = f32::from_bits((127 - 75) << 23);
        row.fill(0);
        row[..2].copy_from_slice(&tiny.to_le_bytes()[2..]);
        row[2..4].copy_from_slice(&tiny.to_le_bytes()[2..]);
        // SAFETY: same feature checks, one full row.
        unsafe { batch(true, &[tiny; 16], &row, 32, &mut out) };
        assert_eq!(out[0].to_bits(), 0);
    }
}
