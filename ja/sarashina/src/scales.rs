//! Recover the same f32 scales as Decoder::scale directly from the two
//! BF16 byte planes. This buffer is never shared with an in-flight job.
#[cfg(any(not(feature = "scale-lut"), test))]
use super::from_bf;

#[cfg(feature = "scale-lut")]
const fn table() -> [f32; 65536] {
    let mut lut = [0.; 65536];
    let mut i = 0;
    while i < lut.len() {
        lut[i] = f32::from_bits((i as u32) << 16) / 7.0;
        i += 1;
    }
    lut
}
#[cfg(feature = "scale-lut")]
pub(super) static SCALE: super::DevTable<[f32; 65536]> =
    super::DevTable::new(*b"PiDevScale7\0", table());

#[inline(always)]
fn convert(bits: u16) -> f32 {
    #[cfg(feature = "scale-lut")]
    {
        SCALE.values[bits as usize]
    }
    #[cfg(not(feature = "scale-lut"))]
    {
        from_bf(bits) / 7.0
    }
}

pub(crate) fn fill(dest: &mut [f32], bytes: &[u8], plane: super::pack::Plane) {
    let n = dest.len();
    #[cfg(feature = "scale-bits")]
    if plane.bits != 8 {
        match plane.bits {
            2 => fill_offsets::<4, 2>(dest, bytes, plane.base),
            4 => fill_offsets::<2, 4>(dest, bytes, plane.base),
            _ => panic!("scale width"),
        }
        return;
    }
    assert_eq!(plane.bits, 8);
    assert_eq!(bytes.len(), 2 * n);
    let (lo, hi) = bytes.split_at(n);
    #[cfg(feature = "scale-words")]
    if n > 0 && n % 32 == 0 && bytes.as_ptr() as usize % 4 == 0 {
        // Caller has established that the two adjacent n-byte planes
        // contain 32 symbols per iteration and the output has n words.
        #[cfg(target_arch = "arm")]
        {
            extern "C" {
                fn sara_scale_words(lo: *const u8, hi: *const u8, dst: *mut f32, lut: *const f32);
            }
            unsafe {
                sara_scale_words(
                    lo.as_ptr(),
                    hi.as_ptr(),
                    dest.as_mut_ptr(),
                    SCALE.values.as_ptr(),
                );
            }
        }
        #[cfg(not(target_arch = "arm"))]
        for i in (0..n).step_by(4) {
            let l = u32::from_le_bytes(lo[i..][..4].try_into().unwrap());
            let h = u32::from_le_bytes(hi[i..][..4].try_into().unwrap());
            let even = (l & 0x00ff00ff) | ((h & 0x00ff00ff) << 8);
            let odd = ((l >> 8) & 0x00ff00ff) | (h & 0xff00ff00);
            dest[i] = convert(even as u16);
            dest[i + 1] = convert(odd as u16);
            dest[i + 2] = convert((even >> 16) as u16);
            dest[i + 3] = convert((odd >> 16) as u16);
        }
        return;
    }
    for ((d, &l), &h) in dest.iter_mut().zip(lo).zip(hi) {
        *d = convert(u16::from_le_bytes([l, h]));
    }
}

#[cfg(feature = "scale-bits")]
fn fill_offsets<const COUNT: usize, const BITS: u8>(dest: &mut [f32], bytes: &[u8], base: u8) {
    let n = dest.len();
    assert!(n % COUNT == 0 && bytes.len() == n + n / COUNT);
    let (lo, encoded) = bytes.split_at(n);
    for ((values, lows), &packed) in dest
        .chunks_exact_mut(COUNT)
        .zip(lo.chunks_exact(COUNT))
        .zip(encoded)
    {
        for i in 0..COUNT {
            let offset = (packed >> (i * BITS as usize)) & ((1 << BITS) - 1);
            let code = u16::from_le_bytes([lows[i], base.wrapping_add(offset)]);
            values[i] = convert(code);
        }
    }
}

// QEMU has no QPU. Execute the actual ARM loop during the ordinary
// read-only audit, including the first/last valid lookup and canaries.
#[cfg(feature = "scale-words")]
pub(crate) fn check_words() -> bool {
    #[repr(align(4))]
    struct Planes([u8; 512]);
    let mut planes = Planes([0; 512]);
    let mut values = [0.0; 258];
    for block in 0..256 {
        for i in 0..256 {
            let code = ((block * 256 + i) as u16).wrapping_mul(0x71d9);
            planes.0[i] = code as u8;
            planes.0[i + 256] = (code >> 8) as u8;
        }
        fill(
            &mut values[1..257],
            &planes.0,
            super::pack::Plane { base: 0, bits: 8 },
        );
        for (i, v) in values[1..257].iter().enumerate() {
            let reference = convert(u16::from_le_bytes([planes.0[i], planes.0[i + 256]]));
            if v.to_bits() != reference.to_bits() {
                return false;
            }
        }
        if values[0].to_bits() != 0 || values[257].to_bits() != 0 {
            return false;
        }
    }
    true
}

#[cfg(test)]
mod tests {
    use super::*;
    #[cfg(feature = "scale-words")]
    #[test]
    fn grouped_loads_and_unaligned_fallback() {
        assert!(check_words());
        let bytes: Vec<u8> = (0..1025).map(|v| (v * 31 + 1) as u8).collect();
        for n in [0, 1, 31, 32, 63, 64, 96, 127, 256, 512] {
            for start in 0..=1 {
                let mut out = vec![0.0; n];
                let b = &bytes[start..][..2 * n];
                fill(&mut out, b, super::super::pack::Plane { base: 0, bits: 8 });
                for i in 0..n {
                    assert_eq!(
                        out[i].to_bits(),
                        convert(u16::from_le_bytes([b[i], b[n + i]])).to_bits()
                    );
                }
            }
        }
    }

    #[test]
    fn all_bfloat_values() {
        let mut planes = vec![0u8; 2 * 65536];
        let mut out = vec![0.; 65536];
        for i in 0..65536 {
            planes[i] = i as u8;
            planes[65536 + i] = (i >> 8) as u8;
        }
        fill(
            &mut out,
            &planes,
            super::super::pack::Plane { base: 0, bits: 8 },
        );
        let mut finite = 0;
        for (i, &v) in out.iter().enumerate() {
            let reference = from_bf(i as u16) / 7.;
            if reference.is_nan() {
                assert!(v.is_nan());
            } else {
                assert_eq!(v.to_bits(), reference.to_bits(), "{i:04x}");
                finite += usize::from(v.is_finite());
            }
        }
        assert_eq!(finite, 65280);
        println!(
            "PASS {finite} finite BF16 patterns, signed infinity and NaN class, lut={}",
            cfg!(feature = "scale-lut")
        );
    }
}
