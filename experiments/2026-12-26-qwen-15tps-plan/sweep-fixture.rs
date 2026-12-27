//! Real uniform construction and independent checksum verification, ARM1176.
#![no_std]
#![no_main]
#![deny(static_mut_refs)]
#[path = "sweep.rs"]
mod sweep;
struct Jobs;
fn service() {}
static mut SRC: [u32; 645120] = [0; 645120];
static mut DATA: [u32; 9216] = [0; 9216];
static mut EXPECT: usize = 0;
static mut CORRUPT: bool = false;
extern "C" {
    fn sweep_begin(p: u32);
    fn sweep_dest(i: u32) -> u32;
    fn sweep_fixture(i: u32) -> *const u32;
    fn hal_q_sweep(p: *const u8, step: u32) -> u32;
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
    if n == 192 {
        for i in 0..12 {
            let w = sweep_fixture(i);
            assert!(!w.is_null() && w.read() == sweep_dest(i));
            let addr = w.add(1).read();
            let step = w.add(2).read();
            assert_eq!(addr >> 30, 2);
            assert_eq!(step, EXPECT as u32 * 64);
            let start = ((addr & 0x3fffffff) - (core::ptr::addr_of!(SRC) as u32)) as usize / 4;
            for j in 0..16 {
                let mut word = 0;
                for k in 0..3360 {
                    word ^= SRC[start + j + k * 16 * EXPECT];
                }
                DATA[16 * i as usize + j] = word;
            }
        }
        if CORRUPT {
            DATA[191] ^= 1;
        }
    } else {
        assert!(n == 4608 || n == 9216);
        for i in 0..n as usize {
            DATA[i] = 0;
        }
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
#[no_mangle]
pub extern "C" fn generate() -> ! {
    unsafe {
        let p = core::ptr::addr_of!(SRC).cast::<u8>();
        sweep_begin(p as u32);
        let mut a = 7u32;
        for j in 0..645120 {
            a = a.wrapping_mul(1664525).wrapping_add(1013904223);
            SRC[j] = a;
        }
        for j in [0, 5, 9, 13, u32::MAX] {
            assert_eq!(hal_q_sweep(p, j), 12);
        }
        assert_eq!(hal_q_sweep(p.add(4), 12), 12);
        sweep::reset(true);
        for n in [1, 2] {
            for (i, step) in [0, 12, 4, 1, 0, 6, 3, 2].into_iter().enumerate() {
                CORRUPT = n == 2 && i == 7;
                EXPECT = step;
                let r = sweep::measure(n, p, p.cast(), p.cast(), &Jobs).unwrap();
                if step == 0 {
                    let index = r.unwrap();
                    assert_eq!(index, (n - 1) * 8 + i);
                    if n == 2 && i == 4 {
                        DATA[9215] = 0x7fc00000;
                    }
                    sweep::compare(index, n, core::ptr::addr_of!(DATA).cast::<f32>());
                } else {
                    assert_eq!(r, None);
                }
            }
        }
        for (i, row) in sweep::take().into_iter().enumerate() {
            let checked = if i % 4 == 0 {
                4608 * (1 + i / 8) as u64
            } else {
                192
            };
            assert_eq!(
                row,
                [
                    1,
                    10,
                    11,
                    1,
                    2,
                    3,
                    4,
                    5,
                    6,
                    10,
                    12,
                    checked,
                    (i == 12 || i == 15) as u64
                ]
            );
        }
        exit(250)
    }
}
