//! Diagnostic build only. ARM1176 has two event counters. Alternate
//! event pairs between successive decode steps. The 32-bit interval
//! fits one successful forward at the stock clock. Skip an occupied PMU.
use core::arch::asm;

pub(crate) const NAMES: [&str; 12] = [
    "br_n",
    "br_cycles",
    "branches",
    "br_miss",
    "dep_n",
    "dep_cycles",
    "ifetch_stall",
    "dep_stall",
    "cache_n",
    "cache_cycles",
    "arm_i_miss",
    "arm_d_miss",
];

const EVENTS: [(u32, u32); 3] = [(5, 6), (1, 2), (0, 11)];

#[derive(Default)]
pub(crate) struct Profile(pub(crate) [u64; 12]);

pub(crate) struct Sample {
    control: u32,
    saved: [u32; 3],
    pair: usize,
}

#[inline(always)]
fn read<const R: u32>() -> u32 {
    let v;
    unsafe {
        asm!("mrc p15, 0, {v}, c15, c12, {reg}", reg=const R, v=out(reg) v, options(nostack, preserves_flags));
    }
    v
}

#[inline(always)]
fn write<const R: u32>(v: u32) {
    unsafe {
        asm!("mcr p15, 0, {v}, c15, c12, {reg}", reg=const R, v=in(reg) v, options(nostack, preserves_flags));
    }
}

pub(crate) fn flow() -> (u32, u32) {
    let (c, a): (u32, u32);
    unsafe {
        asm!("mrc p15, 0, {c}, c1, c0, 0",
             "mrc p15, 0, {a}, c1, c0, 1",
             c=out(reg) c, a=out(reg) a, options(nostack, preserves_flags));
    }
    ((c >> 11) & 1, a & 7)
}

impl Sample {
    pub(crate) fn begin(step: usize, mode: u8) -> Option<Self> {
        if step == 0 || mode != b'Y' {
            return None;
        }
        let control = read::<0>();
        // No takeover if somebody is counting or using PMU interrupts.
        if control & 0x71 != 0 {
            return None;
        }
        let saved = [read::<1>(), read::<2>(), read::<3>()];
        let pair = (step - 1) % EVENTS.len();
        let (a, b) = EVENTS[pair];
        // Zero the three counters, full-speed CCNT, no interrupts.
        // Overflow status is write-one-to-clear and left untouched.
        write::<0>((a << 20) | (b << 12) | 7);
        Some(Self {
            control,
            saved,
            pair,
        })
    }

    pub(crate) fn finish(self, p: &mut Profile) {
        write::<0>(0);
        let counts = [read::<1>(), read::<2>(), read::<3>()];
        let overflow = read::<0>() & !self.control & 0x700;
        write::<1>(self.saved[0]);
        write::<2>(self.saved[1]);
        write::<3>(self.saved[2]);
        write::<0>((self.control & 0x0fff_f879) | overflow);
        if overflow == 0 {
            let base = self.pair * 4;
            p.0[base] += 1;
            for (j, v) in counts.into_iter().enumerate() {
                p.0[base + 1 + j] += u64::from(v);
            }
        }
    }
}
