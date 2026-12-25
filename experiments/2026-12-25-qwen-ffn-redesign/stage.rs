//! Exercise the actual Matrix::apply path. Only HAL responses are synthetic.
#![no_std]
#![no_main]
#![allow(dead_code)]
#![deny(static_mut_refs)]
#[path = "../../build/qwen-ffn-redesign/dispatch/qwen/accel.rs"]
mod accel;
#[path = "../../ja/sarashina/src/checksum.rs"]
mod checksum;
#[path = "../../ja/sarashina/src/qwen/net.rs"]
mod net;
#[path = "../../ja/sarashina/src/qwen/sfm.rs"]
mod sfm;
#[path = "../../ja/sarashina/src/qwen/text.rs"]
mod text;
include!(concat!(env!("SARA_ASSETS"), "/index.rs"));
use net::{D, F};
const MAIN: usize = 768;
const TAIL: usize = D - MAIN;
const SLOTS: u32 = if cfg!(feature = "qwen-row192") { 1 } else { 4 };
#[repr(align(64))]
struct Memory([u8; D * F * 5 / 8]);
static WEIGHTS: Memory = Memory([0; D * F * 5 / 8]);
static INPUT: [f32; 16 * F] = [1.; 16 * F];
static mut STAGE: u32 = 0;
static mut PENDING: bool = false;
static mut READY: bool = false;
static mut PREP: u32 = 0;
static mut CANCEL: u32 = 0;
static mut FAULT: u32 = 0;
static mut WIDTH: usize = 0;

fn service() {}
mod usb {
    pub fn cancelled() -> bool {
        unsafe { super::CANCEL == super::STAGE }
    }
}
fn slot() -> *mut f32 {
    0x09000000usize as *mut f32
}
unsafe fn range() -> (usize, usize) {
    if (STAGE == 1) == (WIDTH <= 2) {
        (MAIN, TAIL)
    } else {
        (0, MAIN)
    }
}
#[no_mangle]
unsafe extern "C" fn hal_q_submit_direct(
    h: *const u8,
    t: *const u8,
    b: u32,
    scales: *const f32,
    x: *const f32,
    m: u32,
    k: u32,
    group: u32,
    n: u32,
    stride: u32,
    jobs: *const u32,
) -> u32 {
    assert!(!PENDING && !READY && STAGE < 2);
    STAGE += 1;
    let (offset, len) = range();
    assert_eq!(h, WEIGHTS.0.as_ptr().add(offset * F * 5 / 8));
    assert!(t == h && scales.cast::<u8>() == h && b as usize == len * F / 2);
    assert!(
        x == INPUT.as_ptr()
            && m as usize == len
            && k as usize == F
            && group == 32
            && n as usize == WIDTH
            && stride == k
    );
    let j = core::slice::from_raw_parts(jobs, 15);
    let count = if offset == 0 { 12 } else { 8 };
    assert_eq!(j[0] as usize, count);
    assert!(j[1..=count]
        .iter()
        .all(|v| *v as usize == len / (16 * count)));
    assert!(j[13] == (STAGE == 2) as u32 && j[14] == if offset == 0 { SLOTS } else { 0 });
    assert!(PREP == u32::from(WIDTH <= 2 && STAGE == 2));
    if FAULT == 30 + STAGE {
        return 12;
    }
    PENDING = true;
    slot().write_bytes(0xff, WIDTH * len);
    0
}
#[cfg(feature = "qwen-row-spill")]
#[no_mangle]
unsafe extern "C" fn hal_q_spill(codes: *const u8, x: *const f32) -> u32 {
    assert!(!PENDING && !READY && STAGE == 0 && WIDTH == 2);
    assert!(codes == WEIGHTS.0.as_ptr().add(MAIN * F * 5 / 8) && x == INPUT.as_ptr());
    STAGE += 1;
    if FAULT == 31 {
        return 12;
    }
    PENDING = true;
    slot().write_bytes(0xff, 14336);
    0
}
#[no_mangle]
unsafe extern "C" fn hal_q_stage_down(x: *const f32, n: u32) {
    assert!(PENDING && !READY && PREP == 0 && STAGE == 1 && WIDTH <= 2);
    assert!(x == INPUT.as_ptr() && n as usize == WIDTH);
    PREP += 1;
}
#[no_mangle]
unsafe extern "C" fn hal_q_wait() -> u32 {
    assert!(PENDING && !READY && PREP == u32::from(WIDTH <= 2));
    PENDING = false;
    if FAULT == 10 + STAGE {
        return 10;
    }
    let (start, len) = range();
    for i in 0..WIDTH {
        for r in 0..len {
            slot().add(i * len + r).write((i * D + start + r) as f32);
        }
    }
    #[cfg(feature = "qwen-row-spill")]
    if STAGE == 1 && WIDTH == 2 {
        let x = slot().add(2048);
        x.write_bytes(0, 48 * 256);
        if FAULT == 42 {
            x.add(48 * 256 - 1).write(f32::NAN);
        }
    }
    if FAULT == STAGE {
        slot().add(WIDTH * len - 1).write(f32::NAN)
    }
    READY = true;
    0
}
#[no_mangle]
unsafe extern "C" fn hal_q_output(n: u32) -> *const f32 {
    let size = if cfg!(feature = "qwen-row-spill") && STAGE == 1 && WIDTH == 2 {
        14336
    } else {
        WIDTH * range().1
    };
    assert!(READY && !PENDING && n as usize == size);
    READY = false;
    if FAULT == 20 + STAGE {
        return core::ptr::null();
    }
    slot()
}
fn run(n: usize, cancel: u32, fault: u32) {
    let mut w = &WEIGHTS.0[..];
    let down = accel::Matrix::read(&mut w, D, F);
    assert!(w.is_empty());
    let mut y = [-2.; 16 * D + 2];
    unsafe {
        WIDTH = n;
        STAGE = 0;
        PREP = 0;
        CANCEL = cancel;
        FAULT = fault;
    }
    accel::test_device(true);
    accel::begin(b'Y').unwrap();
    down.apply(&INPUT[..n * F], &mut y[1..=n * D]);
    assert!(y[0] == -2. && y[n * D + 1] == -2.);
    let error = match fault {
        0 => 0,
        1 | 2 | 42 => 14,
        11 | 12 => 10,
        21 | 22 => 13,
        31 | 32 => 12,
        _ => unreachable!(),
    };
    assert_eq!(accel::test_device(false), error);
    unsafe {
        assert!(!PENDING && !READY);
        assert!(STAGE == if fault > 0 { fault % 10 } else { cancel.min(2) });
        assert!(PREP == u32::from(n <= 2 && cancel > 0 && fault != 31));
    }
    if fault == 0 {
        for (i, v) in y[1..=n * D].iter().enumerate() {
            let completed = cancel >= 2 || (cancel == 1 && ((i % D >= MAIN) == (n <= 2)));
            assert_eq!(*v, if completed { i as f32 } else { -2. });
        }
    }
}
fn exit(status: u32) -> ! {
    let args = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456",in("r0") 0x20u32,in("r1") args.as_ptr(),options(noreturn))
    }
}
#[panic_handler]
fn panic(info: &core::panic::PanicInfo) -> ! {
    exit(info.location().map_or(253, |p| p.line()))
}
#[no_mangle]
pub extern "C" fn generate() -> ! {
    for n in 1..=16 {
        for cancel in [0, 1, 3] {
            run(n, cancel, 0)
        }
        for fault in [1, 2, 11, 12, 21, 22, 31, 32] {
            run(n, 3, fault)
        }
    }
    #[cfg(feature = "qwen-row-spill")]
    run(2, 3, 42);
    exit(254)
}
