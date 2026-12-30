//! Optional lossless layout for selected Q4_K experts. A dword owns one
//! output row. The two nibbles now belong to the *same* scale group.
//! All changes in association are within exact integer sums only.
use super::{unpack, Result, Q4};
pub(in super::super) const ROWS: usize = 16;
pub(in super::super) const BLOCK: usize = 2368;
const DATA: usize = 320;

pub(in super::super) fn stride(cols: usize) -> Result<usize> {
    match cols {
        512 | 2048 => Ok(cols / 256 * (BLOCK / ROWS)),
        _ => Err("stream columns"),
    }
}

/// Eight group multipliers and minima are expanded from six to eight bits.
/// A 4-byte word in the low half goes with the word 16 columns later in
/// the high half. No floating point conversion at pack time.
pub(in super::super) fn pack(src: &[u8], cols: usize, dst: &mut [u8]) -> Result<()> {
    let tile = ROWS * stride(cols)?;
    let row = cols / 256 * Q4;
    if src.is_empty()
        || src.len() % (ROWS * row) != 0
        || dst.len() % tile != 0
        || src.len() / (ROWS * row) != dst.len() / tile
    {
        return Err("stream source or destination");
    }
    for (matrix, out) in src.chunks_exact(ROWS * row).zip(dst.chunks_exact_mut(tile)) {
        for (k, block) in out.chunks_exact_mut(BLOCK).enumerate() {
            for (r, bytes) in matrix.chunks_exact(row).enumerate() {
                let b = &bytes[k * Q4..][..Q4];
                block[r * 2..][..2].copy_from_slice(&b[..2]);
                block[32 + r * 2..][..2].copy_from_slice(&b[2..4]);
                let (sc, m) = unpack(b);
                for pair in 0..4 {
                    let g = 2 * pair;
                    block[64 + pair * 32 + r * 2..][..2].copy_from_slice(&m[g..g + 2]);
                    block[192 + g * 16 + r] = sc[g];
                    block[192 + (g + 1) * 16 + r] = sc[g + 1];
                    let w = &b[16 + pair * 32..][..32];
                    for j in 0..4 {
                        let a = u32::from_le_bytes(w[j * 4..][..4].try_into().unwrap());
                        let c = u32::from_le_bytes(w[16 + j * 4..][..4].try_into().unwrap());
                        let lo = (a & 0x0f0f_0f0f) | ((c << 4) & 0xf0f0_f0f0);
                        let hi = ((a >> 4) & 0x0f0f_0f0f) | (c & 0xf0f0_f0f0);
                        let at = DATA + g * 256 + j * 64 + r * 4;
                        block[at..][..4].copy_from_slice(&lo.to_le_bytes());
                        block[at + 256..][..4].copy_from_slice(&hi.to_le_bytes());
                    }
                }
            }
        }
    }
    Ok(())
}

#[cfg(target_arch = "x86_64")]
mod x86 {
    use super::super::Input;
    use super::{stride, BLOCK, DATA, ROWS};
    use core::arch::x86_64::*;

    impl Input {
        /// # Safety
        /// The caller holds a validated AVX-512F/BW/VNNI, FMA wide-state
        /// guard. Each block was produced by pack for this input width.
        #[target_feature(enable = "avx512f,avx512bw,avx512vnni,fma")]
        #[inline(never)]
        pub(in super::super::super) unsafe fn stream<const WORD: bool>(
            &self,
            data: &[u8],
            dst: &mut [f32],
        ) {
            assert!(self.direct_shape() && dst.len() % ROWS == 0);
            let row = stride(self.n).unwrap();
            assert_eq!(dst.len().checked_mul(row), Some(data.len()));
            let n = self.n / 256;
            assert!(self.d.len() >= n && self.sums.len() >= 8 * n && self.q.len() >= n * 256);
            for (tile, out) in data
                .chunks_exact(row * ROWS)
                .zip(dst.chunks_exact_mut(ROWS))
            {
                let mut acc = _mm512_setzero_ps();
                for (k, block) in tile.chunks_exact(BLOCK).enumerate() {
                    // SAFETY: 64 bytes of FP16, 4 x 32 bytes of paired
                    // minima, 8 x 16 bytes of scales and 8 x 256 bytes of
                    // weights. Input backing arrays checked above.
                    unsafe {
                        let p = block.as_ptr();
                        let scale = _mm512_cvtph_ps(_mm256_loadu_si256(p.cast()));
                        let minimum = _mm512_cvtph_ps(_mm256_loadu_si256(p.add(32).cast()));
                        let mut bias = _mm512_setzero_si512();
                        for pair in 0..4 {
                            let m = _mm256_loadu_si256(p.add(64 + 32 * pair).cast());
                            let x = self
                                .sums
                                .as_ptr()
                                .add(k * 8 + 2 * pair)
                                .cast::<i32>()
                                .read_unaligned();
                            bias = _mm512_dpwssd_epi32(
                                bias,
                                _mm512_cvtepu8_epi16(m),
                                _mm512_set1_epi32(x),
                            );
                        }
                        let step = *self.d.get_unchecked(k);
                        let dm = _mm512_mul_ps(_mm512_set1_ps(-step), minimum);
                        acc = _mm512_fmadd_ps(dm, _mm512_cvtepi32_ps(bias), acc);
                        let mut total = _mm512_setzero_si512();
                        for g in 0..8 {
                            let s =
                                _mm512_cvtepu8_epi32(_mm_loadu_si128(p.add(192 + 16 * g).cast()));
                            let w = p.add(DATA + g * 256);
                            let x = self.q.as_ptr().add(k * 256 + g * 32);
                            total = group::<WORD>(total, s, w, x);
                        }
                        let dw = _mm512_mul_ps(_mm512_set1_ps(step), scale);
                        acc = _mm512_fmadd_ps(dw, _mm512_cvtepi32_ps(total), acc);
                    }
                }
                // SAFETY: one complete 16-row tile.
                unsafe { _mm512_storeu_ps(out.as_mut_ptr(), acc) };
            }
        }
    }

    #[inline]
    #[target_feature(enable = "avx512f,avx512bw,avx512vnni")]
    unsafe fn group<const WORD: bool>(
        total: __m512i,
        s: __m512i,
        w: *const u8,
        x: *const i8,
    ) -> __m512i {
        let mask = _mm512_set1_epi8(15);
        let mut lo = _mm512_setzero_si512();
        let mut hi = lo;
        for i in 0..4 {
            // SAFETY: four 64-byte weights and two halves of a full 32-byte input.
            let (v, a, b) = unsafe {
                (
                    _mm512_loadu_si512(w.add(i * 64).cast()),
                    _mm512_set1_epi32(x.add(4 * i).cast::<i32>().read_unaligned()),
                    _mm512_set1_epi32(x.add(16 + 4 * i).cast::<i32>().read_unaligned()),
                )
            };
            let low = _mm512_and_si512(v, mask);
            if WORD {
                let high = _mm512_and_si512(_mm512_srli_epi16::<4>(v), mask);
                // All eight pair sums fit: 16 * 128 * 15 = 30720.
                lo = _mm512_add_epi16(lo, _mm512_maddubs_epi16(low, a));
                hi = _mm512_add_epi16(hi, _mm512_maddubs_epi16(high, b));
            } else {
                lo = _mm512_dpbusd_epi32(lo, low, a);
                // Keep the high nibble scaled by 16 for four loads.
                hi = _mm512_dpbusd_epi32(hi, _mm512_andnot_si512(mask, v), b);
            }
        }
        // 256 * 128 * 15 * 63 fits in i32. Only after all eight
        // weighted groups do we convert the final sum to f32.
        if WORD {
            let dup = _mm512_or_si512(s, _mm512_slli_epi32::<16>(s));
            _mm512_dpwssd_epi32(total, _mm512_add_epi16(lo, hi), dup)
        } else {
            let sum = _mm512_add_epi32(lo, _mm512_srai_epi32::<4>(hi));
            _mm512_add_epi32(total, _mm512_mullo_epi32(sum, s))
        }
    }
}

#[cfg(test)]
mod tests {
    use super::super::{fma, scale, Input};
    use super::*;
    use alloc::{vec, vec::Vec};

    // Independent scalar indexing for each of the 16 output lanes.
    fn read_lane(blocks: &[u8], lane: usize, q: &Input) -> f32 {
        let mut y = 0.0;
        for (k, b) in blocks.chunks_exact(BLOCK).enumerate() {
            let mut bias = 0i32;
            let mut dot = 0i32;
            for g in 0..8 {
                let m = b[64 + 32 * (g / 2) + lane * 2 + g % 2];
                bias += m as i32 * q.sums[k * 8 + g] as i32;
                let mut sum = 0i32;
                for j in 0..32 {
                    let byte = b[DATA + g * 256 + (j % 16 / 4) * 64 + lane * 4 + j % 4];
                    let w = (byte >> (4 * (j / 16))) & 15;
                    sum += w as i32 * q.q[256 * k + g * 32 + j] as i32;
                }
                dot += sum * b[192 + 16 * g + lane] as i32;
            }
            y = fma(-q.d[k] * scale(&b[32 + lane * 2..]), bias as f32, y);
            y = fma(q.d[k] * scale(&b[lane * 2..]), dot as f32, y);
        }
        y
    }

    #[test]
    fn sixteen_rows_all_groups_and_signed_limits() {
        let mut seed = 0x31c4_2a8fu32;
        for cols in [512, 2048] {
            let row = cols / 256 * Q4;
            let len = ROWS * 3;
            let mut data = vec![0; row * len + 3];
            let src = &mut data[3..];
            for (i, b) in src.chunks_exact_mut(Q4).enumerate() {
                for x in b.iter_mut() {
                    seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                    *x = (seed >> 24) as u8;
                }
                b[1] = (b[1] & 0x87) | 0x24;
                b[3] = (b[3] & 0x87) | 0x17;
                if i % 7 == 0 {
                    b[4..].fill(0xff);
                }
                if i % 31 == 2 {
                    b[4..16].fill(0);
                }
            }
            let mut packed = vec![0; len * stride(cols).unwrap() + 1];
            let dst = &mut packed[1..];
            pack(src, cols, dst).unwrap();
            let mut q = Input::new();
            let mut x: Vec<_> = (0..cols).map(|i| (i * 47 % 181) as f32 - 90.).collect();
            for set in 0..4 {
                if set > 0 {
                    x.fill([0., 127., -127., 0.][set]);
                }
                q.prepare(&x, true).unwrap();
                let expected: Vec<_> = src.chunks_exact(row).map(|r| q.dot(r).to_bits()).collect();
                for (t, b) in dst.chunks_exact(ROWS * stride(cols).unwrap()).enumerate() {
                    for r in 0..ROWS {
                        assert_eq!(read_lane(b, r, &q).to_bits(), expected[t * ROWS + r]);
                    }
                }
                #[cfg(target_arch = "x86_64")]
                {
                    extern crate std;
                    if std::is_x86_feature_detected!("avx512vnni")
                        && std::is_x86_feature_detected!("avx512bw")
                        && std::is_x86_feature_detected!("fma")
                    {
                        let mut y = vec![f32::NAN; len];
                        // SAFETY: OS support and instructions checked above.
                        unsafe { q.stream::<false>(dst, &mut y) };
                        assert!(y.iter().map(|v| v.to_bits()).eq(expected.iter().copied()));
                        y.fill(f32::NAN);
                        unsafe { q.stream::<true>(dst, &mut y) };
                        assert!(y.iter().map(|v| v.to_bits()).eq(expected.iter().copied()));
                    }
                }
            }
        }
    }

    #[test]
    fn partial_or_wrong_tiles_leave_destination_alone() {
        let mut a = vec![13; ROWS * stride(512).unwrap()];
        let b = vec![0; ROWS * 2 * Q4];
        assert!(pack(&b[1..], 512, &mut a).is_err());
        assert!(pack(&b, 512, &mut a[1..]).is_err());
        assert!(pack(&b, 256, &mut a).is_err());
        assert!(pack(&[], 512, &mut a).is_err());
        assert!(a.iter().all(|&b| b == 13));
    }
}
