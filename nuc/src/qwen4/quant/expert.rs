//! Q8_K activation conversion for the routed experts. Q8_K uses the
//! signed first maximum of 256 inputs. The packed weights remain Q4_K.
use super::{prepare::convert32, Input, Result, MAX};
use core::arch::x86_64::*;

impl Input {
    /// # Safety
    /// Requires a wide-state guard, AVX2 and AVX-512F. The caller supplies
    /// the same nearest-even MXCSR environment as for the Q8_0 path.
    #[target_feature(enable = "avx2,avx512f")]
    #[inline(never)]
    pub(in super::super) unsafe fn prepare_k_vector(&mut self, x: &[f32]) -> Result<()> {
        self.n = 0;
        if x.is_empty()
            || x.len() > MAX
            || x.len() % 256 != 0
            || self.d.len() < x.len() / 256
            || self.q.len() < x.len()
            || self.sums.len() < x.len() / 32
        {
            return Err("bad quantized input length");
        }
        for (i, src) in x.chunks_exact(256).enumerate() {
            // Compare magnitudes as integers. All NaNs and infinities have
            // larger magnitude bits than any finite float.
            let abs = _mm512_set1_epi32(i32::MAX);
            let mut maxima = [_mm512_setzero_si512(); 4];
            for (j, v) in src.chunks_exact(16).enumerate() {
                // SAFETY: 16 initialized consecutive f32 values.
                let b = unsafe { _mm512_loadu_si512(v.as_ptr().cast()) };
                maxima[j % 4] = _mm512_max_epi32(maxima[j % 4], _mm512_and_si512(abs, b));
            }
            let max_bits = _mm512_reduce_max_epi32(_mm512_max_epi32(
                _mm512_max_epi32(maxima[0], maxima[1]),
                _mm512_max_epi32(maxima[2], maxima[3]),
            ));
            if max_bits >= f32::INFINITY.to_bits() as i32 {
                return Err("nonfinite quantized input");
            }
            let (inv, scale) = if max_bits == 0 {
                (0., 0.)
            } else {
                // MAXPS need not keep the first signed extremum. Recover
                // it in address order, including ties across 16-wide groups.
                let mut peak = None;
                for v in src.chunks_exact(16) {
                    // SAFETY: one complete vector inside this superblock.
                    let b = unsafe { _mm512_loadu_si512(v.as_ptr().cast()) };
                    let mask = _mm512_cmpeq_epi32_mask(
                        _mm512_and_si512(b, abs),
                        _mm512_set1_epi32(max_bits),
                    );
                    if mask != 0 {
                        peak = Some(v[mask.trailing_zeros() as usize]);
                        break;
                    }
                }
                let inv = -127. / peak.ok_or("Q8_K peak")?;
                (inv, 1. / inv)
            };
            if !inv.is_finite() || !scale.is_finite() {
                return Err("quantized input scale out of range");
            }
            self.d[i] = scale;
            let mut partial = [_mm_setzero_si128(); 2];
            for half in 0..2 {
                let mut values = [_mm256_setzero_si256(); 4];
                for (j, a) in values.iter_mut().enumerate() {
                    let p = half * 128 + j * 32;
                    // SAFETY: p <= 224. Both loads and the 32-byte store
                    // lie in the current 256-element superblock.
                    unsafe {
                        let dst = self.q.as_mut_ptr().add(i * 256 + p);
                        let [a0, a1] = convert32(
                            _mm512_loadu_ps(src.as_ptr().add(p)),
                            _mm512_loadu_ps(src.as_ptr().add(p + 16)),
                            _mm_set1_ps(inv),
                        );
                        let q = _mm256_inserti128_si256::<1>(_mm256_castsi128_si256(a0), a1);
                        _mm256_storeu_si256(dst.cast(), q);
                        let pair = _mm256_maddubs_epi16(_mm256_set1_epi8(1), q);
                        *a = _mm256_madd_epi16(pair, _mm256_set1_epi16(1));
                    }
                }
                // Two hadds give four sums in each 128-bit lane. The final
                // addition combines the two halves of each 32-element group.
                let a = _mm256_hadd_epi32(values[0], values[1]);
                let b = _mm256_hadd_epi32(values[2], values[3]);
                let c = _mm256_hadd_epi32(a, b);
                partial[half] =
                    _mm_add_epi32(_mm256_castsi256_si128(c), _mm256_extracti128_si256::<1>(c));
            }
            // SAFETY: eight i16 sums are within the checked destination.
            // Each absolute sum is at most 32*127, so packing is lossless.
            unsafe {
                _mm_storeu_si128(
                    self.sums.as_mut_ptr().add(8 * i).cast(),
                    _mm_packs_epi32(partial[0], partial[1]),
                )
            };
        }
        self.k = true;
        self.n = x.len();
        Ok(())
    }
}

impl Input {
    /// Project two independent Q8_K inputs with the same Q4_K rows.
    ///
    /// # Safety
    /// The caller holds the checked per-CPU wide-state guard and passes
    /// complete, unmodified input buffers returned by prepare[_k_vector].
    #[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
    #[inline(never)]
    pub(in super::super) unsafe fn expert_pair(
        &self,
        other: &Self,
        data: &[u8],
        stride: usize,
        dst: [&mut [f32]; 2],
    ) -> bool {
        let [a, b] = dst;
        if !self.k
            || !other.k
            || !matches!(self.n, 512 | 2048)
            || self.n != other.n
            || stride != self.n / 256 * super::Q4
            || a.len() != b.len()
            || a.len().checked_mul(stride) != Some(data.len())
        {
            return false;
        }
        let n = a.len() / 4 * 4;
        for start in (0..n).step_by(4) {
            // SAFETY: each tile is exactly four complete Q4_K rows and
            // the matching inputs have self.n valid Q8_K elements.
            let pair =
                unsafe { project([self, other], &data[start * stride..][..4 * stride], stride) };
            // SAFETY: start + 4 <= n <= both output lengths.
            unsafe {
                _mm_storeu_ps(a.as_mut_ptr().add(start), pair[0]);
                _mm_storeu_ps(b.as_mut_ptr().add(start), pair[1]);
            }
        }
        // A GGUF page boundary can leave up to three rows on each side.
        for i in n..a.len() {
            let row = &data[i * stride..][..stride];
            // SAFETY: same guarded, complete rows as in the existing tail.
            unsafe {
                a[i] = self.dot_vnni(row);
                b[i] = other.dot_vnni(row);
            }
        }
        true
    }
}

/// Process four rows with two potentially different scales and minima
/// contributions. Keep all integer terms together until the same single
/// conversion per superblock as in the single-input implementation.
#[target_feature(enable = "avx2,fma,f16c,avx512f,avx512vl,avx512vnni")]
#[inline]
unsafe fn project(x: [&Input; 2], b: &[u8], stride: usize) -> [__m128; 2] {
    use super::{batch::horizontal, unpack, Q4};
    let mut acc = [_mm_setzero_ps(); 2];
    for i in 0..x[0].n / 256 {
        // SAFETY: exactly eight initialized sums per prepared superblock.
        let sums = x.map(|v| unsafe { _mm_loadu_si128(v.sums.as_ptr().add(i * 8).cast()) });
        let mut bias = [[_mm_setzero_si128(); 4]; 2];
        let mut scales = [[0_u8; 8]; 4];
        let mut header = [0; 4];
        for r in 0..4 {
            let block = &b[r * stride + i * Q4..][..Q4];
            let (sc, m) = unpack(block);
            scales[r] = sc;
            header[r] = i32::from_le_bytes(block[..4].try_into().unwrap());
            let mins = _mm_cvtepu8_epi16(_mm_cvtsi64_si128(i64::from_le_bytes(m)));
            for p in 0..2 {
                bias[p][r] = _mm_madd_epi16(mins, sums[p]);
            }
        }
        let d = _mm256_cvtph_ps(_mm_setr_epi32(header[0], header[1], header[2], header[3]));
        let (l, h) = (_mm256_castps256_ps128(d), _mm256_extractf128_ps::<1>(d));
        let minimum = _mm_shuffle_ps::<0xdd>(l, h);
        let scale = _mm_shuffle_ps::<0x88>(l, h);
        for p in 0..2 {
            let dm = _mm_mul_ps(_mm_set1_ps(-x[p].d[i]), minimum);
            acc[p] = _mm_fmadd_ps(dm, horizontal(bias[p]), acc[p]);
        }
        let mut dots = [[_mm256_setzero_si256(); 4]; 2];
        for j in 0..4 {
            // SAFETY: each j consumes consecutive groups of 64 signed bytes.
            let inputs = x.map(|v| unsafe {
                let q = v.q.as_ptr().add(i * 256 + j * 64);
                [
                    _mm256_loadu_si256(q.cast()),
                    _mm256_loadu_si256(q.add(32).cast()),
                ]
            });
            for r in 0..4 {
                // SAFETY: 16 header bytes + 4 packed groups in each complete block.
                let w = unsafe {
                    _mm256_loadu_si256(b.as_ptr().add(r * stride + i * Q4 + 16 + j * 32).cast())
                };
                let mask = _mm256_set1_epi8(15);
                let lo = _mm256_and_si256(w, mask);
                let hi = _mm256_and_si256(_mm256_srli_epi16::<4>(w), mask);
                let a = _mm256_set1_epi16(i16::from(scales[r][2 * j]));
                let c = _mm256_set1_epi16(i16::from(scales[r][2 * j + 1]));
                for p in 0..2 {
                    // 2*15*127 fits i16. Even the sum over all groups of
                    // 256*15*127*63 fits i32, regardless of the fold order.
                    let l = _mm256_maddubs_epi16(lo, inputs[p][0]);
                    let h = _mm256_maddubs_epi16(hi, inputs[p][1]);
                    let sum = _mm256_dpwssd_epi32(dots[p][r], l, a);
                    dots[p][r] = _mm256_dpwssd_epi32(sum, h, c);
                }
            }
        }
        for p in 0..2 {
            let folded = dots[p].map(|v| {
                _mm_add_epi32(_mm256_castsi256_si128(v), _mm256_extracti128_si256::<1>(v))
            });
            let dw = _mm_mul_ps(_mm_set1_ps(x[p].d[i]), scale);
            acc[p] = _mm_fmadd_ps(dw, horizontal(folded), acc[p]);
        }
    }
    acc
}
