//! Q4_K × Q8_K directly from the GGUF. Keep the signed correction and
//! main term as integers until the same two FMAs as the scalar evaluator.
//! Each 512-bit load holds **two** packed pairs of 32-column groups.
use super::{Input, Q4};
use core::arch::x86_64::*;

#[inline]
#[target_feature(enable = "avx512f")]
fn halves(a: __m512i, b: __m512i) -> __m512i {
    _mm512_add_epi32(
        _mm512_shuffle_i32x4::<0x88>(a, b),
        _mm512_shuffle_i32x4::<0xdd>(a, b),
    )
}

// Four 128-bit quarters of four signed integers. Reduce *within* each
// quarter, then pick one sum per row and round exactly once.
#[inline]
#[target_feature(enable = "avx512f")]
fn sums(v: __m512i) -> __m128 {
    let a = _mm512_add_epi32(v, _mm512_shuffle_epi32::<0xb1>(v));
    let b = _mm512_add_epi32(a, _mm512_shuffle_epi32::<0x4e>(a));
    _mm_cvtepi32_ps(_mm512_castsi512_si128(_mm512_maskz_compress_epi32(
        0x1111, b,
    )))
}

// The original header of each row is [d|dmin, low-scale, low-min, tail].
// Return [row0 scales..row3 scales] and [row0 minima..row3 minima], each
// zero-extended from six bits. No access to the next superblock is needed.
#[inline]
#[target_feature(enable = "avx512f,avx512bw")]
fn unpack(h: __m512i) -> [__m512i; 2] {
    let base = _mm512_shuffle_epi32::<0xa5>(h);
    let tail = _mm512_shuffle_epi32::<0xff>(h);
    let nibble = _mm512_mask_srli_epi32::<4>(tail, 0x8888, tail);
    let high = _mm512_or_si512(
        _mm512_and_si512(nibble, _mm512_set1_epi8(15)),
        _mm512_and_si512(_mm512_srli_epi32::<2>(base), _mm512_set1_epi8(48)),
    );
    let bytes = _mm512_mask_blend_epi32(0xaaaa, _mm512_and_si512(base, _mm512_set1_epi8(63)), high);
    let deinterleave = _mm512_permutexvar_epi64(_mm512_setr_epi64(0, 2, 4, 6, 1, 3, 5, 7), bytes);
    [
        _mm512_cvtepu8_epi16(_mm512_castsi512_si256(deinterleave)),
        _mm512_cvtepu8_epi16(_mm512_extracti64x4_epi64::<1>(deinterleave)),
    ]
}

// Each output word selects a 6-bit multiplier for its original group.
// The first 16 select r/g, the second 16 select r/(g+2).
#[inline]
#[target_feature(enable = "avx512f,avx512bw")]
fn coeff(scale: __m512i, r: usize, g: usize) -> __m512i {
    let i = (8 * r + g) as i16;
    let ids = _mm512_mask_blend_epi16(0xffff_0000, _mm512_set1_epi16(i), _mm512_set1_epi16(i + 2));
    _mm512_permutexvar_epi16(ids, scale)
}

impl Input {
    /// # Safety
    /// Requires an active local guard and AVX-512BW in addition to all
    /// existing single-input kernel features.
    #[inline(never)]
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512bw,avx512vnni")]
    pub(in crate::qwen4) unsafe fn q4_direct(&self, data: &[u8], stride: usize, dst: &mut [f32]) {
        assert!(self.k && matches!(self.n, 512 | 2048));
        assert!(stride == self.n / 256 * Q4 && dst.len().checked_mul(stride) == Some(data.len()));
        let n = dst.len() / 4 * 4;
        let (body, tail) = dst.split_at_mut(n);
        let mask = _mm512_set1_epi8(15);
        for (tile, out) in data[..n * stride]
            .chunks_exact(4 * stride)
            .zip(body.chunks_exact_mut(4))
        {
            let mut acc = _mm_setzero_ps();
            for i in 0..self.n / 256 {
                // SAFETY: four full 144-byte blocks, one from each row,
                // 8 adjacent sums and exactly 256 initialized inputs.
                let (h, sx) = unsafe {
                    let p = tile.as_ptr().add(i * Q4);
                    let h = _mm512_castsi128_si512(_mm_loadu_si128(p.cast()));
                    let h = _mm512_inserti32x4::<1>(h, _mm_loadu_si128(p.add(stride).cast()));
                    let h = _mm512_inserti32x4::<2>(h, _mm_loadu_si128(p.add(2 * stride).cast()));
                    let h = _mm512_inserti32x4::<3>(h, _mm_loadu_si128(p.add(3 * stride).cast()));
                    (
                        h,
                        _mm512_broadcast_i32x4(_mm_loadu_si128(
                            self.sums.as_ptr().add(i * 8).cast(),
                        )),
                    )
                };
                let [scale, mins] = unpack(h);
                let bias = sums(_mm512_madd_epi16(mins, sx));
                let d = _mm256_cvtph_ps(_mm512_castsi512_si128(_mm512_maskz_compress_epi32(
                    0x1111, h,
                )));
                let (a, b) = (_mm256_castps256_ps128(d), _mm256_extractf128_ps::<1>(d));
                let dm = _mm_mul_ps(_mm_set1_ps(-self.d[i]), _mm_shuffle_ps::<0xdd>(a, b));
                let dw = _mm_mul_ps(_mm_set1_ps(self.d[i]), _mm_shuffle_ps::<0x88>(a, b));
                acc = _mm_fmadd_ps(dm, bias, acc);
                let mut lo = [_mm512_setzero_si512(); 4];
                let mut hi = lo;
                for j in 0..2 {
                    // SAFETY: the two 64-byte loads cover half a superblock.
                    let (xl, xh) = unsafe {
                        let p = self.q.as_ptr().add(256 * i + 128 * j);
                        let a = _mm512_loadu_si512(p.cast());
                        let b = _mm512_loadu_si512(p.add(64).cast());
                        (
                            _mm512_shuffle_i64x2::<0x44>(a, b),
                            _mm512_shuffle_i64x2::<0xee>(a, b),
                        )
                    };
                    for r in 0..4 {
                        // SAFETY: offsets 16..80 and 80..144 in row r's block.
                        let w = unsafe {
                            _mm512_loadu_si512(
                                tile.as_ptr().add(r * stride + i * Q4 + 16 + 64 * j).cast(),
                            )
                        };
                        let l = _mm512_and_si512(w, mask);
                        let u = _mm512_and_si512(_mm512_srli_epi16::<4>(w), mask);
                        // Each pair fits signed i16 (2*15*128). Even the
                        // full 256*15*128*63 sum fits signed i32.
                        lo[r] = _mm512_dpwssd_epi32(
                            lo[r],
                            _mm512_maddubs_epi16(l, xl),
                            coeff(scale, r, 4 * j),
                        );
                        hi[r] = _mm512_dpwssd_epi32(
                            hi[r],
                            _mm512_maddubs_epi16(u, xh),
                            coeff(scale, r, 4 * j + 1),
                        );
                    }
                }
                let [a, b, c, d] = core::array::from_fn(|r| _mm512_add_epi32(lo[r], hi[r]));
                acc = _mm_fmadd_ps(dw, sums(halves(halves(a, b), halves(c, d))), acc);
            }
            // SAFETY: exactly four consecutive outputs.
            unsafe { _mm_storeu_ps(out.as_mut_ptr(), acc) };
        }
        // A split GGUF page can leave a partial tile.
        if !tail.is_empty() {
            // SAFETY: the remaining rows use a subset of these features.
            unsafe { self.batch(&data[n * stride..], stride, tail) };
        }
    }
}
