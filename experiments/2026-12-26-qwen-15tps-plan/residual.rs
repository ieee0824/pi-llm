//! ARM-only residual test. bank.sh stages an accel module whose only extra
//! function resets the device flags for this isolated QEMU fixture.
#![no_std]
#![no_main]
#![allow(dead_code)]
#![deny(static_mut_refs)]
mod accel;
#[path = "../../../ja/sarashina/src/checksum.rs"]
mod checksum;
#[path = "../../../ja/sarashina/src/qwen/net.rs"]
mod net;
#[path = "../../../ja/sarashina/src/qwen/sfm.rs"]
mod sfm;
#[path = "../../../ja/sarashina/src/qwen/text.rs"]
mod text;
include!(concat!(env!("SARA_ASSETS"), "/index.rs"));
use net::{D, F};
#[repr(align(64))]
struct Memory([u8; F * D * 5 / 8]);
static WEIGHTS: Memory = Memory([0; F * D * 5 / 8]);

// Each stage is written only by hal_q_wait. Check the original layout,
// order, and exact input across the two submissions.
struct Device {
    stage: usize,
    n: usize,
    k: usize,
    src: *const f32,
    fault: usize,
    cancel: usize,
    pending: bool,
    done: bool,
    packed: bool,
}
static mut HW: Device = Device {
    stage: 0,
    n: 0,
    k: 0,
    src: core::ptr::null(),
    fault: 0,
    cancel: 0,
    pending: false,
    done: false,
    packed: false,
};
fn service() {}
mod usb {
    pub fn cancelled() -> bool {
        unsafe { super::HW.cancel == super::HW.stage }
    }
}
unsafe fn output() -> *mut f32 {
    0x0a000000usize as *mut f32
}
unsafe fn range(stage: usize) -> (usize, usize) {
    if (HW.k == F) == (stage == 1) {
        (768, 128)
    } else {
        (0, 768)
    }
}
#[no_mangle]
unsafe extern "C" fn hal_q_submit_direct(
    p: *const u8,
    other: *const u8,
    bytes: u32,
    scales: *const f32,
    x: *const f32,
    rows: u32,
    k: u32,
    group: u32,
    n: u32,
    stride: u32,
    jobs: *const u32,
) -> u32 {
    assert!(!HW.pending && !HW.done && HW.stage < 2);
    HW.stage += 1;
    let (r, m) = range(HW.stage);
    let workers = 12.min(m / 16);
    let desc = core::slice::from_raw_parts(jobs, 15);
    assert!(HW.k == k as usize && HW.n == n as usize && group == 32 && stride == k);
    assert!(HW.src == x && p == other && scales.cast::<u8>() == p);
    assert!(
        p == WEIGHTS.0.as_ptr().add(r * HW.k * 5 / 8)
            && bytes as usize == m * HW.k / 2
            && m == rows as usize
    );
    assert!(
        desc[0] == workers as u32
            && desc[1..=workers]
                .iter()
                .all(|&b| b as usize == m / 16 / workers)
    );
    let direct = cfg!(feature = "qwen-direct-o") && HW.k == D && HW.n == 2;
    #[cfg(feature = "qwen-ping")]
    assert_eq!(*jobs.add(15), 0);
    #[cfg(feature = "qwen-direct-o")]
    assert_eq!(*jobs.add(16), direct as u32);
    assert_eq!(desc[13] as usize, if direct { 0 } else { HW.stage - 1 });
    assert_eq!(desc[14], if m == 768 { 4 } else { 0 });
    if HW.k == F && HW.stage == 2 {
        assert!(HW.packed);
    }
    if HW.fault == HW.stage + 30 {
        return 12;
    }
    output().write_bytes(0xff, 2 * D);
    HW.pending = true;
    0
}
#[no_mangle]
unsafe extern "C" fn hal_q_stage_down(x: *const f32, n: u32) {
    assert!(
        HW.stage == 1 && HW.k == F && HW.pending && !HW.packed && x == HW.src && n as usize == HW.n
    );
    HW.packed = true;
}
#[no_mangle]
unsafe extern "C" fn hal_q_wait() -> u32 {
    assert!(HW.pending && !HW.done);
    HW.pending = false;
    if HW.fault == HW.stage + 10 {
        return 10;
    }
    let (r, m) = range(HW.stage);
    for i in 0..HW.n {
        core::ptr::copy_nonoverlapping(HW.src.add(i * HW.k + r), output().add(i * m), m);
    }
    if HW.fault == HW.stage {
        *output().add(m * HW.n - 1) = f32::NEG_INFINITY;
    }
    HW.done = true;
    0
}
#[no_mangle]
unsafe extern "C" fn hal_q_output(len: u32) -> *const f32 {
    let rows = if cfg!(feature = "qwen-prefix") && HW.k == F {
        D
    } else {
        range(HW.stage).1
    };
    assert!(!HW.pending && HW.done && len as usize == HW.n * rows);
    HW.done = false;
    if HW.fault == HW.stage + 20 {
        return core::ptr::null();
    }
    output()
}
fn fpscr() -> u32 {
    let v;
    unsafe { core::arch::asm!("vmrs {},fpscr",out(reg)v) };
    v
}
// For solo and prefix the two main panels come first, then both tails.
// Model the completed DMA image, validating the published pointer and size.
#[cfg(feature = "qwen-prefix")]
unsafe fn finished_down(p: *const u8, x: *const f32, n: usize, fed: bool) -> u32 {
    assert!(HW.stage == 0 && !HW.pending && !HW.done);
    assert!(p == WEIGHTS.0.as_ptr() && x == HW.src && HW.k == F && n == HW.n && HW.packed == fed);
    HW.stage = 1;
    if HW.fault == 11 {
        return 11;
    }
    let dst = output();
    for i in 0..n {
        core::ptr::copy_nonoverlapping(x.add(i * F), dst.add(i * 768), 768);
        core::ptr::copy_nonoverlapping(x.add(i * F + 768), dst.add(n * 768 + i * 128), 128);
    }
    let fault = HW.fault;
    if (1..=4).contains(&fault) {
        let off = [0, n * 768 - 1, n * 768, n * D - 1][fault - 1];
        *dst.add(off) = f32::INFINITY;
    }
    HW.done = true;
    0
}
#[cfg(feature = "qwen-prefix")]
#[no_mangle]
unsafe extern "C" fn hal_q_solo_down(p: *const u8, x: *const f32) -> u32 {
    finished_down(p, x, 1, false)
}
#[cfg(feature = "qwen-prefix")]
#[no_mangle]
unsafe extern "C" fn hal_q_chain_down(p: *const u8, x: *const f32) -> u32 {
    finished_down(p, x, 2, false)
}
#[cfg(feature = "qwen-prefix")]
#[no_mangle]
unsafe extern "C" fn hal_q_prefix_fed(p: *const u8, x: *const f32) -> u32 {
    finished_down(p, x, 2, true)
}

#[cfg(feature = "qwen-prefix")]
fn down_case(n: usize, t: usize, fed: bool, add: bool, fault: usize, cancel: usize) {
    accel::reset_test_gpu();
    let raw =
        unsafe { core::slice::from_raw_parts(0x08000000 as *const f32, 24 * 2 * (2 * D + F)) };
    let from = t * 2 * (2 * D + F);
    let x = &raw[from..from + n * F];
    let m = accel::Matrix::read(&mut &WEIGHTS.0[..], D, F);
    let mut out = [-7.75f32; 2 * D + 2];
    out[1..][..n * D].copy_from_slice(&raw[from + 2 * F..][..n * D]);
    let mut want = out;
    for i in 0..n {
        let src = &x[i * F..][..D];
        let dst = &mut want[1 + i * D..][..D];
        if add {
            net::combine::<false>(dst, src)
        } else {
            dst.copy_from_slice(src)
        }
    }
    unsafe {
        HW = Device {
            stage: 0,
            n,
            k: F,
            src: x.as_ptr(),
            fault,
            cancel,
            pending: false,
            done: false,
            packed: fed,
        };
    }
    let before = fpscr();
    if add {
        assert!(m.add_projection(x, &mut out[1..][..n * D], fed));
    } else {
        accel::check_copy(m, x, &mut out[1..][..n * D], fed);
    }
    assert_eq!(before, fpscr());
    assert_eq!(accel::failed(), fault != 0);
    assert!(out[0] == -7.75 && out[1 + n * D..].iter().all(|v| *v == -7.75));
    unsafe {
        assert!(!HW.done && !HW.pending && HW.stage == (cancel != 0) as usize);
    }
    if fault == 0 && cancel != 0 {
        assert!(out
            .iter()
            .zip(want)
            .all(|(a, b)| a.to_bits() == b.to_bits()));
    }
}
fn run(k: usize, n: usize, t: usize, fault: usize, cancel: usize) {
    accel::reset_test_gpu();
    let direct = cfg!(feature = "qwen-direct-o") && k == D && n == 2;
    let enabled = if k == D {
        direct || cfg!(feature = "qwen-add-o")
    } else {
        cfg!(feature = "qwen-add-down")
    };
    let m = accel::Matrix::read(&mut &WEIGHTS.0[..], D, k);
    let raw =
        unsafe { core::slice::from_raw_parts(0x08000000 as *const f32, 24 * 2 * (2 * D + F)) };
    let from = t * 2 * (2 * D + F);
    let x = &raw[from..from + n * k];
    let mut out = [1.25f32; 2 * D + 2];
    for j in 0..n * D {
        out[j + 1] = raw[from + 2 * F + j];
    }
    let mut want = out;
    for i in 0..n {
        if direct && !cfg!(feature = "qwen-add-o") {
            want[1 + i * D..][..D].copy_from_slice(&x[i * k..][..D]);
        } else {
            net::combine::<false>(&mut want[1 + i * D..][..D], &x[i * k..][..D]);
        }
    }
    unsafe {
        HW = Device {
            stage: 0,
            n,
            k,
            src: x.as_ptr(),
            fault,
            cancel,
            pending: false,
            done: false,
            packed: false,
        };
    }
    let before = fpscr();
    if direct {
        #[cfg(feature = "qwen-direct-o")]
        m.direct_o(x, &mut out[1..][..n * D]);
    } else {
        assert_eq!(m.add_projection(x, &mut out[1..][..n * D], false), enabled);
    }
    assert_eq!(before, fpscr());
    assert!(out[0] == 1.25 && out[1 + n * D] == 1.25);
    unsafe {
        let expected = if !enabled {
            0
        } else if fault != 0 {
            fault % 10
        } else {
            cancel.min(2)
        };
        assert!(!HW.pending && !HW.done && HW.stage == expected);
    }
    assert_eq!(accel::failed(), enabled && fault != 0);
    if enabled && fault == 0 && cancel == 3 {
        for i in 0..n * D {
            assert_eq!(out[i + 1].to_bits(), want[i + 1].to_bits());
        }
    }
}
fn checked_blocks() {
    unsafe extern "C" {
        fn qw_add_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
    }
    let mut src = [0f32; D + 16];
    let mut dst = [0f32; D + 16];
    for n in (8..=D).step_by(8) {
        let begin = 1 + (n / 8) % 8;
        let end = begin + n;
        dst.fill(3.);
        src.fill(-0.625);
        let before = fpscr();
        assert_eq!(
            unsafe { qw_add_checked(src[begin..].as_ptr(), dst[begin..].as_mut_ptr(), n) },
            0
        );
        assert_eq!(fpscr(), before);
        for (i, v) in dst.iter().enumerate() {
            assert_eq!(*v, if (begin..end).contains(&i) { 2.375 } else { 3. });
        }
    }
    for bad in [f32::INFINITY, f32::NEG_INFINITY, f32::NAN] {
        for i in 0..64 {
            src.fill(-0.625);
            src[i] = bad;
            dst.fill(3.);
            let before = fpscr();
            let first = i / 8 * 8;
            assert_eq!(
                unsafe { qw_add_checked(src.as_ptr(), dst.as_mut_ptr(), 64) },
                64 - first
            );
            assert_eq!(fpscr(), before);
            assert!(dst[..first].iter().all(|&v| v == 2.375));
            assert!(dst[first..].iter().all(|&v| v == 3.));
        }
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
#[no_mangle]
pub extern "C" fn generate() -> ! {
    checked_blocks();
    for k in [D, F] {
        for n in [1, 2] {
            #[cfg(feature = "qwen-prefix")]
            if k == F {
                for fed in [false, true] {
                    if n == 1 && fed {
                        continue;
                    }
                    for t in 0..24 {
                        for add in [false, true] {
                            down_case(n, t, fed, add, 0, 3);
                        }
                    }
                    for fault in [1, 2, 3, 4, 11, 21] {
                        down_case(n, 0, fed, true, fault, 3);
                    }
                    down_case(n, 0, fed, true, 0, 0);
                }
                continue;
            }
            for t in 0..24 {
                run(k, n, t, 0, 3)
            }
            for fault in [1, 2, 11, 12, 21, 22, 31, 32] {
                run(k, n, 0, fault, 3)
            }
            for cancel in [0, 1] {
                run(k, n, 0, 0, cancel)
            }
        }
    }
    exit(253)
}
