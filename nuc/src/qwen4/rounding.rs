//! Optional host libm rounding compatibility, independent of the model.
//! A directory indexes groups of 32768 consecutive f32 bit patterns.
//! Each entry is (low 15 key bits, one ULP direction), stored little-endian.
pub const BEGIN: u32 = 0x32000000; // 2^-27
pub const END: u32 = 0x42d20000; // 105.0
pub const WIDTH: u32 = 1 << 15;
pub const GROUPS: usize = ((END - BEGIN) / WIDTH) as usize;
pub const HEADER: usize = (4 * GROUPS + 1) * 4;

#[inline]
fn offset(data: &[u8], i: usize) -> usize {
    let p = 4 * i;
    u32::from_le_bytes(data[p..p + 4].try_into().unwrap()) as usize
}

#[inline]
fn entry(data: &[u8], i: usize) -> u16 {
    let p = HEADER + 2 * i;
    u16::from_le_bytes([data[p], data[p + 1]])
}

#[inline]
pub fn apply(data: &[u8], function: usize, x: f32, value: f32) -> f32 {
    let mag = x.abs().to_bits();
    if data.is_empty() || !(BEGIN..END).contains(&mag) {
        return value;
    }
    let group =
        (function * 2 + (x.to_bits() >> 31) as usize) * GROUPS + ((mag - BEGIN) >> 15) as usize;
    let key = (mag << 1) as u16;
    let mut lo = offset(data, group);
    let mut hi = offset(data, group + 1);
    while lo < hi {
        let mid = (lo + hi) / 2;
        let tag = entry(data, mid);
        match (tag & !1).cmp(&key) {
            core::cmp::Ordering::Equal => {
                let dir = if tag & 1 == 1 { 1 } else { -1 };
                return f32::from_bits(value.to_bits().wrapping_add_signed(dir));
            }
            core::cmp::Ordering::Less => lo = mid + 1,
            core::cmp::Ordering::Greater => hi = mid,
        }
    }
    value
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::vec;

    #[test]
    fn empty_profile_and_outside_interval_use_the_portable_result() {
        assert_eq!(apply(&[], 0, -1.0, 2.0), 2.0);
        for x in [
            0.0,
            -0.0,
            f32::from_bits(BEGIN - 1),
            f32::from_bits(END),
            -106.0,
            f32::NAN,
        ] {
            assert_eq!(apply(&[0], 0, x, 1.0), 1.0);
        }
    }

    #[test]
    fn packed_keys_cover_both_ends_of_signed_groups() {
        let mut profile = vec![0; HEADER];
        let mut n = 0;
        for g in 0..4 * GROUPS {
            profile[g * 4..g * 4 + 4].copy_from_slice(&(n as u32).to_le_bytes());
            if g % GROUPS == 0 || g % GROUPS == GROUPS - 1 {
                for tag in [1u16, 16, u16::MAX] {
                    profile.extend_from_slice(&tag.to_le_bytes());
                    n += 1;
                }
            }
        }
        profile[HEADER - 4..HEADER].copy_from_slice(&(n as u32).to_le_bytes());
        for f in [0, 1] {
            for s in [0u32, 1 << 31] {
                for base in [BEGIN, END - WIDTH] {
                    for (i, delta) in [(0, 1i32), (1, 0), (8, -1), (9, 0), (WIDTH - 1, 1)] {
                        let x = f32::from_bits(s | (base + i));
                        assert_eq!(
                            apply(&profile, f, x, 1.0).to_bits(),
                            1.0f32.to_bits().wrapping_add_signed(delta)
                        );
                    }
                }
                assert_eq!(
                    apply(&profile, f, f32::from_bits(s | (BEGIN + WIDTH)), 1.0),
                    1.0
                );
            }
        }
    }
}
