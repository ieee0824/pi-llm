//! Four independent rows from the original GGUF. Only the integer work
//! may be reassociated. The outer batch checks the exact byte extents.
use super::{sum8, unpack, Input, Q4, Q8};
use core::arch::x86_64::*;

// Four lanes for each (row, parity), two rows in each ZMM. Fold the high
// 16 bytes into the low 16 bytes of each block before conversion to FP32.
#[target_feature(enable = "avx512f")]
#[inline]
fn fold(a: __m512i, b: __m512i) -> __m512 {
    let lo = _mm512_shuffle_i32x4::<0x88>(a, b);
    let hi = _mm512_shuffle_i32x4::<0xdd>(a, b);
    _mm512_cvtepi32_ps(_mm512_add_epi32(lo, hi))
}

/// Four Q8_0 rows, each with x.n/64 pairs of blocks. The caller guarantees
/// the guarded CPU features, the complete tile and four writable outputs.
#[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
#[inline]
pub(super) unsafe fn q8(x: &Input, b: &[u8], stride: usize, dst: &mut [f32]) {
    let mut a = _mm512_setzero_ps();
    let mut c = _mm512_setzero_ps();
    let sign = _mm512_set1_epi32(i32::from_ne_bytes([128; 4]));
    let r01 = _mm512_setr_epi32(0, 0, 0, 0, 1, 1, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3);
    let r23 = _mm512_setr_epi32(4, 4, 4, 4, 5, 5, 5, 5, 6, 6, 6, 6, 7, 7, 7, 7);
    for i in 0..x.n / 64 {
        // SAFETY: the two 32-byte activations and their two FP32 scales
        // are consecutive. Both arrays were initialized by prepare().
        let (q, dx) = unsafe {
            let q = _mm512_loadu_si512(x.q.as_ptr().add(i * 64).cast());
            let d = _mm_loadu_si64(x.d.as_ptr().add(i * 2).cast());
            (q, _mm256_castsi256_ps(_mm256_broadcastq_epi64(d)))
        };
        // XORing the weight sign bit gives u8(w + 128). Subtract the
        // corresponding 128*sum(q) once per four-byte group for all rows.
        let zero = _mm512_setzero_si512();
        let base = _mm512_sub_epi32(zero, _mm512_dpbusd_epi32(zero, sign, q));
        let mut dots = [zero; 4];
        let mut scales = [0_i32; 4];
        for r in 0..4 {
            // SAFETY: the 68-byte pair is [f16,32 bytes,f16,32 bytes].
            // The two loads skip the intervening header, including on
            // the last pair of the last row.
            let (w, h) = unsafe {
                let ptr = b.as_ptr().add(r * stride + i * 2 * Q8);
                let lo = _mm256_loadu_si256(ptr.add(2).cast());
                let hi = _mm256_loadu_si256(ptr.add(Q8 + 2).cast());
                let w = _mm512_inserti64x4::<1>(_mm512_castsi256_si512(lo), hi);
                let d0 = ptr.cast::<u16>().read_unaligned();
                let d1 = ptr.add(Q8).cast::<u16>().read_unaligned();
                (w, i32::from(d0) | (i32::from(d1) << 16))
            };
            dots[r] = _mm512_dpbusd_epi32(base, _mm512_xor_si512(w, sign), q);
            scales[r] = h;
        }
        let fp16 = _mm_setr_epi32(scales[0], scales[1], scales[2], scales[3]);
        let d = _mm512_castps256_ps512(_mm256_mul_ps(_mm256_cvtph_ps(fp16), dx));
        // Both index vectors address only the initialized low eight lanes.
        a = _mm512_fmadd_ps(_mm512_permutexvar_ps(r01, d), fold(dots[0], dots[1]), a);
        c = _mm512_fmadd_ps(_mm512_permutexvar_ps(r23, d), fold(dots[2], dots[3]), c);
    }
    for (acc, out) in [a, c].into_iter().zip(dst.chunks_exact_mut(2)) {
        let mut rows = [[0.0; 8]; 2];
        // SAFETY: the two adjacent arrays hold all 16 FP32 lanes.
        unsafe { _mm512_storeu_ps(rows.as_mut_ptr().cast(), acc) };
        out[0] = sum8(rows[0]);
        out[1] = sum8(rows[1]);
    }
}

// Sum each row's four independent i32 lanes. One conversion per full
// superblock matters: Q4's main term can be larger than 2^24.
#[target_feature(enable = "avx2")]
#[inline]
pub(super) fn horizontal(v: [__m128i; 4]) -> __m128 {
    let a = _mm_hadd_epi32(v[0], v[1]);
    let b = _mm_hadd_epi32(v[2], v[3]);
    _mm_cvtepi32_ps(_mm_hadd_epi32(a, b))
}

/// Four Q4_K rows, each with x.n/256 superblocks. The caller guarantees
/// the guarded CPU features, the complete tile and four writable outputs.
#[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
#[inline]
pub(super) unsafe fn q4(x: &Input, b: &[u8], stride: usize, dst: &mut [f32]) {
    let mut acc = _mm_setzero_ps();
    let mask = _mm256_set1_epi8(15);
    for i in 0..x.n / 256 {
        // SAFETY: eight sums for this complete 256-value activation block.
        let sums = unsafe { _mm_loadu_si128(x.sums.as_ptr().add(i * 8).cast()) };
        let mut bias = [_mm_setzero_si128(); 4];
        let mut scales = [[0u8; 8]; 4];
        let mut header = [0_i32; 4];
        for r in 0..4 {
            let block = &b[r * stride + i * Q4..][..Q4];
            let (sc, m) = unpack(block);
            scales[r] = sc;
            header[r] = i32::from_le_bytes(block[..4].try_into().unwrap());
            let mins = _mm_cvtepu8_epi16(_mm_cvtsi64_si128(i64::from_le_bytes(m)));
            bias[r] = _mm_madd_epi16(mins, sums);
        }
        let fp16 = _mm_setr_epi32(header[0], header[1], header[2], header[3]);
        let d = _mm256_cvtph_ps(fp16);
        let (l, h) = (_mm256_castps256_ps128(d), _mm256_extractf128_ps::<1>(d));
        let dm = _mm_mul_ps(_mm_set1_ps(-x.d[i]), _mm_shuffle_ps::<0xdd>(l, h));
        let dw = _mm_mul_ps(_mm_set1_ps(x.d[i]), _mm_shuffle_ps::<0x88>(l, h));
        acc = _mm_fmadd_ps(dm, horizontal(bias), acc);

        let mut lo = [_mm256_setzero_si256(); 4];
        let mut hi = [_mm256_setzero_si256(); 4];
        for j in 0..4 {
            // SAFETY: each of four packed 32-byte groups consumes 64
            // consecutive activations from the current 256-value block.
            let (xl, xh) = unsafe {
                let p = x.q.as_ptr().add(i * 256 + j * 64);
                (
                    _mm256_loadu_si256(p.cast()),
                    _mm256_loadu_si256(p.add(32).cast()),
                )
            };
            for r in 0..4 {
                // SAFETY: 16 header bytes plus four groups fit the block.
                let w = unsafe {
                    _mm256_loadu_si256(b.as_ptr().add(r * stride + i * Q4 + 16 + 32 * j).cast())
                };
                let wl = _mm256_and_si256(w, mask);
                let wh = _mm256_and_si256(_mm256_srli_epi16::<4>(w), mask);
                // The maximum absolute pair sum 2*15*127 fits i16.
                let pl = _mm256_maddubs_epi16(wl, xl);
                let ph = _mm256_maddubs_epi16(wh, xh);
                lo[r] = _mm256_dpwssd_epi32(lo[r], pl, _mm256_set1_epi16(scales[r][2 * j] as i16));
                hi[r] =
                    _mm256_dpwssd_epi32(hi[r], ph, _mm256_set1_epi16(scales[r][2 * j + 1] as i16));
            }
        }
        let mut dots = [_mm_setzero_si128(); 4];
        for r in 0..4 {
            let v = _mm256_add_epi32(lo[r], hi[r]);
            dots[r] = _mm_add_epi32(_mm256_castsi256_si128(v), _mm256_extracti128_si256::<1>(v));
        }
        acc = _mm_fmadd_ps(dw, horizontal(dots), acc);
    }
    // SAFETY: the destination contains exactly four complete rows.
    unsafe { _mm_storeu_ps(dst.as_mut_ptr(), acc) };
}
