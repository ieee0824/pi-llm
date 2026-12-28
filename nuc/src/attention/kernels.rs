//! One Coder 3B GQA group. The query dimension and accumulation order
//! are fixed. No changes to softmax, BF16 cache, or the order of time steps.
use crate::{net::exp, wide_exp::exp16, CTX};
use core::arch::x86_64::*;

pub type CacheRow = [u16; 128];
pub type Row = [f32; 128];
pub type Scores = [[f32; CTX]; 8];
const SCALE: f32 = 1. / core::f32::consts::SQRT_2 / 8.;

#[inline]
fn check(keys: &[CacheRow], values: &[CacheRow], query: &[Row], dest: &[Row]) {
    assert!((1..=CTX).contains(&keys.len()));
    assert_eq!(keys.len(), values.len());
    assert_eq!((query.len(), dest.len()), (8, 8));
}

#[inline(never)]
fn normalize(scores: &mut Scores, n: usize) {
    for row in scores {
        let scores = &mut row[..n];
        let peak = scores.iter().fold(f32::NEG_INFINITY, |v, &x| v.max(x));
        let mut sum = 0.;
        for x in &mut *scores {
            *x = exp(*x - peak);
            sum += *x;
        }
        let inv = 1. / sum;
        for x in scores {
            *x *= inv;
        }
    }
}

// SAFETY: one unaligned 8 byte load starting at the indicated group.
#[inline(always)]
unsafe fn four(p: *const u16) -> __m128 {
    unsafe {
        let src = _mm_loadl_epi64(p.cast());
        _mm_castsi128_ps(_mm_unpacklo_epi16(_mm_setzero_si128(), src))
    }
}

#[inline(never)]
pub fn sse(
    keys: &[CacheRow],
    values: &[CacheRow],
    query: &[Row],
    dest: &mut [Row],
    scores: &mut Scores,
) {
    check(keys, values, query, dest);
    // SAFETY: x86-64 has SSE2. All loads end on or before channel 128.
    unsafe {
        for (t, k) in keys.iter().enumerate() {
            let mut dots = [_mm_setzero_ps(); 8];
            for j in (0..128).step_by(4) {
                let key = four(k.as_ptr().add(j));
                for a in 0..8 {
                    let q = _mm_loadu_ps(query[a].as_ptr().add(j));
                    dots[a] = _mm_add_ps(dots[a], _mm_mul_ps(key, q));
                }
            }
            for (a, dot) in dots.into_iter().enumerate() {
                let p: [f32; 4] = core::mem::transmute(dot);
                scores[a][t] = ((p[0] + p[1]) + (p[2] + p[3])) * SCALE;
            }
        }
        normalize(scores, keys.len());
        dest.fill([0.; 128]);
        for (t, v) in values.iter().enumerate() {
            let p: [__m128; 8] = core::array::from_fn(|a| _mm_set1_ps(scores[a][t]));
            for j in (0..128).step_by(4) {
                let val = four(v.as_ptr().add(j));
                for a in 0..8 {
                    let dst = dest[a].as_mut_ptr().add(j);
                    let sum = _mm_add_ps(_mm_loadu_ps(dst), _mm_mul_ps(p[a], val));
                    _mm_storeu_ps(dst, sum);
                }
            }
        }
    }
}

#[target_feature(enable = "avx512f")]
#[inline(never)]
unsafe fn normalize_wide(scores: &mut Scores, n: usize) {
    for row in scores {
        let scores = &mut row[..n];
        let peak = scores.iter().fold(f32::NEG_INFINITY, |v, &x| v.max(x));
        let (blocks, tail) = scores.as_chunks_mut::<16>();
        for b in blocks {
            // SAFETY: exactly 16 initialized elements per chunk.
            unsafe {
                let y = _mm512_sub_ps(_mm512_loadu_ps(b.as_ptr()), _mm512_set1_ps(peak));
                _mm512_storeu_ps(b.as_mut_ptr(), exp16(y));
            }
        }
        for x in tail {
            *x = exp(*x - peak);
        }
        let sum = scores.iter().fold(0f32, |s, &x| s + x);
        let inv = 1. / sum;
        for x in scores {
            *x *= inv;
        }
    }
}

// Transpose the four time steps within each independent 128-bit sublane.
// Only add the same pairs as the four-way reference dot.
#[target_feature(enable = "avx512f")]
#[inline]
unsafe fn reduce4([a, b, c, d]: [__m512; 4]) -> __m512 {
    let lo = _mm512_unpacklo_ps(a, b);
    let hi = _mm512_unpackhi_ps(a, b);
    let lo2 = _mm512_unpacklo_ps(c, d);
    let hi2 = _mm512_unpackhi_ps(c, d);
    let p0 = _mm512_shuffle_ps::<0x44>(lo, lo2);
    let p1 = _mm512_shuffle_ps::<0xee>(lo, lo2);
    let p2 = _mm512_shuffle_ps::<0x44>(hi, hi2);
    let p3 = _mm512_shuffle_ps::<0xee>(hi, hi2);
    let sum = _mm512_add_ps(_mm512_add_ps(p0, p1), _mm512_add_ps(p2, p3));
    _mm512_mul_ps(sum, _mm512_set1_ps(SCALE))
}

/// SAFETY: caller establishes AVX-512F and the extended register state.
/// Only complete groups of four time steps reach the four-way stores.
#[target_feature(enable = "avx512f")]
#[inline(never)]
pub unsafe fn zmm(
    keys: &[CacheRow],
    values: &[CacheRow],
    query: &[Row],
    dest: &mut [Row],
    scores: &mut Scores,
    wide_exp: bool,
) {
    check(keys, values, query, dest);
    let n = keys.len();
    // Two groups of four queries. Each sublane keeps the original four
    // independent accumulators of ONE head from start to finish.
    let mut packed = [[[0f32; 16]; 2]; 32];
    for (j, row) in packed.iter_mut().enumerate() {
        for a in 0..8 {
            let start = (a % 4) * 4;
            row[a / 4][start..start + 4].copy_from_slice(&query[a][4 * j..4 * j + 4]);
        }
    }
    // SAFETY: keys and queries have 128 channels. Only the scalar tail
    // can see fewer than four consecutive time steps.
    unsafe {
        let end = n / 4 * 4;
        for t in (0..end).step_by(4) {
            let mut dots = [[_mm512_setzero_ps(); 4]; 2];
            for (j, row) in packed.iter().enumerate() {
                let lo = _mm512_loadu_ps(row[0].as_ptr());
                let hi = _mm512_loadu_ps(row[1].as_ptr());
                for k in 0..4 {
                    let key =
                        _mm512_broadcast_f32x4(four(keys.get_unchecked(t + k).as_ptr().add(j * 4)));
                    dots[0][k] = _mm512_add_ps(dots[0][k], _mm512_mul_ps(key, lo));
                    dots[1][k] = _mm512_add_ps(dots[1][k], _mm512_mul_ps(key, hi));
                }
            }
            for (i, part) in dots.into_iter().enumerate() {
                let v = reduce4(part);
                let out = &mut scores[4 * i..4 * i + 4];
                _mm_storeu_ps(out[0].as_mut_ptr().add(t), _mm512_castps512_ps128(v));
                _mm_storeu_ps(out[1].as_mut_ptr().add(t), _mm512_extractf32x4_ps::<1>(v));
                _mm_storeu_ps(out[2].as_mut_ptr().add(t), _mm512_extractf32x4_ps::<2>(v));
                _mm_storeu_ps(out[3].as_mut_ptr().add(t), _mm512_extractf32x4_ps::<3>(v));
            }
        }
        for t in end..n {
            let mut dots = [_mm512_setzero_ps(); 2];
            for (j, row) in packed.iter().enumerate() {
                let key = _mm512_broadcast_f32x4(four(keys[t].as_ptr().add(j * 4)));
                for i in 0..2 {
                    dots[i] = _mm512_add_ps(
                        dots[i],
                        _mm512_mul_ps(key, _mm512_loadu_ps(row[i].as_ptr())),
                    );
                }
            }
            for (i, v) in dots.into_iter().enumerate() {
                let sums: [f32; 16] = core::mem::transmute(v);
                for (a, p) in sums.chunks_exact(4).enumerate() {
                    scores[4 * i + a][t] = ((p[0] + p[1]) + (p[2] + p[3])) * SCALE;
                }
            }
        }
        if wide_exp {
            normalize_wide(scores, n);
        } else {
            normalize(scores, n);
        }
        // Two independent accumulators per query, even and odd channels.
        // No reductions between channels or between time tiles.
        let lo = _mm512_setr_epi32(0, 16, 1, 17, 2, 18, 3, 19, 4, 20, 5, 21, 6, 22, 7, 23);
        let hi = _mm512_setr_epi32(8, 24, 9, 25, 10, 26, 11, 27, 12, 28, 13, 29, 14, 30, 15, 31);
        for j in (0..128).step_by(32) {
            let mut acc = [[_mm512_setzero_ps(); 2]; 8];
            for (t, row) in values.iter().enumerate() {
                let b = _mm512_loadu_si512(row.as_ptr().add(j).cast());
                let even = _mm512_castsi512_ps(_mm512_slli_epi32::<16>(b));
                let odd = _mm512_castsi512_ps(_mm512_and_si512(b, _mm512_set1_epi32(-65536)));
                for a in 0..8 {
                    let prob = _mm512_set1_ps(scores[a][t]);
                    acc[a][0] = _mm512_add_ps(acc[a][0], _mm512_mul_ps(prob, even));
                    acc[a][1] = _mm512_add_ps(acc[a][1], _mm512_mul_ps(prob, odd));
                }
            }
            for (row, [even, odd]) in dest.iter_mut().zip(acc) {
                _mm512_storeu_ps(
                    row.as_mut_ptr().add(j),
                    _mm512_permutex2var_ps(even, lo, odd),
                );
                _mm512_storeu_ps(
                    row.as_mut_ptr().add(j + 16),
                    _mm512_permutex2var_ps(even, hi, odd),
                );
            }
        }
    }
}
