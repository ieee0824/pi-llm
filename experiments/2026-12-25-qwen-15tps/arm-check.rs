//! Test on the same ARM1176 FPSCR as the firmware, without a board or model.
#![no_std]
#![no_main]
#![allow(dead_code)]

const CTX: usize = 4096;
const MODEL_CRC: u32 = 0xbe34_a60c;
const HEAD: usize = 64;
const REPEAT: usize = 7;
include!("../../ja/sarashina/src/activation.rs");
fn expand(x: u16) -> f32 {
    f32::from_bits((x as u32) << 16)
}
fn service() {}
#[cfg(gate_test)]
#[path = "gate-check.rs"]
mod gate_test;
#[path = "../../ja/sarashina/src/qwen/packed.rs"]
mod packed;
#[cfg(rail)]
mod rail;
#[path = "../../ja/sarashina/src/qwen/vector.rs"]
mod vector;

fn exit(status: u32) -> ! {
    let args = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456",in("r0") 0x20u32,in("r1") args.as_ptr(),options(noreturn))
    }
}
#[panic_handler]
fn panic(info: &core::panic::PanicInfo) -> ! {
    exit(info.location().map_or(1, |loc| 70 + (loc.line() % 170)))
}
fn fpscr() -> u32 {
    let value: u32;
    unsafe { core::arch::asm!("vmrs {},fpscr",out(reg)value,options(nostack)) };
    value & 0x07f70000
}
#[no_mangle]
pub extern "C" fn generate() -> ! {
    let mut values = [0.; 2 * 4864];
    const END: usize = 1 + 2 * packed::RECORD * 152;
    let mut buf = [0.; END + 1];
    let mut seed = 0x1234abcd_u32;
    let mode = fpscr();
    for scale in [1., 0.001, 15.375, 1e-6, 1e6, 0., -0.25] {
        for f in &mut values {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            *f = ((seed >> 8) as i32 - 8388608) as f32 * scale;
        }
        buf[0] = 1.25;
        buf[END] = -2.5;
        if packed::check_pack(&values, &mut buf[1..END]).is_err() {
            exit(3);
        }
        assert_eq!(mode, fpscr());
        assert_eq!(buf[0], 1.25);
        assert_eq!(buf[END], -2.5);
        let mut dst = [0.; 130];
        vector::sum_three(&mut dst[1..129], &values[..384]);
        for i in 0..128 {
            assert_eq!(dst[i + 1], (values[i] + values[i + 128]) + values[i + 256]);
        }
        assert!(dst[0] == 0. && dst[129] == 0.);
        assert_eq!(mode, fpscr());
    }
    #[cfg(rail)]
    rail::check();
    #[cfg(gate_test)]
    gate_test::check();
    exit(42)
}
