//! Reorder the 64 bytes of activations, leaving zero-point correction and
//! FP32 scale untouched. A packed word holds eight weights: its low nibbles
//! select x[0,4,1,5] and its high nibbles select x[2,6,3,7].
pub fn prepare(src: &[u8], dst: &mut [u8]) {
    assert_eq!(src.len(), dst.len());
    assert_eq!(src.len() % 72, 0);
    for (block, packed) in src.chunks_exact(72).zip(dst.chunks_exact_mut(72)) {
        for (s, d) in block[..64]
            .chunks_exact(16)
            .zip(packed[..64].chunks_exact_mut(16))
        {
            for (i, j) in [0, 4, 1, 5, 2, 6, 3, 7].into_iter().enumerate() {
                let k = i / 4 * 8 + i % 4;
                d[k] = s[2 * j];
                d[k + 4] = s[2 * j + 1];
            }
        }
        packed[64..].copy_from_slice(&block[64..]);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn every_i16_pattern_in_every_weight_position() {
        let mut src = [0u8; 72];
        src[64..].copy_from_slice(&[0x81, 7, 9, 6, 0x91, 0xff, 2, 3]);
        let mut dst = [0u8; 72];
        for seed in 0..=u16::MAX {
            for i in 0..32 {
                src[2 * i..2 * i + 2]
                    .copy_from_slice(&seed.wrapping_add(157 * i as u16).to_le_bytes());
            }
            prepare(&src, &mut dst);
            assert_eq!(dst[64..], src[64..]);
            for i in 0..32 {
                // Compute the nibble position from the even/odd QW41 layout,
                // independently of the packing permutation above.
                let nibble = (i % 8) / 2 + 4 * (i % 2);
                let pos = 16 * (i / 8) + (nibble % 2) * 8 + nibble / 2;
                let got = i32::from(dst[pos]) + 256 * i32::from(dst[pos + 4] as i8);
                assert_eq!(got, i32::from(seed.wrapping_add(157 * i as u16) as i16));
            }
        }
    }
}
