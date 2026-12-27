//! ARM1176 fixture. No real QPU; synthetic values identify every stripe.
#![no_std]
#![no_main]
#![deny(static_mut_refs)]
#[path = "mirror.rs"]
mod mirror;
struct Jobs;
static mut DATA: [f32; 9216] = [0.; 9216];
static mut BATCH: usize = 0;
static mut CORRUPT: bool = false;
extern "C" {
    fn check_lanes(i: u32) -> u32;
    fn hal_q_mirror(p: *const u32) -> u32;
}
fn hal_q_count_start() {}
fn hal_q_wait() -> u32 {
    0
}
fn hal_q_max_us() -> u32 {
    11
}
fn hal_q_min_us() -> u32 {
    10
}
unsafe fn hal_q_count_stop(c: *mut u32) -> u32 {
    for j in 0..15 {
        c.add(j).write(1 + j as u32);
    }
    1
}
unsafe fn hal_q_output(n: u32) -> *const f32 {
    assert_eq!(BATCH * 4608, n as usize);
    if CORRUPT {
        DATA[9215] = f32::NAN;
    }
    core::ptr::addr_of!(DATA).cast::<f32>()
}
unsafe fn hal_q_submit_direct(
    p: *const u8,
    q: *const u8,
    bytes: u32,
    _s: *const f32,
    _x: *const f32,
    m: u32,
    k: u32,
    group: u32,
    n: u32,
    stride: u32,
    _jobs: *const Jobs,
) -> u32 {
    assert!(
        p == q
            && bytes == 4608 * 896 / 2
            && m == 4608
            && k == 896
            && group == 32
            && stride == 896
            && (1..=2).contains(&n)
    );
    BATCH = n as usize;
    for i in 0..12u32 {
        let from = check_lanes(i);
        assert!(from < 12);
        for b in 0..n * 24 {
            for j in 0..16 {
                DATA[(192 * b + i * 16 + j) as usize] = (1 + b * 192 + from * 16 + j) as f32;
            }
        }
    }
    0
}
fn exit(status: u32) -> ! {
    let args = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456",in("r0")0x20u32,in("r1") args.as_ptr(),options(noreturn))
    }
}
#[panic_handler]
fn panic(p: &core::panic::PanicInfo) -> ! {
    exit(p.location().map_or(252, |l| l.line() % 249))
}
static mut ORIG: [f32; 9216] = [0.; 9216];
#[no_mangle]
pub extern "C" fn generate() -> ! {
    unsafe {
        let p = core::ptr::addr_of!(ORIG).cast::<f32>();
        let probe = |n| mirror::measure(n, p.cast(), p, p, &Jobs).unwrap();
        assert_eq!(hal_q_mirror([12; 12].as_ptr()), 1);
        mirror::reset(false);
        assert_eq!(probe(1), None);
        mirror::reset(true);
        assert_eq!(probe(0), None);
        assert_eq!(probe(3), None);
        for i in 0..9216 {
            ORIG[i] = (i + 1) as f32;
        }
        for k in 0..16 {
            for n in [1, 2] {
                for layer in 0..24 {
                    CORRUPT = k == 0 && n == 2 && layer == 1;
                    let index = probe(n).unwrap();
                    assert_eq!(index, (n - 1) * 8 + (k + layer) % 8);
                    // Overwriting the original result bank must never
                    // affect the snapshot retained for comparison.
                    DATA[0] = f32::NAN;
                    mirror::compare(index, n, p);
                }
            }
        }
        assert_eq!(probe(1), None);
        assert_eq!(probe(2), None);
        for (i, x) in mirror::take().iter().enumerate() {
            assert_eq!(
                *x,
                [
                    48,
                    480,
                    528,
                    48,
                    96,
                    144,
                    192,
                    240,
                    288,
                    480,
                    576,
                    48 * 4608 * (1 + i / 8) as u64,
                    (i == 9) as u64
                ]
            );
        }
        exit(250)
    }
}
