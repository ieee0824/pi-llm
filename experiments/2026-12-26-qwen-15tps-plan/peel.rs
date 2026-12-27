//! Based on ../2026-12-25-qwen-15tps/ff-replay.rs. Check both cuts of
//! the 3-panel gate, including scheduled reads from the alternating banks.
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
const FIRST: usize = if cfg!(feature = "qwen-peel-long") {
    3072
} else {
    1536
};
const COPY: bool = cfg!(feature = "qwen-peel-copy");
const CASCADE: bool = cfg!(feature = "qwen-cascade");
const LAST: usize = if CASCADE { 5 } else { 4 };
// (offset from the beginning of gate / up, number of outputs, bank id)
fn block(stage: usize) -> (usize, usize, usize) {
    match stage {
        1 => (MAIN, 2 * END, 0),
        2 => (0, FIRST, 1),
        3 => (FIRST, MAIN - FIRST, 2),
        4 if CASCADE => (0, 3072, 1),
        5 if CASCADE => (3072, 1536, 2),
        4 => (0, MAIN, 0),
        _ => panic!(),
    }
}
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
    (0x0a000000usize + if block(stage).2 == 2 { BANK * 4 } else { 0 }) as *mut f32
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
            let (offset, count, _) = block(stage);
            let base = if stage >= 4 { F } else { 0 };
            core::ptr::copy_nonoverlapping(src.add(base + offset), ptr.add(i * count), count);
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
    let (offset, count, bank) = block(stage);
    assert!((2..=LAST).contains(&stage));
    let base = if stage >= 4 { W } else { 0 };
    assert_eq!(h, WEIGHTS.0.as_ptr().add(base + offset * D * 5 / 8));
    assert!(t == h && scales.cast::<u8>() == h && b as usize == count * D / 2);
    assert!(
        m as usize == count
            && k as usize == D
            && group == 32
            && n as usize == DEVICE.rows
            && stride == k
    );
    // Count, twelve per-QPU row counts, input reuse, panel width, bank.
    let j = core::slice::from_raw_parts(jobs, 15);
    assert!(
        j[0] == 12
            && j[1..13].iter().all(|v| *v as usize == count / 192)
            && j[13] == 1
            && j[14] == 8
    );
    assert_eq!(*jobs.add(15) as usize, bank);
    DEVICE.stage = stage;
    if DEVICE.fault == stage + 30 {
        return 12;
    }
    DEVICE.pending = true;
    // Poison the entire destination, not just the returned region.
    slot(stage).write_bytes(0xff, BANK);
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
    assert!(n as usize == DEVICE.rows * block(DEVICE.stage).1);
    DEVICE.ready = false;
    if DEVICE.fault == DEVICE.stage + 20 {
        return core::ptr::null();
    }
    slot(DEVICE.stage)
}

#[cfg(feature = "qwen-feed")]
static mut STAGED: usize = 0;
// panel.c tests the actual C and assembly against the original kernel.
// The Rust-side harness checks the exact bank, row and call sequence.
#[cfg(any(feature = "qwen-panel-256", feature = "qwen-panel-reg"))]
#[no_mangle]
unsafe extern "C" fn hal_q_cascade_panel(gate: *mut f32, up: *const f32, last: u32) -> u32 {
    extern "C" {
        fn qw_mul_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
    }
    assert!(last <= 1 && up == slot(4 + last as usize));
    let (start, n) = if last == 0 { (0, 3072) } else { (3072, 1536) };
    for i in 0..2 {
        if qw_mul_checked(up.add(i * n), gate.add(i * F + start), n) != 0 {
            return 14;
        }
    }
    hal_q_cascade_stage(gate, last)
}
#[cfg(feature = "qwen-feed")]
#[no_mangle]
unsafe extern "C" fn hal_q_cascade_stage(gate: *const f32, last: u32) -> u32 {
    assert!(DEVICE.rows == 2 && DEVICE.stage == 5 && DEVICE.pending == (last == 0));
    assert!(STAGED == last as usize && !gate.is_null());
    let n = if last == 0 { 3072 } else { F };
    for i in 0..2 {
        let mut expect = [0f32; F];
        let input = DEVICE.data.add(2 * F * i);
        core::ptr::copy_nonoverlapping(input, expect.as_mut_ptr(), F);
        net::activate_slice(&mut expect);
        for j in 0..n {
            assert_eq!(
                (*gate.add(i * F + j)).to_bits(),
                (expect[j] * *input.add(F + j)).to_bits()
            );
        }
    }
    STAGED += 1;
    if DEVICE.fault == 40 + last as usize {
        12
    } else {
        0
    }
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
        #[cfg(feature = "qwen-feed")]
        {
            STAGED = 0;
        }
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
        if cancel < LAST || CASCADE && cancel == LAST {
            assert!(DEVICE.stage == cancel)
        }
        if fault != 0 {
            let detected = match fault {
                2 => 3,
                3 if !COPY => 4,
                4 if CASCADE => 5,
                40 | 41 if CASCADE => 5,
                _ => fault % 10,
            };
            assert!(DEVICE.stage == detected)
        }
    }
    if fault != 0 {
        assert_eq!(
            res,
            Err(match fault / 10 {
                0 => 14,
                1 => 10,
                2 => 13,
                3 | 4 => 12,
                _ => unreachable!(),
            })
        );
        return;
    }
    assert!(res.is_ok());
    if cancel < LAST || CASCADE && cancel == LAST {
        return;
    }
    assert!(unsafe { DEVICE.stage == LAST });
    #[cfg(feature = "qwen-feed")]
    assert!(unsafe { STAGED == if n == 2 { 2 } else { 0 } });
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
            run(rows, 0, LAST + 1)
        }
        for fault in [1, 2, 3, 4, 12, 13, 14, 21, 22, 23, 24, 32, 33, 34] {
            run(&inputs[..2 * F * n], fault, LAST + 1)
        }
        for cancel in 0..4 {
            run(&inputs[..2 * F * n], 0, cancel)
        }
        if CASCADE {
            for fault in [5, 15, 25, 35] {
                run(&inputs[..2 * F * n], fault, LAST + 1)
            }
            for cancel in 4..=5 {
                run(&inputs[..2 * F * n], 0, cancel)
            }
        }
    }
    #[cfg(feature = "qwen-feed")]
    for fault in [40, 41] {
        run(&inputs[..4 * F], fault, LAST + 1)
    }
    assert_eq!(digest(), raw[data.len() + 1]);
    exit(42)
}
