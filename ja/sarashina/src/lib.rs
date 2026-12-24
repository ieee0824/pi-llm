#![cfg_attr(target_os = "none", no_std)]
#![cfg_attr(not(target_os = "none"), allow(dead_code))]
#[cfg(all(target_os = "none", feature = "qpu", not(feature = "qwen")))]
mod accel;
#[cfg(feature = "qwen")]
#[path = "qwen/accel.rs"]
mod accel;
mod checksum;
#[cfg(feature = "collect")]
mod collect;
#[cfg(not(feature = "qwen"))]
mod matmul;
#[cfg_attr(feature = "qwen", path = "qwen/net.rs")]
mod net;
#[cfg(any(feature = "prefix-cache", feature = "qwen"))]
mod prefix;
#[cfg_attr(feature = "qwen", path = "qwen/sfm.rs")]
mod sfm;
#[cfg_attr(feature = "qwen", path = "qwen/text.rs")]
mod text;

#[cfg(not(feature = "qwen"))]
const D: usize = 1280;
#[cfg(not(feature = "qwen"))]
const F: usize = 4480;
#[cfg(not(feature = "qwen"))]
const VOCAB: usize = 102400;
#[cfg(not(feature = "qwen"))]
const EMB_FRAMES: usize = VOCAB / 4096;
#[cfg(not(feature = "qwen"))]
use sfm::Frame;
include!(concat!(env!("SARA_ASSETS"), "/index.rs"));

#[cfg(target_os = "none")]
mod uart;

#[cfg(all(target_os = "none", feature = "usb"))]
mod card;
#[cfg(all(target_os = "none", not(any(feature = "usb", feature = "kv-eval"))))]
mod console;
#[cfg(any(test, all(target_os = "none", feature = "usb")))]
mod sd_extent;
#[cfg(all(target_os = "none", feature = "usb"))]
mod usb;

#[inline]
fn service() {
    #[cfg(all(target_os = "none", feature = "usb"))]
    usb::service();
}

#[cfg(target_os = "none")]
#[panic_handler]
fn panic(info: &core::panic::PanicInfo) -> ! {
    uart::log(format_args!("ERROR {}\n", info.message()));
    #[cfg(feature = "usb")]
    usb::halt("panic");
    #[cfg(not(feature = "usb"))]
    loop {
        core::hint::spin_loop()
    }
}

#[cfg(target_os = "none")]
#[no_mangle]
pub extern "C" fn generate() -> ! {
    extern "C" {
        fn cache_on();
    }
    #[cfg(feature = "usb")]
    usb::prepare();
    unsafe { cache_on() }
    uart::init();
    #[cfg(feature = "usb")]
    usb::run();
    #[cfg(all(not(feature = "usb"), feature = "kv-eval"))]
    net::kv_eval::run();
    #[cfg(not(any(feature = "usb", feature = "kv-eval")))]
    console::run()
}
