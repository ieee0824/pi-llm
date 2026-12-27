//! No USB or QPU is used by this ARM-only image.
#![no_std]
#![no_main]
#![allow(dead_code)]
#![deny(static_mut_refs)]
#[path = "src/qwen/accel.rs"]
mod accel;
#[path = "src/checksum.rs"]
mod checksum;
#[path = "src/qwen/net.rs"]
mod net;
#[path = "src/qwen/sfm.rs"]
mod sfm;
#[path = "src/qwen/text.rs"]
mod text;
include!(concat!(env!("SARA_ASSETS"), "/index.rs"));
fn service() {}
mod usb {
    pub fn cancelled() -> bool {
        false
    }
}
fn exit(status: u32) -> ! {
    let data = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456",in("r0")0x20u32,in("r1")data.as_ptr(),options(noreturn))
    }
}
#[panic_handler]
fn panic(e: &core::panic::PanicInfo) -> ! {
    exit(e.location().map_or(1, |l| l.line() % 251 + 1))
}
