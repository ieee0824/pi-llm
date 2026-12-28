//! Exact 16-bit activations as unsigned low and signed high bytes.
//! The original 4-bit panel is unchanged. The two nibbles in each byte
//! select columns [0,4,1,5] and [2,6,3,7] of each eight-column block.
use super::{Input, Wide};

pub(super) fn available() -> bool {
    #[cfg(target_arch = "x86_64")]
    {
        core::arch::x86_64::__cpuid(1).ecx & (1 << 9) != 0
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        false
    }
}

// AVX2 reloads one packed dword per broadcast. The original input is
// retained independently for the SSE2 fallback and the reference check.
pub(super) fn separate(input: &Input) -> Input {
    // VPMADDUBSW needs a bias to keep the low sums in signed range.
    Input {
        correction: 65536 - input.correction,
        ..planes(input)
    }
}

pub(super) fn planes(input: &Input) -> Input {
    let mut pairs = [0; 16];
    let mask = 0x00ff00ff;
    for i in 0..4 {
        for j in 0..2 {
            let a = input.pairs[4 * i + j];
            let b = input.pairs[4 * i + j + 2];
            pairs[4 * i + 2 * j] = (a & mask) | ((b & mask) << 8);
            pairs[4 * i + 2 * j + 1] = ((a >> 8) & mask) | (b & !mask);
        }
    }
    Input {
        pairs,
        correction: input.correction,
        factor: input.factor,
    }
}

pub(super) fn broadcast(input: &Input) -> Wide {
    Wide(separate(input).pairs.map(|v| [v; 4]))
}

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "ssse3")]
pub(super) unsafe fn product<const N: usize>(
    panels: &[u8],
    size: usize,
    input: &[Input],
    groups: usize,
    wide: &[Wide],
) -> [[f32; 4]; N] {
    use core::arch::x86_64::*;
    assert!(size == 72 || size == 80);
    assert!(input.len() >= groups * N && panels.len() == groups * size);
    assert!(wide.len() >= groups * N);
    let nibble = _mm_set1_epi8(15);
    let flip = _mm_set1_epi16(i16::MIN);
    let ones = _mm_set1_epi16(1);
    let hundreds = _mm_set1_epi16(256);
    let mut acc = [_mm_setzero_ps(); N];
    for (g, p) in panels.chunks_exact(size).enumerate() {
        let mut low = [_mm_setzero_si128(); N];
        let mut high = low;
        for i in 0..4 {
            // SAFETY: each panel starts with four complete 16-byte blocks.
            let v = unsafe { _mm_loadu_si128(p.as_ptr().add(i * 16).cast()) };
            let codes = [
                _mm_and_si128(v, nibble),
                _mm_and_si128(_mm_srli_epi16::<4>(v), nibble),
            ];
            for k in 0..N {
                let a = &wide[k * groups + g].0;
                for j in 0..2 {
                    // SAFETY: these are both complete arrays of 4 i32s.
                    let lo = unsafe { _mm_loadu_si128(a[4 * i + 2 * j].as_ptr().cast()) };
                    let hi = unsafe { _mm_loadu_si128(a[4 * i + 2 * j + 1].as_ptr().cast()) };
                    // q is 0..15, so it can be the signed or unsigned argument.
                    // Neither adjacent pair can saturate. The eight low sums
                    // are unsigned (0..61200), high sums signed (-30720..30480).
                    low[k] = _mm_add_epi16(low[k], _mm_maddubs_epi16(lo, codes[j]));
                    high[k] = _mm_add_epi16(high[k], _mm_maddubs_epi16(codes[j], hi));
                }
            }
        }
        // SAFETY: each panel ends in four contiguous FP32 or BF16 scales.
        let factors = unsafe {
            let ptr = p.as_ptr().add(64);
            if size == 80 {
                _mm_loadu_ps(ptr.cast())
            } else {
                let b = _mm_loadl_epi64(ptr.cast());
                _mm_castsi128_ps(_mm_unpacklo_epi16(_mm_setzero_si128(), b))
            }
        };
        for k in 0..N {
            // Map [0,65535] to [-32768,32767] before the signed horizontal
            // add. Restore 32768 twice per lane and subtract 8*sum(input).
            let x = &input[k * groups + g];
            let lo = _mm_madd_epi16(_mm_xor_si128(low[k], flip), ones);
            let hi = _mm_madd_epi16(high[k], hundreds);
            let sum = _mm_add_epi32(_mm_add_epi32(hi, lo), _mm_set1_epi32(65536 - x.correction));
            let v = _mm_mul_ps(_mm_cvtepi32_ps(sum), _mm_set1_ps(x.factor));
            acc[k] = _mm_add_ps(acc[k], _mm_mul_ps(v, factors));
        }
    }
    let mut out = [[0.; 4]; N];
    for k in 0..N {
        // SAFETY: the destination has four f32s.
        unsafe { _mm_storeu_ps(out[k].as_mut_ptr(), acc[k]) };
    }
    out
}

#[cfg(all(test, target_arch = "x86_64"))]
#[test]
fn extreme_bytes_accumulate_without_saturating() {
    if !available() {
        return;
    }
    for code in [0u8, 1, 7, 8, 9, 15] {
        let mut weights = [code | code << 4; 80];
        for w in weights[64..].chunks_exact_mut(4) {
            w.copy_from_slice(&1f32.to_le_bytes());
        }
        for x in [-32768i32, -32767, -1, 0, 1, 127, 128, 255, 32767] {
            let word = (x & 65535) | (x << 16);
            let input = [Input {
                pairs: [word; 16],
                correction: 32 * 8 * x,
                factor: 1.,
            }];
            let wide = [broadcast(&input[0])];
            // SAFETY: feature checked above, exactly one complete group.
            let out = unsafe { product::<1>(&weights, 80, &input, 1, &wide) };
            assert_eq!(out[0], [(32 * x * (i32::from(code) - 8)) as f32; 4]);
        }
    }
}

#[test]
fn byte_planes_reconstruct_all_signed_activations() {
    // Visit all signed words, putting distinct values in each byte position.
    // 257 is odd and permutes the 16-bit residues.
    for base in (0u32..65536).step_by(32) {
        let vals: [i16; 32] = core::array::from_fn(|i| ((base + i as u32) * 257) as i16);
        let original = Input {
            pairs: core::array::from_fn(|i| {
                i32::from(vals[2 * i] as u16) | (i32::from(vals[2 * i + 1]) << 16)
            }),
            factor: 0.0125,
            correction: 8 * vals.iter().map(|&x| i32::from(x)).sum::<i32>(),
        };
        let bytes = separate(&original);
        assert_eq!(bytes.factor.to_bits(), original.factor.to_bits());
        assert_eq!(bytes.correction + original.correction, 65536);
        for i in 0..8 {
            for (k, delta) in [0, 4, 1, 5].into_iter().enumerate() {
                let low = (bytes.pairs[i * 2] >> (k * 8)) as u8;
                let high = (bytes.pairs[i * 2 + 1] >> (k * 8)) as i8;
                assert_eq!(
                    i16::from(low) + (i16::from(high) << 8),
                    vals[8 * (i / 2) + 2 * (i % 2) + delta]
                );
            }
        }
    }
}
