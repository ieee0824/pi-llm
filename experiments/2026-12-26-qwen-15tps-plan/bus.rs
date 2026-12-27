//! ARM1176 fixture for actual assembly reads and per-layer accounting.
//! The QPU completion register and the timer are fixtures on QEMU.
#![no_std]
#![no_main]
#![deny(static_mut_refs)]
#[path = "../../ja/sarashina/src/qwen/bus.rs"]
mod bus;
static mut BUSY: u32 = 1;
static mut CLOCK: u32 = u32::MAX - 2;
fn stamp() -> u32 {
    unsafe {
        CLOCK = CLOCK.wrapping_add(7);
        CLOCK
    }
}
#[no_mangle]
pub extern "C" fn hal_q_bus_busy() -> u32 {
    unsafe { BUSY }
}
fn exit(status: u32) -> ! {
    let args = [0x20026u32, status];
    unsafe {
        core::arch::asm!("svc 0x123456",in("r0") 0x20u32,in("r1") args.as_ptr(),options(noreturn))
    }
}
#[panic_handler]
fn panic(p: &core::panic::PanicInfo) -> ! {
    exit(p.location().map_or(252, |l| l.line() % 249))
}
#[no_mangle]
pub extern "C" fn generate() -> ! {
    let c = core::array::from_fn(|i| (i + 1) as u32);
    for enabled in [false, true] {
        bus::reset(enabled);
        for width in [0, 1, 2, 3] {
            bus::inject(width);
            bus::finish(width, 1, 2, &c);
        }
        let data = bus::take();
        for (i, row) in data.iter().enumerate() {
            assert_eq!(row[0], (enabled && i % 6 == 0) as u64);
        }
    }
    bus::reset(true);
    for k in 0..6 {
        for n in [2, 1] {
            for layer in 1..=24 {
                unsafe {
                    BUSY = ((k, n, layer) != (3, 2, 7)) as u32;
                }
                bus::inject(n);
                bus::finish(n, layer, layer + 10, &c);
            }
        }
    }
    let data = bus::take();
    for (i, row) in data.iter().enumerate() {
        assert_eq!(
            *row,
            [
                24,
                300,
                540,
                24,
                48,
                96,
                120,
                144,
                168,
                (i == 9) as u64,
                0,
                288,
                240,
                72
            ]
        );
    }
    bus::inject(2);
    bus::finish(2, 1, 2, &c);
    assert_eq!(bus::take(), data);
    bus::reset(true);
    bus::inject(2);
    bus::inject(2);
    bus::finish(1, 1, 2, &c);
    assert_eq!(bus::take()[7][10], 2);
    bus::reset(true);
    assert_eq!(bus::take(), [[0; 14]; 12]);
    exit(250)
}
