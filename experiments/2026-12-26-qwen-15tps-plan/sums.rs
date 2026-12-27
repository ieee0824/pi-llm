//! Run the actual VFP11 arithmetic paths in isolation.
#![no_std]
#![no_main]
mod rows;
fn exit(status: u32) -> ! {
    let args = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456",in("r0")0x20u32,in("r1")args.as_ptr(),options(noreturn))
    }
}
#[panic_handler]
fn panic(p: &core::panic::PanicInfo) -> ! {
    exit(p.location().map_or(252, |l| l.line() % 249))
}
fn mode() -> u32 {
    let bits: u32;
    unsafe { core::arch::asm!("vmrs {},fpscr",out(reg)bits) };
    bits & 0x07ff0000
}
#[inline(never)]
fn serial(row: &[f32]) -> f64 {
    row.iter().fold(0.0f64, |s, &v| s + (v as f64) * (v as f64))
}
#[no_mangle]
pub extern "C" fn generate() -> ! {
    const D: usize = 896;
    let mut state = 0x13579bdfu32;
    assert_eq!(mode(), 0x03000000);
    for trial in 0..128 {
        let mut data = [0.0f32; 2 * D + 8];
        for (j, x) in data.iter_mut().enumerate() {
            state = state.wrapping_mul(1664525).wrapping_add(1013904223);
            *x = f32::from_bits(match trial {
                0 => 0,
                1 => {
                    if j % 2 == 0 {
                        0
                    } else {
                        0x80000000
                    }
                }
                2 => [
                    0x7f7fffffu32,
                    1,
                    0x80800000,
                    0,
                    0x807fffff,
                    0x80000000,
                    0xff7fffff,
                ][j % 7],
                3..=7 => (state & 0x807fffff) | (((j * trial % 254 + 1) as u32) << 23),
                _ => (state & 0x807fffff) | ((122 + (state >> 28)) << 23),
            });
        }
        let prior = data.map(f32::to_bits);
        let n = match trial {
            4 => 8,
            5 => 16,
            6 => 32,
            7 => 888,
            _ => D,
        };
        let offset = trial % 8;
        let a = &data[offset..offset + n];
        let b = &data[offset + D..offset + D + n];
        let expected = [serial(a), serial(b)].map(f64::to_bits);
        assert_eq!(
            [rows::squares(a), rows::squares(b)].map(f64::to_bits),
            expected
        );
        assert_eq!(
            [rows::squares_impl::<true>(a), rows::squares_impl::<true>(b)].map(f64::to_bits),
            expected
        );
        assert_eq!(rows::square_pair::<false>(a, b).map(f64::to_bits), expected);
        assert_eq!(rows::square_pair::<true>(a, b).map(f64::to_bits), expected);
        assert_eq!(
            rows::square_pair::<true>(b, a).map(f64::to_bits),
            [expected[1], expected[0]]
        );
        assert_eq!(mode(), 0x03000000);
        assert_eq!(prior, data.map(f32::to_bits));
    }
    exit(250)
}
