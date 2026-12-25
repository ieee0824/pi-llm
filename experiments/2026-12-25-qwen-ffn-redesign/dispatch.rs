//! The QPU code pointer is captured after production submit/prepare.
#![no_std]
#![no_main]
#![allow(dead_code)]
#[path = "../../ja/sarashina/src/qwen/center.rs"]
mod center;
#[cfg(feature = "qwen-row-spill")]
core::arch::global_asm!(
    include_str!("../../ja/sarashina/src/qwen/spill.S"),
    options(raw)
);
extern "C" {
    fn test_dispatch() -> u32;
}
fn exit(status: u32) -> ! {
    let args = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456",in("r0") 0x20u32,in("r1") args.as_ptr(),options(noreturn))
    }
}
#[panic_handler]
fn panic(_: &core::panic::PanicInfo) -> ! {
    exit(253)
}
#[no_mangle]
pub extern "C" fn generate() -> ! {
    let status = unsafe { test_dispatch() };
    exit(if status == 0 { 250 } else { status })
}
