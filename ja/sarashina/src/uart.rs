//! BCM2835 PL011 on GPIO14/15, 115200 8N1 with a 48 MHz reference.
use core::{
    fmt::{self, Write},
    ptr::{read_volatile, write_volatile},
};

const UART: usize = 0x2020_1000;

pub fn init() {
    let sel = 0x2020_0004 as *mut u32;
    unsafe {
        write_volatile((UART + 0x30) as *mut u32, 0);
        write_volatile(
            sel,
            (read_volatile(sel) & !(63 << 12)) | (4 << 12) | (4 << 15),
        );
        for (off, value) in [
            (0x44, 0x7ff),
            (0x24, 26),
            (0x28, 3),
            (0x2c, 0x70),
            (0x30, 0x301),
        ] {
            write_volatile((UART + off) as *mut u32, value);
        }
    }
}

fn wait(mask: u32) {
    while unsafe { read_volatile((UART + 0x18) as *const u32) } & mask != 0 {}
}

#[cfg(not(feature = "usb"))]
pub fn read() -> u8 {
    wait(0x10);
    unsafe { read_volatile(UART as *const u32) as u8 }
}

#[cfg(feature = "usb")]
pub fn try_read() -> Option<u8> {
    unsafe {
        if read_volatile((UART + 0x18) as *const u32) & 0x10 != 0 {
            None
        } else {
            Some(read_volatile(UART as *const u32) as u8)
        }
    }
}

pub fn send(b: u8) {
    wait(0x20);
    unsafe { write_volatile(UART as *mut u32, u32::from(b)) }
}

struct Serial;
impl Write for Serial {
    fn write_str(&mut self, s: &str) -> fmt::Result {
        for b in s.bytes() {
            send(b);
        }
        Ok(())
    }
}

pub fn log(args: fmt::Arguments) {
    let _ = Serial.write_fmt(args);
}
