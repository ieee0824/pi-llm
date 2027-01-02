//! Q8_0 × Q8_0 and Q4_K × Q8_K. Both paths follow the reduction order
//! measured in single-position GGML on the arm64 reference host.
//! The input scratch is reused by every row. Neither dot path allocates.
use super::Result;
use alloc::{boxed::Box, vec};

#[cfg(target_arch = "x86_64")]
#[path = "quant/batch.rs"]
mod batch;

#[cfg(target_arch = "x86_64")]
#[path = "quant/panel.rs"]
mod panel;
#[cfg(target_arch = "x86_64")]
pub(in crate::qwen4) use panel::MixPartial;

#[cfg(target_arch = "x86_64")]
#[path = "quant/prepare.rs"]
mod prepare;

#[cfg(target_arch = "x86_64")]
mod expert;

#[cfg(target_arch = "x86_64")]
mod direct;

#[cfg(any(target_arch = "x86_64", test))]
pub(super) mod dot;

#[path = "quant/stream.rs"]
pub(super) mod stream;

const MAX: usize = 8192;
const Q8: usize = 34; // 32 values
const Q4: usize = 144; // 256 values
const IQ4: usize = 18; // 32 values
const IQ4_VALUES: [i8; 16] = [
    -127, -104, -83, -65, -49, -35, -22, -10, 1, 13, 25, 38, 53, 69, 89, 113,
];

#[inline]
fn half(h: u16) -> f32 {
    let sign = (h as u32 & 0x8000) << 16;
    let mag = h as u32 & 0x7fff;
    let bits = match mag {
        0..=0x3ff => (mag as f32 * (1.0 / 16777216.0)).to_bits(),
        0x7c00.. => 0x7f80_0000 | ((mag & 1023) << 13),
        _ => (mag << 13) + (112 << 23),
    };
    f32::from_bits(bits | sign)
}

#[inline]
fn scale(b: &[u8]) -> f32 {
    half(u16::from_le_bytes([b[0], b[1]]))
}

// Positive finite Q8_0 scale. Round from binary32 directly to binary16,
// including the hidden bit for half subnormals and ties at binade edges.
fn pack_scale(x: f32) -> u16 {
    let u = x.to_bits();
    let e = u >> 23;
    let (mantissa, shift) = match e {
        0..=101 => return 0,
        102..=112 => ((u & 0x7f_ffff) | 0x80_0000, 126 - e),
        113..=142 => (u - (112 << 23), 13),
        _ => return 0x7c00,
    };
    let top = mantissa >> shift;
    let rest = mantissa & ((1 << shift) - 1);
    let mid = 1 << (shift - 1);
    (top + u32::from(rest > mid || (rest == mid && top & 1 != 0))) as u16
}

pub(super) fn decode_q8(row: &[u8], dst: &mut [f32]) {
    assert!(dst.len() % 32 == 0 && row.len() == dst.len() / 32 * Q8);
    for (b, out) in row.chunks_exact(Q8).zip(dst.chunks_exact_mut(32)) {
        let d = scale(b);
        for (y, &q) in out.iter_mut().zip(&b[2..]) {
            *y = d * (q as i8) as f32;
        }
    }
}

pub(super) fn decode_iq4(row: &[u8], dst: &mut [f32]) {
    assert!(dst.len() % 32 == 0 && row.len() == dst.len() / 32 * IQ4);
    for (b, out) in row.chunks_exact(IQ4).zip(dst.chunks_exact_mut(32)) {
        let d = scale(b);
        for (i, &v) in b[2..].iter().enumerate() {
            out[i] = d * IQ4_VALUES[(v & 15) as usize] as f32;
            out[i + 16] = d * IQ4_VALUES[(v >> 4) as usize] as f32;
        }
    }
}

// The 12 bytes after d and dmin encode eight unsigned six-bit scales
// and eight unsigned six-bit minima. Unpack four groups in parallel.
#[inline]
fn unpack(b: &[u8]) -> ([u8; 8], [u8; 8]) {
    let a = u32::from_le_bytes(b[4..8].try_into().unwrap());
    let m = u32::from_le_bytes(b[8..12].try_into().unwrap());
    let t = u32::from_le_bytes(b[12..16].try_into().unwrap());
    let expand = |lo: u32, tail: u32| {
        let hi = (tail & 0x0f0f_0f0f) | ((lo >> 2) & 0x3030_3030);
        ((lo & 0x3f3f_3f3f) as u64 | ((hi as u64) << 32)).to_le_bytes()
    };
    (expand(a, t), expand(m, t >> 4))
}

// Reproduce an x86 FP32 FMA in the no_std scalar oracle. The product is
// exact in f64. If the sum could land on a binary32 midpoint, recover the
// direction of the lost tail with FastTwoSum, then round to odd in f64.
// This also handles binary32 subnormal midpoints. Requires round-to-nearest.
#[inline]
fn accumulate(d: f32, q: i32, acc: f32) -> f32 {
    // The full Q4 superblock integer may exceed 2^24.
    fma(d, q as f32, acc)
}

#[inline]
pub(super) fn fma(d: f32, x: f32, acc: f32) -> f32 {
    let p = d as f64 * x as f64;
    let c = acc as f64;
    let s = p + c;
    let bits = s.to_bits();
    if bits & ((1 << 28) - 1) == 0 && s.is_finite() {
        let err = if p.abs() >= c.abs() {
            (p - s) + c
        } else {
            (c - s) + p
        };
        if err != 0.0 {
            let up = err.is_sign_negative() == s.is_sign_negative();
            return f64::from_bits(if up { bits + 1 } else { bits - 1 }) as f32;
        }
    }
    s as f32
}

#[inline]
fn sum4(x: [f32; 4]) -> f32 {
    (x[0] + x[1]) + (x[2] + x[3])
}

#[inline]
fn sum8(x: [f32; 8]) -> f32 {
    sum4([x[0], x[1], x[2], x[3]]) + sum4([x[4], x[5], x[6], x[7]])
}

pub(super) struct Input {
    q: Box<[i8]>,
    d: Box<[f32]>,
    // Each pair of adjacent Q8_K bsums is only ever used as a sum.
    sums: Box<[i16]>,
    n: usize,
    k: bool,
}

impl Input {
    pub(super) fn new() -> Self {
        Self {
            q: vec![0; MAX].into_boxed_slice(),
            d: vec![0.0; MAX / 32].into_boxed_slice(),
            sums: vec![0; MAX / 32].into_boxed_slice(),
            n: 0,
            k: false,
        }
    }

    pub(super) fn prepare(&mut self, x: &[f32], k: bool) -> Result<()> {
        self.n = 0;
        let width = if k { 256 } else { 32 };
        if x.is_empty() || x.len() > MAX || x.len() % width != 0 {
            return Err("bad quantized input length");
        }
        for (i, src) in x.chunks_exact(width).enumerate() {
            // Q8_K keeps the sign of the first maximum, even on a tie.
            let mut peak = 0.0f32;
            for &v in src {
                if !v.is_finite() {
                    return Err("nonfinite quantized input");
                }
                if v.abs() > peak.abs() {
                    peak = v;
                }
            }
            let (inv, d) = if peak == 0.0 {
                (0.0, 0.0)
            } else if k {
                let inv = -127.0 / peak;
                (inv, 1.0 / inv)
            } else {
                // Keep the two rounding steps in the reference CPU quantizer.
                let d = peak.abs() / 127.0;
                (1.0 / d, half(pack_scale(d)))
            };
            if !inv.is_finite() || !d.is_finite() {
                return Err("quantized input scale out of range");
            }
            self.d[i] = d;
            let qs = &mut self.q[i * width..][..width];
            for (q, &v) in qs.iter_mut().zip(src) {
                // All scaled inputs lie near [-127,127]. Adding 1.5*2^23
                // rounds ties to even in the default IEEE rounding mode.
                let bits = (v * inv + 12582912.0).to_bits();
                *q = (bits as i32 - 0x4b40_0000).clamp(-127, 127) as i8;
            }
            if k {
                for (g, xs) in qs.chunks_exact(32).enumerate() {
                    self.sums[8 * i + g] = xs.iter().map(|&q| q as i16).sum();
                }
            }
        }
        self.n = x.len();
        self.k = k;
        Ok(())
    }

    pub(super) fn same_k(&self, other: &Self) -> bool {
        let n = self.n;
        n == other.n
            && (n == 0
                || (self.k
                    && other.k
                    && self.q[..n] == other.q[..n]
                    && self.sums[..n / 32] == other.sums[..n / 32]
                    && self.d[..n / 256]
                        .iter()
                        .zip(&other.d)
                        .all(|(x, y)| x.to_bits() == y.to_bits())))
    }

    #[inline]
    pub(super) fn same_activation(&self, other: &Self) -> bool {
        self.n == other.n
            && (self.n == 0
                || (!self.k
                    && !other.k
                    && self.q[..self.n] == other.q[..self.n]
                    && self.d[..self.n / 32]
                        .iter()
                        .zip(&other.d)
                        .all(|(a, b)| a.to_bits() == b.to_bits())))
    }

    #[inline]
    #[cfg(target_arch = "x86_64")]
    pub(super) fn direct_shape(&self) -> bool {
        self.k && matches!(self.n, 512 | 2048)
    }

    #[cfg(target_arch = "x86_64")]
    pub(super) fn stream_shape(&self, stride: usize) -> bool {
        self.k && stream::stride(self.n) == Ok(stride)
    }

    fn check_row(&self, row: &[u8]) {
        let bytes = if self.k {
            self.n / 256 * Q4
        } else {
            self.n / 32 * Q8
        };
        assert!(self.n != 0 && row.len() == bytes);
    }

    pub(super) fn dot(&self, row: &[u8]) -> f32 {
        self.check_row(row);
        if !self.k {
            // Add the two 16-byte halves in integer space. Even and odd
            // blocks have separate four-lane FMA chains.
            let mut acc = [0.0; 8];
            for (i, b) in row.chunks_exact(Q8).enumerate() {
                let d = scale(b) * self.d[i];
                let x = &self.q[32 * i..][..32];
                for l in 0..4 {
                    let mut p = 0;
                    for j in 4 * l..4 * l + 4 {
                        p += b[2 + j] as i8 as i32 * x[j] as i32;
                        p += b[18 + j] as i8 as i32 * x[j + 16] as i32;
                    }
                    let a = &mut acc[(i & 1) * 4 + l];
                    *a = accumulate(d, p, *a);
                }
            }
            return sum8(acc);
        }
        let mut acc = 0.0;
        for (i, b) in row.chunks_exact(Q4).enumerate() {
            let (sc, m) = unpack(b);
            let mut p = 0;
            let mut bias = 0;
            for g in 0..8 {
                bias += m[g] as i32 * self.sums[8 * i + g] as i32;
                let x = &self.q[i * 256 + g * 32..][..32];
                let w = &b[16 + (g / 2) * 32..][..32];
                let shift = 4 * (g % 2);
                let mut sum = 0;
                for j in 0..32 {
                    sum += ((w[j] >> shift) & 15) as i32 * x[j] as i32;
                }
                p += sc[g] as i32 * sum;
            }
            // One signed correction and one dot per superblock.
            acc = accumulate(-self.d[i] * scale(&b[2..]), bias, acc);
            acc = accumulate(self.d[i] * scale(b), p, acc);
        }
        acc
    }

    /// Four rows share one activation tile. Odd Q8 block counts and final
    /// partial row tiles use the reference single-row kernel.
    ///
    /// # Safety
    /// The caller checks AVX2, FMA, F16C, AVX-512F/VL/VNNI and holds the
    /// current logical CPU's wide state guard for the full call.
    #[cfg(target_arch = "x86_64")]
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    pub(super) unsafe fn batch(&self, data: &[u8], stride: usize, dst: &mut [f32]) {
        assert!(stride != 0 && data.len() % stride == 0 && data.len() / stride == dst.len());
        if dst.is_empty() {
            return;
        }
        self.check_row(&data[..stride]);
        let n = if self.k || self.n % 64 == 0 {
            dst.len() / 4 * 4
        } else {
            0
        };
        let (body, tail) = dst.split_at_mut(n);
        for (b, out) in data[..n * stride]
            .chunks_exact(4 * stride)
            .zip(body.chunks_exact_mut(4))
        {
            // SAFETY: every tile has four complete rows. The Q8 branch
            // always has an even number of complete blocks in each row.
            unsafe {
                if self.k {
                    batch::q4(self, b, stride, out);
                } else {
                    batch::q8(self, b, stride, out);
                }
            }
        }
        for (b, out) in data[n * stride..].chunks_exact(stride).zip(tail) {
            // SAFETY: same feature checks and exactly one complete row.
            *out = unsafe { self.dot_vnni(b) };
        }
    }

    /// # Safety
    /// Caller checks AVX2, FMA, AVX-512F/VL/VNNI and guards the extended
    /// state on this logical CPU. EVEX.256 still needs the wide guard.
    #[cfg(target_arch = "x86_64")]
    #[target_feature(enable = "avx2,fma,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    pub(super) unsafe fn dot_vnni(&self, row: &[u8]) -> f32 {
        use core::arch::x86_64::*;
        self.check_row(row);
        if !self.k {
            let mut acc = [_mm_setzero_ps(); 2];
            for (i, b) in row.chunks_exact(Q8).enumerate() {
                let x = &self.q[i * 32..][..32];
                // SAFETY: exactly 32 weight bytes and 32 activations.
                let (w, q) = unsafe {
                    (
                        _mm256_loadu_si256(b[2..].as_ptr().cast()),
                        _mm256_loadu_si256(x.as_ptr().cast()),
                    )
                };
                // abs(-128) is 128 as u8. Negating q is exact (no -128).
                let p = _mm256_dpbusd_epi32(
                    _mm256_setzero_si256(),
                    _mm256_abs_epi8(w),
                    _mm256_sign_epi8(q, w),
                );
                let p = _mm_add_epi32(_mm256_castsi256_si128(p), _mm256_extracti128_si256::<1>(p));
                let d = _mm_set1_ps(scale(b) * self.d[i]);
                acc[i & 1] = _mm_fmadd_ps(d, _mm_cvtepi32_ps(p), acc[i & 1]);
            }
            let mut a = [0.0; 8];
            // SAFETY: each store writes exactly four elements.
            unsafe {
                _mm_storeu_ps(a.as_mut_ptr(), acc[0]);
                _mm_storeu_ps(a[4..].as_mut_ptr(), acc[1]);
            }
            sum8(a)
        } else {
            let mut total = _mm_setzero_ps();
            let mask = _mm256_set1_epi8(15);
            for (i, b) in row.chunks_exact(Q4).enumerate() {
                let (sc, m) = unpack(b);
                let mins = _mm_cvtepu8_epi16(_mm_cvtsi64_si128(i64::from_le_bytes(m)));
                let sums = &self.sums[i * 8..][..8];
                // SAFETY: eight i16 sums for this entire Q8_K block.
                let s = unsafe { _mm_loadu_si128(sums.as_ptr().cast()) };
                // Sum all eight groups as integers before each FMA. Rounding
                // individual vector lanes would change the next MoE routes.
                let bias = _mm_madd_epi16(mins, s);
                let bias = _mm_hadd_epi32(bias, bias);
                let bias = _mm_cvtepi32_ps(_mm_hadd_epi32(bias, bias));
                total = _mm_fmadd_ss(_mm_set_ss(-self.d[i] * scale(&b[2..])), bias, total);

                let mut lo = _mm256_setzero_si256();
                let mut hi = _mm256_setzero_si256();
                for (j, pack) in b[16..].chunks_exact(32).enumerate() {
                    let x = &self.q[i * 256 + 64 * j..][..64];
                    // SAFETY: pack has 32 bytes and x contains two groups.
                    let (w, xl, xh) = unsafe {
                        (
                            _mm256_loadu_si256(pack.as_ptr().cast()),
                            _mm256_loadu_si256(x.as_ptr().cast()),
                            _mm256_loadu_si256(x[32..].as_ptr().cast()),
                        )
                    };
                    let wl = _mm256_and_si256(w, mask);
                    let wh = _mm256_and_si256(_mm256_srli_epi16::<4>(w), mask);
                    // Pairwise absolute sum <= 2*15*127. Neither maddubs
                    // saturates. Each final lane has magnitude < 2^22.
                    let pl = _mm256_maddubs_epi16(wl, xl);
                    let ph = _mm256_maddubs_epi16(wh, xh);
                    lo = _mm256_dpwssd_epi32(lo, pl, _mm256_set1_epi16(sc[2 * j] as i16));
                    hi = _mm256_dpwssd_epi32(hi, ph, _mm256_set1_epi16(sc[2 * j + 1] as i16));
                }
                let p = _mm256_add_epi32(lo, hi);
                let p = _mm_add_epi32(_mm256_castsi256_si128(p), _mm256_extracti128_si256::<1>(p));
                let p = _mm_hadd_epi32(p, p);
                let p = _mm_cvtepi32_ps(_mm_hadd_epi32(p, p));
                total = _mm_fmadd_ss(_mm_set_ss(self.d[i] * scale(b)), p, total);
            }
            _mm_cvtss_f32(total)
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn half_conversion_and_midpoints() {
        for h in 0..=0x7bff {
            assert_eq!(pack_scale(half(h)), h);
        }
        assert_eq!(half(0x8000).to_bits(), (-0.0f32).to_bits());
        assert_eq!(half(0x8001), -1.0 / 16777216.0);
        assert_eq!(half(0x0400), 1.0 / 16384.0);
        assert_eq!(half(0x7bff), 65504.0);
        assert_eq!(half(0xfc00), f32::NEG_INFINITY);
        assert!(half(0x7e55).is_nan());
        for (x, bits) in [
            (0.5 / 16777216.0, 0),
            (1.5 / 16777216.0, 2),
            (1023.5 / 16777216.0, 1024),
            (1.0 + 1.0 / 2048.0, 0x3c00),
            (1.0 + 3.0 / 2048.0, 0x3c02),
            (65520.0, 0x7c00),
        ] {
            assert_eq!(pack_scale(x), bits);
        }
    }

    #[test]
    fn scalar_fma_keeps_a_tail_beyond_f64_at_a_midpoint() {
        let d = f32::from_bits(1.0f32.to_bits() + 1);
        // d*3 is halfway between consecutive floats; a tiny c changes
        // the tie in FP32, even though adding it in FP64 rounds it away.
        for sign in [1.0f32, -1.0] {
            let lo = sign * f32::from_bits(3.0f32.to_bits() + 1);
            let hi = sign * f32::from_bits(3.0f32.to_bits() + 2);
            assert_eq!(accumulate(sign * d, 3, -sign * 1e-30), lo);
            assert_eq!(accumulate(sign * d, 3, sign * 1e-30), hi);
            assert_eq!(accumulate(sign * d, 3, 0.0), hi);
        }
    }

    #[test]
    fn iq4_fetches_two_halves_per_block() {
        let mut row = [0u8; 36];
        for (b, h) in row.chunks_exact_mut(18).zip([0x3c00u16, 0xb800]) {
            b[..2].copy_from_slice(&h.to_le_bytes());
            for i in 0..16 {
                b[2 + i] = (i | ((15 - i) << 4)) as u8;
            }
        }
        let mut out = [0.0; 64];
        decode_iq4(&row, &mut out);
        let values = [
            -127, -104, -83, -65, -49, -35, -22, -10, 1, 13, 25, 38, 53, 69, 89, 113,
        ];
        for (i, v) in values.into_iter().enumerate() {
            assert_eq!(out[i], v as f32);
            assert_eq!(out[31 - i], v as f32);
            assert_eq!(out[32 + i], -0.5 * v as f32);
            assert_eq!(out[63 - i], -0.5 * v as f32);
        }
    }

    #[test]
    fn prepare_rejects_bad_rows_and_clears_zero_blocks() {
        let mut a = Input::new();
        assert!(a.prepare(&[], false).is_err());
        assert!(a.prepare(&[1.0; 31], false).is_err());
        assert!(a.prepare(&[1.0; 32], true).is_err());
        assert!(a.prepare(&vec![0.0; MAX + 32], false).is_err());
        for v in [f32::INFINITY, f32::NAN, f32::MAX, f32::from_bits(1)] {
            assert!(a.prepare(&[v; 32], false).is_err());
        }
        let mut x = [1.0; 256];
        x[..8].copy_from_slice(&[127.0, -127.0, 0.5, -0.5, 1.5, -1.5, 2.5, -2.5]);
        a.prepare(&x[..32], false).unwrap();
        assert_eq!(&a.q[..8], &[127, -127, 0, 0, 2, -2, 2, -2]);
        a.prepare(&x, true).unwrap();
        assert_eq!(a.d[0], -1.0);
        assert_eq!(&a.q[..8], &[-127, 127, 0, 0, -2, 2, -2, 2]);
        x.swap(0, 1);
        a.prepare(&x, true).unwrap();
        assert_eq!(a.d[0], 1.0);
        assert_eq!(a.sums[0], 24);
        a.prepare(&[0.0; 256], true).unwrap();
        assert_eq!(a.d[0], 0.0);
        assert_eq!(a.q[..256], [0; 256]);
        assert_eq!(a.sums[..8], [0; 8]);
    }

    #[test]
    fn q8_signed_endpoints_and_multiple_scales() {
        let mut x = [0.0; 64];
        let mut row = [0u8; 68];
        let mut expected = 0.0;
        for (i, v) in x.iter_mut().enumerate() {
            *v = if i % 3 == 0 { -127.0 } else { 127.0 };
            let w = [i8::MIN, 0, 1, -23, i8::MAX][i % 5];
            row[34 * (i / 32) + 2 + i % 32] = w as u8;
            expected += *v * w as f32 * if i < 32 { 0.5 } else { -2.0 };
        }
        row[..2].copy_from_slice(&0x3800u16.to_le_bytes());
        row[34..36].copy_from_slice(&0xc000u16.to_le_bytes());
        let mut out = [0.0; 64];
        decode_q8(&row, &mut out);
        assert_eq!(out[0], -64.0);
        assert_eq!(out[35], 256.0);
        assert_eq!(out[63], 46.0);
        let mut a = Input::new();
        a.prepare(&x, false).unwrap();
        assert_eq!(a.dot(&row), expected);
    }

    #[test]
    fn q4_six_bit_scales_and_minima_match_unpacked_integer_dot() {
        let sc = [63u8, 5, 42, 55, 17, 35, 49, 2];
        let m = [1u8, 58, 4, 45, 63, 6, 32, 16];
        let mut row = [0u8; 144];
        row[..4].copy_from_slice(&[0, 0x3c, 0, 0x38]); // 1, 1/2
        for i in 0..4 {
            row[4 + i] = sc[i] | ((sc[i + 4] >> 4) << 6);
            row[8 + i] = m[i] | ((m[i + 4] >> 4) << 6);
            row[12 + i] = (sc[i + 4] & 15) | ((m[i + 4] & 15) << 4);
        }
        assert_eq!(unpack(&row), (sc, m));
        let mut x = [0.0; 256];
        let mut twice = 0i32;
        for (i, v) in x.iter_mut().enumerate() {
            let g = i / 32;
            let q = ((i * 7 + 3 * g) % 16) as u8;
            row[16 + (g / 2) * 32 + i % 32] |= q << (4 * (g % 2));
            let y = if i == 0 { 127 } else { (i % 23) as i32 - 11 };
            *v = y as f32;
            twice += (2 * sc[g] as i32 * q as i32 - m[g] as i32) * y;
        }
        let mut a = Input::new();
        a.prepare(&x, true).unwrap();
        assert_eq!(a.dot(&row), twice as f32 * 0.5);
    }

    #[test]
    fn q8_unsigned_dot_correction_includes_negative_endpoint() {
        for bits in 0..=255u8 {
            for x in [-127i32, -1, 0, 1, 127] {
                let corrected = -128 * x + (bits ^ 0x80) as i32 * x;
                assert_eq!(corrected, bits as i8 as i32 * x);
            }
        }
    }

    #[cfg(all(target_arch = "x86_64", not(target_os = "uefi")))]
    #[test]
    fn four_rows_match_reference_for_mixed_scales_tails_and_large_integer_sums() {
        extern crate std;
        if !(std::is_x86_feature_detected!("avx2")
            && std::is_x86_feature_detected!("fma")
            && std::is_x86_feature_detected!("f16c")
            && std::is_x86_feature_detected!("avx512f")
            && std::is_x86_feature_detected!("avx512vl")
            && std::is_x86_feature_detected!("avx512vnni"))
        {
            return;
        }
        let mut input = Input::new();
        let mut seed = 0x435a_8273u32;
        let mut next = || {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            (seed >> 24) as u8
        };
        for (k, n, count) in [
            (false, 32, 1),
            (false, 64, 4),
            (false, 96, 7),
            (false, 256, 6),
            (false, 2048, 9),
            (false, MAX, 11),
            (true, 256, 4),
            (true, 512, 7),
            (true, 2048, 6),
            (true, MAX, 9),
        ] {
            let bytes = if k { Q4 } else { Q8 };
            let stride = n / if k { 256 } else { 32 } * bytes;
            let mut storage = vec![0u8; 1 + count * stride];
            let data = &mut storage[1..];
            let mut x = vec![0.; n];
            for case in 0..3 {
                for v in &mut x {
                    *v = match case {
                        0 => 0.0,
                        1 => -127.0,
                        _ => (next() as i8) as f32 / 57.0,
                    };
                }
                if case == 1 {
                    // The first Q4 superblock's magnitude is the odd
                    // integer 15*63*(256*127-1), larger than 2^24.
                    x[0] = -126.;
                }
                for (r, row) in data.chunks_exact_mut(stride).enumerate() {
                    for (i, b) in row.chunks_exact_mut(bytes).enumerate() {
                        if case == 1 {
                            b.fill(if k { 255 } else { 128 });
                        } else {
                            b.fill_with(&mut next);
                        }
                        let h = [0x3c01u16, 0xb801, 0x2137, 1, 0x8001, 0x3fce];
                        b[..2].copy_from_slice(&h[(r + i) % h.len()].to_le_bytes());
                        if k {
                            b[2..4].copy_from_slice(&h[(r + i + 2) % h.len()].to_le_bytes());
                        }
                    }
                }
                input.prepare(&x, k).unwrap();
                let mut got = vec![f32::NAN; count + 2];
                // SAFETY: the host feature checks include OS support.
                unsafe { input.batch(data, stride, &mut got[1..=count]) };
                assert!(got[0].is_nan() && got[count + 1].is_nan());
                for (r, row) in data.chunks_exact(stride).enumerate() {
                    let expected = input.dot(row);
                    assert_eq!(
                        got[1 + r].to_bits(),
                        expected.to_bits(),
                        "k={k}, n={n}, case={case}, row={r}"
                    );
                }
            }
        }
    }

    #[cfg(all(target_arch = "x86_64", not(target_os = "uefi")))]
    #[test]
    fn vnni_matches_scalar_for_unaligned_rows_and_reused_scratch() {
        extern crate std;
        if !(std::is_x86_feature_detected!("avx2")
            && std::is_x86_feature_detected!("fma")
            && std::is_x86_feature_detected!("avx512f")
            && std::is_x86_feature_detected!("avx512vl")
            && std::is_x86_feature_detected!("avx512vnni"))
        {
            return;
        }
        let mut a = Input::new();
        let mut seed = 0xa174_9b7du32;
        let mut next = || {
            seed ^= seed << 13;
            seed ^= seed >> 17;
            seed ^= seed << 5;
            seed
        };
        for (k, n) in [
            (false, 32),
            (true, 256),
            (false, MAX),
            (true, MAX),
            (false, 512),
        ] {
            let mut x = vec![0.0; n];
            let (bytes, width) = if k { (Q4, 256) } else { (Q8, 32) };
            let mut storage = vec![0u8; 1 + n / width * bytes];
            let row = &mut storage[1..];
            for r in 0..12 {
                for v in &mut x {
                    *v = (next() as i32 as f32) * 1.0e-8;
                }
                if r == 0 {
                    x.fill(0.0);
                } else if r == 1 {
                    x.fill(127.0);
                }
                for b in row.chunks_exact_mut(bytes) {
                    for v in &mut *b {
                        *v = if r == 1 {
                            if k {
                                255
                            } else {
                                128
                            }
                        } else {
                            next() as u8
                        };
                    }
                    for h in b[..if k { 4 } else { 2 }].chunks_exact_mut(2) {
                        h[1] = 0x20 + (h[1] & 31);
                    }
                }
                a.prepare(&x, k).unwrap();
                let reference = a.dot(row);
                // SAFETY: the host OS and CPU support every feature above.
                let got = unsafe { a.dot_vnni(row) };
                assert_eq!(got.to_bits(), reference.to_bits(), "k={k}, n={n}, r={r}");
            }
        }
    }
}
