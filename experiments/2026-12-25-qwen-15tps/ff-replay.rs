//! ARM integration test for the production Matrix::joint_ff / gpu_op code.
//! Use recorded floating-point projections as the HAL's output. This binary
//! only runs under QEMU and never touches a real QPU or USB controller.
#![no_std]
#![no_main]
#![allow(dead_code)]
#![deny(static_mut_refs)]

#[path = "../../ja/sarashina/src/qwen/accel.rs"]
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
const MAIN: usize = 4608;
const END: usize = F - MAIN;
const ROWS: usize = 5 * 24 * 6;
const W: usize = D * F * 5 / 8;
const BANK: usize = 32768;
const STAGED: bool = cfg!(feature = "qwen-stage-ff");
const ZIP: bool = cfg!(feature = "qwen-zip");
#[repr(align(64))]
struct Memory([u8; 2 * W]);
static WEIGHTS: Memory = Memory([0; 2 * W]);

// A submission poisons the result. Its values appear only at wait.
// In staged mode bank 2 must survive the submission into bank 1.
struct Device {
    data: *const f32,
    rows: usize,
    stage: usize,
    pending: bool,
    ready: bool,
    cancel: usize,
    fault: usize,
}
static mut DEVICE: Device = Device {
    data: core::ptr::null(),
    rows: 0,
    stage: 0,
    pending: false,
    ready: false,
    cancel: 0,
    fault: 0,
};
fn service() {}
mod usb {
    pub fn cancelled() -> bool {
        unsafe { super::DEVICE.cancel == super::DEVICE.stage }
    }
}
fn slot(stage: usize) -> *mut f32 {
    // The fixture is at 0x08000000..0x09ab8008. Use a separate region
    // matching the two halves of the HAL buffer.
    (0x0a000000usize + if stage == 2 && STAGED { BANK * 4 } else { 0 }) as *mut f32
}
unsafe fn emit(stage: usize) {
    let ptr = slot(stage);
    for i in 0..DEVICE.rows {
        let src = DEVICE.data.add(2 * F * i);
        if stage == 1 {
            for j in 0..2 {
                core::ptr::copy_nonoverlapping(
                    src.add(j * F + MAIN),
                    ptr.add((2 * i + j) * END),
                    END,
                );
            }
        } else {
            for r in (0..MAIN).step_by(768) {
                let dest = if ZIP && DEVICE.rows == 2 {
                    2 * r + 768 * i
                } else {
                    i * MAIN + r
                };
                core::ptr::copy_nonoverlapping(src.add((stage - 2) * F + r), ptr.add(dest), 768);
            }
        }
    }
    if DEVICE.fault == stage {
        *ptr.add(17) = f32::NAN;
    }
    DEVICE.ready = true;
}
#[no_mangle]
unsafe extern "C" fn hal_q_cross(g: *const u8, u: *const u8, _x: *const f32, n: u32) -> u32 {
    assert!(DEVICE.stage == 0 && n as usize == DEVICE.rows);
    assert!(g == WEIGHTS.0.as_ptr().add(MAIN * D * 5 / 8) && u == g.add(W));
    DEVICE.stage = 1;
    emit(1);
    0
}
#[no_mangle]
unsafe extern "C" fn hal_q_submit_direct(
    h: *const u8,
    t: *const u8,
    b: u32,
    scales: *const f32,
    _x: *const f32,
    m: u32,
    k: u32,
    group: u32,
    n: u32,
    stride: u32,
    jobs: *const u32,
) -> u32 {
    assert!(!DEVICE.ready && !DEVICE.pending);
    let stage = DEVICE.stage + 1;
    assert!((2..=3).contains(&stage));
    assert_eq!(h, WEIGHTS.0.as_ptr().add((stage - 2) * W));
    assert!(t == h && scales.cast::<u8>() == h && b as usize == MAIN * D / 2);
    assert!(
        m as usize == MAIN
            && k as usize == D
            && group == 32
            && n as usize == DEVICE.rows
            && stride == k
    );
    // Count, twelve per-QPU row counts, input reuse, panel width, bank.
    let j = core::slice::from_raw_parts(jobs, 15);
    assert!(j[0] == 12 && j[1..13].iter().all(|v| *v == 24) && j[13] == 1 && j[14] == 4);
    if STAGED {
        assert_eq!(*jobs.add(15), if stage == 2 { 2 } else { 0 })
    }
    DEVICE.stage = stage;
    if DEVICE.fault == stage + 30 {
        return 12;
    }
    DEVICE.pending = true;
    slot(stage).write_bytes(0xff, DEVICE.rows * MAIN);
    0
}
#[no_mangle]
unsafe extern "C" fn hal_q_wait() -> u32 {
    assert!(DEVICE.pending && !DEVICE.ready);
    DEVICE.pending = false;
    if DEVICE.fault == DEVICE.stage + 10 {
        return 10;
    }
    emit(DEVICE.stage);
    0
}
#[no_mangle]
unsafe extern "C" fn hal_q_output(n: u32) -> *const f32 {
    assert!(!DEVICE.pending && DEVICE.ready);
    assert!(n as usize == DEVICE.rows * if DEVICE.stage == 1 { 2 * END } else { MAIN });
    DEVICE.ready = false;
    if DEVICE.fault == DEVICE.stage + 20 {
        return core::ptr::null();
    }
    slot(DEVICE.stage)
}

fn run(rows: &[f32], fault: usize, cancel: usize) {
    let mut weights = &WEIGHTS.0[..];
    let gate = accel::Matrix::read(&mut weights, F, D);
    let up = accel::Matrix::read(&mut weights, F, D);
    assert!(weights.is_empty());
    let n = rows.len() / (2 * F);
    assert!(n == 1 || n == 2);
    let mut g = [-3f32; 2 * F + 2];
    let mut scratch = [5f32; 2 * F + 2];
    unsafe {
        DEVICE = Device {
            data: rows.as_ptr(),
            rows: n,
            stage: 0,
            ready: false,
            pending: false,
            cancel,
            fault,
        };
    }
    let res = gate.joint_ff(
        up,
        &[1.; 2 * D][..n * D],
        &mut g[1..1 + n * F],
        &mut scratch[1..1 + n * F],
    );
    assert!(g[0] == -3. && g[n * F + 1] == -3. && scratch[0] == 5. && scratch[n * F + 1] == 5.);
    unsafe {
        assert!(!DEVICE.pending && !DEVICE.ready);
        if cancel <= 2 {
            assert!(DEVICE.stage == cancel)
        }
        if fault != 0 {
            assert!(DEVICE.stage == if fault == 2 && STAGED { 3 } else { fault % 10 })
        }
    }
    if fault != 0 {
        assert_eq!(
            res,
            Err(match fault / 10 {
                0 => 14,
                1 => 10,
                2 => 13,
                3 => 12,
                _ => unreachable!(),
            })
        );
        return;
    }
    assert!(res.is_ok());
    if cancel <= 2 {
        return;
    }
    assert!(unsafe { DEVICE.stage == 3 });
    let mut expected = [0f32; F];
    for (i, row) in rows.chunks_exact(2 * F).enumerate() {
        expected.copy_from_slice(&row[..F]);
        net::activate_slice(&mut expected);
        for k in 0..F {
            let want = expected[k] * row[F + k];
            assert_eq!(g[1 + i * F + k].to_bits(), want.to_bits());
        }
    }
}

fn exit(status: u32) -> ! {
    let arg = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456",in("r0")0x20u32,in("r1")arg.as_ptr(),options(noreturn))
    }
}
#[panic_handler]
fn panic(info: &core::panic::PanicInfo) -> ! {
    exit(info.location().map_or(1, |loc| 70 + (loc.line() % 170)))
}
#[no_mangle]
pub extern "C" fn generate() -> ! {
    let raw = unsafe { core::slice::from_raw_parts(0x08000000 as *const u32, 2 * ROWS * F + 2) };
    let data = &raw[..2 * ROWS * F];
    let digest = || {
        data.iter()
            .fold(0u32, |s, v| s.wrapping_mul(31).wrapping_add(*v))
    };
    assert_eq!(raw[data.len()], ROWS as u32);
    assert_eq!(digest(), raw[data.len() + 1]);
    let inputs = unsafe { core::slice::from_raw_parts(data.as_ptr().cast::<f32>(), data.len()) };
    for n in [1, 2] {
        for rows in inputs.chunks_exact(2 * F * n) {
            run(rows, 0, 4)
        }
        for fault in [1, 2, 3, 12, 13, 21, 22, 23, 32, 33] {
            run(&inputs[..2 * F * n], fault, 4)
        }
        for cancel in 0..3 {
            run(&inputs[..2 * F * n], 0, cancel)
        }
    }
    assert_eq!(digest(), raw[data.len() + 1]);
    exit(42)
}
