//! Prepare four Q8_0 activation groups together. This is independent of
//! the Q4_K path, which needs the sign and index of its first extremum.
use super::{Input, Result, MAX};
use core::arch::x86_64::*;

impl Input {
    /// # Safety
    /// Call only in a wide-state guard with AVX-512F, AVX2 and F16C.
    /// As in the scalar path, MXCSR is round-to-nearest, gradual underflow.
    #[target_feature(enable = "avx2,avx512f,f16c")]
    #[inline(never)]
    pub(in super::super) unsafe fn prepare_q8_vector(&mut self, x: &[f32]) -> Result<()> {
        self.n = 0;
        if x.is_empty()
            || x.len() > MAX
            || x.len() % 128 != 0
            || self.q.len() < x.len()
            || self.d.len() < x.len() / 32
        {
            return Err("bad quantized input length");
        }
        for (i, src) in x.chunks_exact(128).enumerate() {
            // SAFETY: a full group holds eight complete 16-float vectors.
            let v: [__m512; 8] =
                core::array::from_fn(|k| unsafe { _mm512_loadu_ps(src.as_ptr().add(16 * k)) });
            let peaks = maxima(v);
            if _mm_movemask_ps(_mm_cmpge_ps(peaks, _mm_set1_ps(f32::INFINITY))) != 0
                || _mm_movemask_ps(_mm_cmpunord_ps(peaks, peaks)) != 0
            {
                return Err("nonfinite quantized input");
            }
            // Round both divisions separately, just like the ARM reference.
            // A nonzero peak with an underflowed scale still has to fail.
            let unit = _mm_set1_ps(1.);
            let zero = _mm_cmpeq_ps(peaks, _mm_setzero_ps());
            let d = _mm_div_ps(peaks, _mm_set1_ps(127.));
            let inv = _mm_andnot_ps(zero, _mm_div_ps(unit, _mm_blendv_ps(d, unit, zero)));
            let rounded = _mm_cvtph_ps(_mm_cvtps_ph::<0>(d));
            let bound = _mm_max_ps(inv, rounded);
            if _mm_movemask_ps(_mm_cmpge_ps(bound, _mm_set1_ps(f32::INFINITY))) != 0 {
                return Err("quantized input scale out of range");
            }
            // SAFETY: four scales and 128 contiguous bytes per group, with
            // both destination extents checked before entering this loop.
            unsafe {
                _mm_storeu_ps(self.d.as_mut_ptr().add(4 * i), rounded);
                let dst = self.q.as_mut_ptr().add(128 * i);
                pack(dst, v[0], v[1], _mm_shuffle_ps::<0>(inv, inv));
                pack(dst.add(32), v[2], v[3], _mm_shuffle_ps::<0x55>(inv, inv));
                pack(dst.add(64), v[4], v[5], _mm_shuffle_ps::<0xaa>(inv, inv));
                pack(dst.add(96), v[6], v[7], _mm_shuffle_ps::<0xff>(inv, inv));
            }
        }
        self.k = false;
        self.n = x.len();
        Ok(())
    }
}

#[target_feature(enable = "avx512f")]
#[inline]
fn maxima(v: [__m512; 8]) -> __m128 {
    // The unsigned magnitude bits of every NaN and infinity sort above
    // every finite magnitude. MAXPS would instead hide some NaNs.
    let abs = |x| _mm512_and_si512(_mm512_castps_si512(x), _mm512_set1_epi32(i32::MAX));
    let m: [__m512i; 4] =
        core::array::from_fn(|i| _mm512_max_epi32(abs(v[2 * i]), abs(v[2 * i + 1])));
    let fold = |a, b| {
        _mm512_max_epi32(
            _mm512_shuffle_i32x4::<0x88>(a, b),
            _mm512_shuffle_i32x4::<0xdd>(a, b),
        )
    };
    // One 128-bit quarter per group now holds four partial maxima.
    let q = fold(fold(m[0], m[1]), fold(m[2], m[3]));
    let a = _mm512_max_epi32(q, _mm512_shuffle_epi32::<0xb1>(q));
    let b = _mm512_max_epi32(a, _mm512_shuffle_epi32::<0x4e>(a));
    let idx = _mm512_setr_epi32(0, 4, 8, 12, 0, 4, 8, 12, 0, 4, 8, 12, 0, 4, 8, 12);
    _mm_castsi128_ps(_mm512_castsi512_si128(_mm512_permutexvar_epi32(idx, b)))
}

/// # Safety
/// The destination must have at least 32 writable bytes.
#[target_feature(enable = "avx512f")]
#[inline]
unsafe fn pack(dst: *mut i8, x: __m512, y: __m512, inv: __m128) {
    let [a, b] = convert32(x, y, inv);
    // SAFETY: two disjoint halves of the checked 32-byte destination.
    unsafe {
        _mm_storeu_si128(dst.cast(), a);
        _mm_storeu_si128(dst.add(16).cast(), b);
    }
}

#[target_feature(enable = "avx512f")]
#[inline]
pub(super) fn convert32(x: __m512, y: __m512, inv: __m128) -> [__m128i; 2] {
    let scale = _mm512_broadcast_f32x4(inv);
    let convert = |v| {
        let q = _mm512_cvt_roundps_epi32::<8>(_mm512_mul_ps(v, scale));
        let q = _mm512_max_epi32(q, _mm512_set1_epi32(-127));
        // VPMOVSDB saturates at +127 (and -128, already excluded).
        _mm512_cvtsepi32_epi8(q)
    };
    [convert(x), convert(y)]
}
