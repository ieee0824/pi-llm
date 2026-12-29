//! Column panels contain the eight original BF16 words of each column.
//! Every FP64 lane owns one row. Parallelism is across rows, never across
//! partial sums of a single row.

use core::arch::x86_64::*;

const ROWS: usize = 8;
const COLUMN: usize = ROWS * 2;
const TILES: usize = 4;

/// # Safety
/// Requires AVX2, FMA and AVX-512F under the calling CPU's wide state
/// guard. The input has already been rounded to BF16 by the caller.
#[target_feature(enable = "avx2,fma,avx512f")]
#[inline(never)]
pub(in crate::qwen4) unsafe fn panels_bf16(x: &[f32], data: &[u8], out: &mut [f32]) {
    assert!(!x.is_empty() && x.len() <= 8192 && out.len() % ROWS == 0);
    assert_eq!(out.len().checked_mul(2 * x.len()), Some(data.len()));
    let stride = COLUMN * x.len();
    // Up to four independent dependency chains share an input broadcast.
    // A full 8192-column panel already occupies the entire 128 KiB guard.
    for (src, dst) in data
        .chunks(TILES * stride)
        .zip(out.chunks_mut(TILES * ROWS))
    {
        // SAFETY: exact lengths above and full tiles only, including the tail.
        unsafe {
            match dst.len() / ROWS {
                4 => group::<4>(x, src, dst),
                3 => group::<3>(x, src, dst),
                2 => group::<2>(x, src, dst),
                1 => group::<1>(x, src, dst),
                _ => unreachable!(),
            }
        }
    }
}

#[target_feature(enable = "avx2,fma,avx512f")]
#[inline]
unsafe fn group<const N: usize>(x: &[f32], data: &[u8], out: &mut [f32]) {
    let stride = COLUMN * x.len();
    let mut sums = [_mm512_setzero_pd(); N];
    let (blocks, tail) = x.as_chunks::<4>();
    for (i, xs) in blocks.iter().enumerate() {
        // Fixed trip count exposes upcoming loads even for a single tile.
        for (j, &v) in xs.iter().enumerate() {
            // SAFETY: column 4*i+j is present in every tile.
            unsafe {
                column(
                    &mut sums,
                    v,
                    data.as_ptr().add((4 * i + j) * COLUMN),
                    stride,
                )
            };
        }
    }
    for (j, &v) in tail.iter().enumerate() {
        // SAFETY: the remaining one to three columns are also full width.
        unsafe {
            column(
                &mut sums,
                v,
                data.as_ptr().add((blocks.len() * 4 + j) * COLUMN),
                stride,
            )
        };
    }
    for (dst, sum) in out.chunks_exact_mut(ROWS).zip(sums) {
        // SAFETY: the eight lanes fit in this full, possibly unaligned tile.
        unsafe { _mm256_storeu_ps(dst.as_mut_ptr(), _mm512_cvtpd_ps(sum)) };
    }
}

#[target_feature(enable = "avx2,fma,avx512f")]
#[inline]
unsafe fn column<const N: usize>(sums: &mut [__m512d; N], v: f32, src: *const u8, stride: usize) {
    let x = _mm256_set1_ps(v);
    for (tile, sum) in sums.iter_mut().enumerate() {
        // SAFETY: src points to the current 16-byte column in the first of
        // N contiguous tiles. Each subsequent tile starts stride bytes later.
        let words = unsafe { _mm_loadu_si128(src.add(tile * stride).cast()) };
        let bits = _mm256_slli_epi32::<16>(_mm256_cvtepu16_epi32(words));
        let w = _mm256_castsi256_ps(bits);
        // Preserve the FP32 rounding (including underflow) before widening.
        let product = _mm256_mul_ps(x, w);
        *sum = _mm512_add_pd(*sum, _mm512_cvtps_pd(product));
    }
}

#[cfg(all(test, not(target_os = "uefi")))]
mod tests {
    extern crate std;
    use super::*;
    use alloc::{vec, vec::Vec};

    fn supported() -> bool {
        std::is_x86_feature_detected!("avx2")
            && std::is_x86_feature_detected!("fma")
            && std::is_x86_feature_detected!("avx512f")
    }

    #[test]
    fn unaligned_panels_match_scalar_and_row_major() {
        if !supported() {
            return;
        }
        let mut seed = 0xd32e_5a19u32;
        let mut sample = || {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            let bits = (seed as i32 as f32 / 123456789.).to_bits();
            f32::from_bits(bits & 0xffff_0000)
        };
        for (cols, tiles) in [
            (1, 1),
            (6, 2),
            (7, 3),
            (16, 0),
            (256, 7),
            (256, 16),
            (2048, 3),
            (2048, 4),
            (8192, 1),
        ] {
            let rows = tiles * ROWS;
            let x: Vec<_> = (0..cols).map(|_| sample()).collect();
            let mut plain = vec![0u8; rows * cols * 2];
            let mut packed = vec![0u8; 1 + plain.len()];
            let mut want = vec![0f32; rows];
            for (r, result) in want.iter_mut().enumerate() {
                let mut sum = 0.0f64;
                for (c, &v) in x.iter().enumerate() {
                    let w = sample();
                    let bytes = w.to_le_bytes();
                    let p = 2 * (r * cols + c);
                    let q = 1 + 2 * ((r / ROWS * cols + c) * ROWS + r % ROWS);
                    plain[p..p + 2].copy_from_slice(&bytes[2..]);
                    packed[q..q + 2].copy_from_slice(&bytes[2..]);
                    sum += (v * w) as f64;
                }
                *result = sum as f32;
            }
            let mut got = vec![f32::NAN; rows + 2];
            // SAFETY: this host's ISA and OS vector support were checked.
            unsafe { panels_bf16(&x, &packed[1..], &mut got[1..1 + rows]) };
            assert!(got[0].is_nan() && got[rows + 1].is_nan());
            for (r, (&a, &b)) in got[1..].iter().zip(&want).enumerate() {
                assert_eq!(a.to_bits(), b.to_bits(), "cols={cols}, row={r}");
            }
            if cols % 16 == 0 && rows != 0 {
                let mut reference = vec![0.; rows];
                // SAFETY: same checks, with complete row-major BF16 rows.
                unsafe { super::super::batch(true, &x, &plain, cols * 2, &mut reference) };
                assert!(reference
                    .iter()
                    .zip(&want)
                    .all(|(a, b)| a.to_bits() == b.to_bits()));
            }
        }
    }

    #[test]
    fn preserves_column_order_product_underflow_and_signed_subnormals() {
        if !supported() {
            return;
        }
        let huge = (1u64 << 60) as f32;
        let small = f32::from_bits((127 - 75) << 23);
        let sub = f32::from_bits(1 << 16);
        let mut x = [1.0; 16];
        x[4] = small;
        x[5] = small;
        x[6] = -sub;
        let mut packed = [0u8; 16 * COLUMN];
        let mut set = |r: usize, c: usize, w: f32| {
            let offset = c * COLUMN + 2 * r;
            packed[offset..offset + 2].copy_from_slice(&w.to_le_bytes()[2..]);
        };
        // The first two rows differ only in order. The third requires f64.
        for (r, row) in [
            [huge, 1., -huge],
            [huge, -huge, 1.],
            [16777216., 1., -16777216.],
        ]
        .into_iter()
        .enumerate()
        {
            for (c, w) in row.into_iter().enumerate() {
                set(r, c, w);
            }
        }
        // Each 2^-150 product rounds to zero before entering the sum.
        set(3, 4, small);
        set(3, 5, small);
        set(4, 0, sub);
        set(5, 0, -sub);
        set(6, 6, 1.);
        set(7, 0, 1.);
        set(7, 1, f32::EPSILON / 2.);
        set(7, 2, f32::EPSILON / 4.);
        let mut got = [f32::NAN; ROWS];
        // SAFETY: same host capability checks as above.
        unsafe { panels_bf16(&x, &packed, &mut got) };
        let want = [0., 1., 1., 0., sub, -sub, -sub, 1. + f32::EPSILON];
        assert_eq!(got.map(f32::to_bits), want.map(f32::to_bits));
    }
}
