//! Predeclared head-speed experiment. All dispatches, constants, code and
//! read/write ranges are fixed here, never selected by the network peer.
use super::*;

#[cfg(not(feature = "native-reuse"))]
mod compare;
#[cfg(feature = "native-footprint")]
mod footprint;
#[cfg(all(feature = "native-reuse", not(feature = "native-footprint")))]
mod reuse;
#[cfg(not(feature = "native-reuse"))]
use compare as plan;
#[cfg(feature = "native-footprint")]
use footprint as plan;
#[cfg(all(feature = "native-reuse", not(feature = "native-footprint")))]
use reuse as plan;

#[cfg(not(feature = "native-reuse"))]
pub(in crate::igpu) use compare::checksums;
use plan::{case, KERNELS, SEQUENCE};
pub(in crate::igpu) use plan::{BOUND, SLOTS};
pub(in crate::igpu) const DISPATCHES: usize = SEQUENCE.len();
pub(in crate::igpu) const DESCRIPTORS: usize = 0x2100;
const PROGRAM: usize = STATE + 3;
const CONSTANTS: usize = 256;
const THREADS: u32 = 336;

struct Kernel {
    offset: usize,
    code: &'static [u32],
}

#[derive(Clone, Copy)]
struct Case {
    name: &'static str,
    kernel: usize,
    first: usize,
    position: usize,
    width: usize,
    argument: usize,
    limit: u32,
    threads: usize,
    simd: u32,
    panels: u32,
    panel_mask: u32,
}
// One scalar reference per output position. A multi-column dispatch
// has a single time interval, shared by all of its independently checked slots.
#[derive(Clone, Copy)]
pub(in crate::igpu) struct Output {
    pub slot: usize,
    pub pos: usize,
    pub name: &'static str,
    pub step: usize,
    pub panel_mask: u32,
}
pub(in crate::igpu) const OUTPUTS: [Output; SLOTS as usize] = {
    let mut out = [Output {
        slot: 0,
        pos: 0,
        name: "",
        step: 0,
        panel_mask: u32::MAX,
    }; SLOTS as usize];
    let mut used = [false; SLOTS as usize];
    let mut i = 0;
    let mut step = 0;
    while step < SEQUENCE.len() {
        let c = case(SEQUENCE[step]);
        let mut j = 0;
        while j < c.width {
            let slot = c.first + j;
            assert!(!used[slot] && c.position + j < 4);
            used[slot] = true;
            out[i] = Output {
                slot,
                pos: c.position + j,
                name: c.name,
                step,
                panel_mask: c.panel_mask,
            };
            j += 1;
            i += 1;
        }
        step += 1;
    }
    assert!(i == out.len());
    out
};
pub(in crate::igpu) const ORDER: [usize; SLOTS as usize] = {
    let mut slots = [0; SLOTS as usize];
    let mut i = 0;
    while i < slots.len() {
        slots[i] = OUTPUTS[i].slot;
        i += 1;
    }
    slots
};

const _: () = {
    assert!(PROGRAM + 5 < RESULTS); // Leave a guard page before stamps.
    assert!(CURBE + CONSTANTS * 32 <= DESCRIPTORS && DESCRIPTORS % 64 == 0);
    assert!(DESCRIPTORS + DISPATCHES * 32 <= (PROGRAM - STATE) * PAGE);
    let result_end = RESULT_PDE + plan::RESULT_SKIP + SLOTS as usize / 2;
    let end = if cfg!(feature = "native-stripe") {
        assert!(result_end < STRIPE_PDE);
        STRIPE_PDE + WEIGHT_CHUNKS
    } else {
        result_end
    };
    assert!(end * CHUNK == BOUND as usize);
    let mut i = 0;
    let mut end = 0;
    while i < KERNELS.len() {
        let k = &KERNELS[i];
        assert!(k.offset >= end && k.offset % 64 == 0);
        end = k.offset + k.code.len() * 4 + 128;
        assert!(end <= 5 * PAGE);
        i += 1;
    }
    let mut n = 0;
    let mut slot = 0;
    while slot < DISPATCHES {
        let c = case(slot);
        n += c.threads;
        assert!(ROWS % (c.threads * c.simd as usize * c.panels as usize) == 0);
        assert!(c.limit >= 64 && c.limit <= 1024);
        slot += 1;
    }
    assert!(n <= CONSTANTS);
};

pub(in crate::igpu) use crate::panel::eu_head::mirror_inputs;

pub(super) fn payload(image: &mut Image) {
    let dma = image.pte(0) & !4095;
    let mem = &mut image.words;
    for page in STATE..PROGRAM + 5 {
        let idx = (gpu(page) >> 12) as usize & 511;
        set_entry(mem, PML4 + 3, idx, (dma + (page * PAGE) as u64) | 1);
    }
    let state = &mut mem[STATE * PAGE_WORDS..(PROGRAM + 5) * PAGE_WORDS];
    state.fill(0);
    #[cfg(feature = "native-share")]
    let panels = image.sharing.panels();
    #[cfg(not(feature = "native-share"))]
    let panels = [1; 4];
    #[cfg(feature = "native-share")]
    let offsets = image.sharing.offsets();
    #[cfg(not(feature = "native-share"))]
    let offsets = KERNELS.map(|k| k.offset);
    for (index, &offset) in offsets.iter().enumerate() {
        let a = (PROGRAM - STATE) * PAGE_WORDS + offset / 4;
        #[cfg(feature = "native-share")]
        let code = image.sharing.code()[index];
        #[cfg(not(feature = "native-share"))]
        let code = KERNELS[index].code;
        #[cfg(feature = "native-stream")]
        let code = if image.policy.direct() {
            weights::DIRECT[index]
        } else {
            code
        };
        state[a..a + code.len()].copy_from_slice(code);
    }
    let mut curbe = 0;
    for slot in 0..DISPATCHES {
        let c = case(slot);
        let id = DESCRIPTORS / 4 + slot * 8;
        state[id..id + 8].copy_from_slice(&[
            offsets[c.kernel] as u32,
            0,
            1 << 18,
            0,
            0,
            (1 << 16) | curbe as u32,
            c.threads as u32 / panels.get(c.kernel).copied().unwrap_or(1),
            0,
        ]);
        for thread in 0..c.threads {
            let a = CURBE / 4 + curbe * 8;
            state[a] = c.argument as u32;
            state[a + 1] = thread as u32;
            state[a + 2] = c.panel_mask;
            curbe += 1;
        }
    }
}

const STALL: u32 = 1 << 20;
const DC: u32 = 1 << 5;

fn stamp(p: &mut Vec<u32>, index: usize) {
    p.extend_from_slice(&[
        0x7a00_0004,
        STALL | (3 << 14),
        gpu(RESULTS) + 128 + (8 * index) as u32,
        0,
        0,
        0,
    ]);
}

fn front_end(p: &mut Vec<u32>, threads: u32) {
    // PRM vol. 2a p.694. A change of the thread limit needs a stalling
    // PIPE_CONTROL. Reload both tables while still outside the timed region.
    p.extend_from_slice(&[0x7a00_0204, STALL | DC, 0, 0, 0, 0]);
    p.extend_from_slice(&[
        0x7000_0007,
        0,
        0,
        ((threads - 1) << 16) | (1 << 8),
        0,
        (2 << 16) | CONSTANTS as u32,
        0,
        0,
        0,
    ]);
    p.extend_from_slice(&[0x7001_0002, 0, (CONSTANTS * 32) as u32, CURBE as u32]);
    p.extend_from_slice(&[0x7002_0002, 0, 32 * DISPATCHES as u32, DESCRIPTORS as u32]);
}

pub(in crate::igpu::ring::eu) fn walkers(
    p: &mut Vec<u32>,
    session_limit: Option<u32>,
    panels: [u32; 4],
) {
    // Packet stream starts on a page boundary. Keep whole dispatches on
    // one page, including any state reload, stamps and the trailing epilogue.
    let mut limit = 0;
    for (step, slot) in SEQUENCE.into_iter().enumerate() {
        let c = case(slot);
        if p.len() % PAGE_WORDS + 80 > PAGE_WORDS {
            p.resize(p.len().next_multiple_of(PAGE_WORDS), 0);
        }
        let next = session_limit.unwrap_or(c.limit);
        if next != limit {
            front_end(p, next);
            limit = next;
        }
        if step == 0 {
            p.extend_from_slice(&[0x1040_0002, gpu(RESULTS) + 8, 0, MARKS[2]]);
        }
        let mask = (1u32 << c.simd) - 1;
        let groups = ROWS as u32 / (c.threads as u32 * c.simd * c.panels);
        // Workgroup size in rows is unchanged. Use only the first local
        // IDs from the original eight CURBE entries for a shared kernel.
        let threads = c.threads as u32 / panels.get(c.kernel).copied().unwrap_or(1);
        let ctrl = (u32::from(c.simd == 16) << 30) | (threads - 1);
        stamp(p, 2 * step);
        p.extend_from_slice(&[
            0x7105_000d,
            slot as u32,
            0,
            0,
            ctrl,
            0,
            0,
            groups,
            0,
            0,
            1,
            0,
            1,
            mask,
            mask,
        ]);
        p.extend_from_slice(&[0x7004_0000, (1 << 7) | slot as u32]);
        let clear = if step + 1 == DISPATCHES { 1 << 16 } else { 0 };
        p.extend_from_slice(&[0x7a00_0204, STALL | DC | clear, 0, 0, 0, 0]);
        stamp(p, 2 * step + 1);
    }
}
