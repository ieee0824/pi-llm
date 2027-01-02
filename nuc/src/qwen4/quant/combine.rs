//! Decode-only experiments on 2048 columns. The weights and the FP32
//! reduction tree are shared with the original 8-row panel kernels.
use super::super::dot::{Masks, Words};
use super::{
    finish, Activation, Block, Input, QKV_BLOCKS, QKV_COLS, QKV_TILE, ROWS, SCALES, WEIGHTS,
};
use core::arch::x86_64::*;

const SCALE_BYTES: usize = QKV_BLOCKS * SCALES;

#[inline]
#[target_feature(enable = "avx512f")]
fn broadcast(v: &[i32; 4]) -> __m512i {
    // SAFETY: v contains a full 128-bit quarter.
    _mm512_broadcast_i32x4(unsafe { _mm_loadu_si128(v.as_ptr().cast()) })
}

// Each u32 of a/b holds four biased bytes. Extract one pair of rows
// into signed words (l+128, 256*h). Only the upper byte needs unbiasing.
#[inline]
#[target_feature(enable = "avx512f")]
fn digits<const R: u32, const L: u32>(a: __m512i, b: __m512i) -> __m512i {
    let lo = _mm512_and_si512(_mm512_srli_epi32::<R>(a), _mm512_set1_epi32(255));
    let hi = _mm512_and_si512(_mm512_slli_epi32::<L>(b), _mm512_set1_epi32(-1 << 24));
    _mm512_xor_si512(_mm512_or_si512(lo, hi), _mm512_set1_epi32(i32::MIN))
}

#[inline]
#[target_feature(enable = "avx512f,avx512vnni")]
fn four(p: __m512i, a: __m512i, b: __m512i, x: &[[i32; 4]]) -> __m512i {
    let p = _mm512_dpwssd_epi32(p, digits::<0, 24>(a, b), broadcast(&x[0]));
    let p = _mm512_dpwssd_epi32(p, digits::<8, 16>(a, b), broadcast(&x[1]));
    let p = _mm512_dpwssd_epi32(p, digits::<16, 8>(a, b), broadcast(&x[2]));
    _mm512_dpwssd_epi32(p, digits::<24, 0>(a, b), broadcast(&x[3]))
}

#[inline]
#[target_feature(enable = "avx512f")]
fn unpack(p: __m512i) -> [__m512i; 2] {
    // p = low + high*65536 (mod 2^32). Center the low digit to undo
    // the borrow when it is negative. Both digits fit by construction.
    let a = _mm512_srai_epi32::<16>(_mm512_slli_epi32::<16>(p));
    let b = _mm512_srai_epi32::<16>(_mm512_add_epi32(p, _mm512_set1_epi32(32768)));
    [a, b]
}

impl Input {
    /// # Safety
    /// Same checked features, guard and complete tiles as panels_q8_twin.
    /// All three tables must have been prepared from this exact input.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    pub(in crate::qwen4) unsafe fn panels_q8_digits(
        &self,
        data: &[u8],
        out: &mut [f32],
        seeds: &[[i32; 4]],
        words: &[Words],
        masks: Masks,
    ) {
        assert!(
            !self.k && self.n == QKV_COLS && self.q.len() >= QKV_COLS && self.d.len() >= QKV_BLOCKS
        );
        assert!(seeds.len() == QKV_BLOCKS && words.len() == QKV_BLOCKS);
        assert_eq!(out.len() % ROWS, 0);
        assert_eq!((out.len() / ROWS).checked_mul(QKV_TILE), Some(data.len()));
        let first = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
        let last = _mm512_setr_epi32(4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7);
        for (tile, dst) in data.chunks_exact(QKV_TILE).zip(out.chunks_exact_mut(ROWS)) {
            let (s, w) = tile.split_at(SCALE_BYTES);
            let mut acc = [[_mm512_setzero_ps(); 2]; 2];
            for i in 0..QKV_BLOCKS {
                // SAFETY: one complete activation and matrix block at i.
                let block = unsafe { Block::load(s, w, i) };
                let y = &mut acc[i & 1];
                if (masks.full | masks.halves) >> i & 1 == 0 {
                    // SAFETY: use the seeded byte path if either digit could overflow.
                    unsafe { block.apply::<true>(self, i, first, last, y, seeds) };
                    continue;
                }
                let x = &words[i];
                let seed = broadcast(&seeds[i]);
                let sums = if masks.full >> i & 1 != 0 {
                    let p = four(seed, block.w0, block.w1, &x[1..5]);
                    unpack(four(p, block.w2, block.w3, &x[5..]))
                } else {
                    let a = broadcast(&x[0]);
                    let b = _mm512_sub_epi32(seed, a);
                    let u = unpack(four(a, block.w0, block.w1, &x[1..5]));
                    let v = unpack(four(b, block.w2, block.w3, &x[5..]));
                    [_mm512_add_epi32(u[0], v[0]), _mm512_add_epi32(u[1], v[1])]
                };
                block.scale(sums, _mm256_set1_ps(self.d[i]), first, last, y);
            }
            // SAFETY: the destination is exactly eight rows.
            unsafe { _mm256_storeu_ps(dst.as_mut_ptr(), finish(acc[0], acc[1])) };
        }
    }

    /// Apply the correction and all sixteen scales together. Four
    /// independent row groups share the same activation and bias.
    ///
    /// # Safety
    /// Same features, guard and extents as panels_q8_twin. For SEEDED,
    /// supply the negative bias table for this input.
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    pub(in crate::qwen4) unsafe fn panels_q8_sixteen<const SEEDED: bool>(
        &self,
        data: &[u8],
        out: &mut [f32],
        seeds: &[[i32; 4]],
    ) {
        assert!(
            !self.k && self.n == QKV_COLS && self.q.len() >= QKV_COLS && self.d.len() >= QKV_BLOCKS
        );
        assert!(!SEEDED || seeds.len() == QKV_BLOCKS);
        assert_eq!(out.len() % ROWS, 0);
        assert_eq!((out.len() / ROWS).checked_mul(QKV_TILE), Some(data.len()));
        let (pairs, tail) = data.as_chunks::<{ 2 * QKV_TILE }>();
        let (rows, rest) = out.as_chunks_mut::<{ 2 * ROWS }>();
        for (pair, dst) in pairs.iter().zip(rows) {
            let mut even = [_mm512_setzero_ps(); 4];
            let mut odd = even;
            for i in (0..QKV_BLOCKS).step_by(2) {
                // SAFETY: i and i+1 are contained in both complete tiles.
                unsafe {
                    self.sixteen_step::<SEEDED>(pair, i, seeds, &mut even);
                    self.sixteen_step::<SEEDED>(pair, i + 1, seeds, &mut odd);
                }
            }
            for j in [0, 2] {
                let v = finish([even[j], even[j + 1]], [odd[j], odd[j + 1]]);
                // SAFETY: two disjoint eight-row results.
                unsafe { _mm256_storeu_ps(dst.as_mut_ptr().add(4 * j), v) };
            }
        }
        if !tail.is_empty() {
            // SAFETY: one complete eight-row tile, no overread.
            unsafe { self.panels_q8(tail, rest) };
        }
    }

    #[inline]
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    unsafe fn sixteen_step<const SEEDED: bool>(
        &self,
        pair: &[u8; 2 * QKV_TILE],
        i: usize,
        seeds: &[[i32; 4]],
        acc: &mut [__m512; 4],
    ) {
        // SAFETY: the enclosing loop guarantees i < 64, 16 scale bytes
        // apiece, and a full 256 weight bytes in both tiles.
        let (a, b, x) = unsafe {
            let p = pair.as_ptr().add(i * SCALES);
            (
                _mm_loadu_si128(p.cast()),
                _mm_loadu_si128(p.add(QKV_TILE).cast()),
                Activation::load::<SEEDED>(self, i, seeds),
            )
        };
        let seed = if SEEDED {
            x.offset
        } else {
            _mm512_sub_epi32(_mm512_setzero_si512(), x.offset)
        };
        let halves = _mm256_inserti128_si256::<1>(_mm256_castsi128_si256(a), b);
        let d = _mm512_mul_ps(_mm512_cvtph_ps(halves), _mm512_set1_ps(self.d[i]));
        let first = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
        for j in 0..4 {
            let start = (j / 2) * QKV_TILE + SCALE_BYTES + i * WEIGHTS + (j % 2) * 64;
            // SAFETY: within each tile, first and second 16-byte quarters
            // of the same four rows are 128 bytes apart.
            let (lo, hi) = unsafe {
                let p = pair.as_ptr().add(start);
                (
                    _mm512_loadu_si512(p.cast()),
                    _mm512_loadu_si512(p.add(128).cast()),
                )
            };
            let sum = _mm512_dpbusd_epi32(_mm512_dpbusd_epi32(seed, lo, x.lo), hi, x.hi);
            let indices = _mm512_add_epi32(first, _mm512_set1_epi32(4 * j as i32));
            acc[j] = _mm512_fmadd_ps(
                _mm512_permutexvar_ps(indices, d),
                _mm512_cvtepi32_ps(sum),
                acc[j],
            );
        }
    }
}
