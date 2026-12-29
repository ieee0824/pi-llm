//! Private PPGTT mapping for the complete QW41 C projection.
//! The shared GGTT window, display range and engine registers do not grow.
use super::*;
use crate::panel::eu_head::{INPUT_BYTES, PACKED, ROWS};

#[cfg(all(feature = "native-reuse", not(feature = "native-footprint")))]
mod reuse_words;
#[cfg(feature = "native-share")]
pub(in crate::igpu) mod share;
#[cfg(feature = "native-speed")]
pub(in crate::igpu) mod speed;
#[cfg(feature = "native-speed")]
#[cfg_attr(feature = "native-reuse", allow(dead_code))]
mod speed_words;
#[cfg(feature = "native-generate")]
pub(in crate::igpu) mod split;
#[cfg(all(feature = "native-stripe", not(feature = "native-footprint")))]
mod stripe_words;
#[cfg(feature = "native-footprint")]
mod sweep_words;
#[cfg(test)]
mod tests;
#[cfg(feature = "native-stream")]
pub(in crate::igpu) mod weights;

pub(in crate::igpu) const CHUNK: usize = 2 << 20;
pub(in crate::igpu) const WEIGHT_CHUNKS: usize = PACKED.div_ceil(CHUNK);
pub(in crate::igpu) const STRIPE_START: usize = if cfg!(feature = "native-footprint") {
    0
} else {
    WEIGHT_CHUNKS
};
pub(in crate::igpu) const COPIES: usize = 1 + cfg!(all(
    feature = "native-stripe",
    not(feature = "native-footprint")
)) as usize;
pub(in crate::igpu) const OUTPUT_START: usize = COPIES * WEIGHT_CHUNKS;
pub(in crate::igpu) const AUX: usize = OUTPUT_START + SLOTS as usize / 2;
pub(in crate::igpu) const CHUNKS: usize = AUX + 1;
pub(in crate::igpu) const AUX_BYTES: usize = CHUNKS * PAGE + INPUT_BYTES;
pub(in crate::igpu) const SCORE_WORDS: usize = CHUNK / 8;
#[cfg(feature = "native-speed")]
pub(in crate::igpu) use speed::{ORDER, SLOTS};
#[cfg(not(feature = "native-speed"))]
pub(in crate::igpu) const ORDER: [usize; 8] = [0, 1, 3, 2, 4, 5, 7, 6];
const WEIGHT_PDE: usize = 0x0400_0000 / CHUNK;
const RESULT_PDE: usize = 0x1000_0000 / CHUNK;
const STRIPE_PDE: usize = 0x1800_0000 / CHUNK;
#[cfg(feature = "native-speed")]
pub(super) use speed::{BOUND, DESCRIPTORS};
#[cfg(not(feature = "native-speed"))]
pub(super) const BOUND: u32 = 0x1080_0000 + INPUT_BYTES as u32;
#[cfg(not(feature = "native-speed"))]
pub(super) const DESCRIPTORS: usize = 512;
#[cfg(not(feature = "native-speed"))]
pub(in crate::igpu) const SLOTS: u32 = 8;
#[cfg(feature = "native-speed")]
pub(in crate::igpu) const STAMPS: usize = 2 * speed::DISPATCHES;
#[cfg(not(feature = "native-speed"))]
pub(in crate::igpu) const STAMPS: usize = SLOTS as usize + 1;
pub(super) const TIME: usize = MARKER + 32;

const _: () = {
    assert!(PACKED % PAGE == 0 && WEIGHT_CHUNKS == 93);
    assert!(ROWS < SCORE_WORDS && ROWS / 8 == 18992);
    assert!(WEIGHT_PDE + WEIGHT_CHUNKS < RESULT_PDE);
    assert!(RESULT_PDE + 5 + SLOTS as usize / 2 < STRIPE_PDE);
    assert!(STRIPE_PDE + WEIGHT_CHUNKS < 512);
    assert!((RESULT_PDE + 4) * CHUNK == 0x10800000 && AUX_BYTES < CHUNK);
    #[cfg(not(feature = "native-speed"))]
    assert!(CURBE + 8 * 32 <= DESCRIPTORS && DESCRIPTORS + 8 * 32 <= PAGE);
    assert!(TIME + 2 * STAMPS <= (RESULTS + 1) * PAGE_WORDS);
    assert!(head_words::WORD.len() * 4 + 128 <= PAGE);
    assert!(head_words::BYTE.len() * 4 + 128 <= PAGE);
};

pub(in crate::igpu) fn bytes(index: usize) -> usize {
    if index == AUX {
        AUX_BYTES
    } else {
        CHUNK
    }
}

// Each chunk has a leaf table. The tables themselves have no A32 mapping.
// No aliases, even across the small control allocation and the other chunks.
pub(in crate::igpu) struct Layout {
    pub pages: Vec<u32>,
    table: u64,
    #[cfg(feature = "native-stream")]
    pub spans: Vec<weights::Span>,
}

fn pde(i: usize) -> usize {
    if i < STRIPE_START {
        WEIGHT_PDE + i
    } else if i < OUTPUT_START {
        STRIPE_PDE + i - STRIPE_START
    } else if i == AUX {
        RESULT_PDE + 4 // Fixed 64 KiB input at 0x10800000.
    } else {
        let j = i - OUTPUT_START;
        RESULT_PDE
            + j
            + if cfg!(feature = "native-reuse") {
                5
            } else {
                usize::from(j >= 4)
            }
    }
}

impl Layout {
    pub(in crate::igpu) fn new(control: u64, devices: &[u64]) -> Result<Self> {
        if control == 0 || control & (PAGE as u64 - 1) != 0 || control > (1u64 << 39) - BYTES as u64
        {
            return Err("head-control");
        }
        if devices.len() != CHUNKS {
            return Err("head-chunks");
        }
        let mut regions = Vec::with_capacity(CHUNKS + 1);
        regions.push((control, BYTES));
        for (i, &base) in devices.iter().enumerate() {
            let n = bytes(i);
            if base == 0
                || base & (PAGE as u64 - 1) != 0
                || base > (1u64 << 39) - n as u64
                || regions
                    .iter()
                    .any(|&(a, b)| base < a + b as u64 && a < base + n as u64)
            {
                return Err("head-alias");
            }
            regions.push((base, n));
        }
        let table = devices[AUX];
        let mut pages = vec![0; CHUNKS * PAGE_WORDS];
        for (i, &base) in devices.iter().enumerate() {
            for j in 0..512 {
                let offset = j * PAGE;
                let entry = if i < OUTPUT_START {
                    if (i % WEIGHT_CHUNKS) * CHUNK + offset >= PACKED {
                        continue;
                    }
                    (base + offset as u64) | 1
                } else if i == AUX {
                    if offset >= INPUT_BYTES {
                        continue;
                    }
                    (base + (CHUNKS * PAGE + offset) as u64) | 1
                } else {
                    if offset % (CHUNK / 2) >= ROWS * 4 {
                        continue;
                    }
                    (base + offset as u64) | 3
                };
                set_entry(&mut pages, i, j, entry);
            }
        }
        Ok(Self {
            pages,
            table,
            #[cfg(feature = "native-stream")]
            spans: Vec::new(),
        })
    }
}

#[cfg(not(feature = "native-speed"))]
fn payload(mem: &mut [u32]) {
    let state = &mut mem[STATE * PAGE_WORDS..(CODE + 2) * PAGE_WORDS];
    state.fill(0);
    for i in 0..8 {
        // Each dispatch loads one private 32-byte constant from the CURBE,
        // containing only the slot number. The kernel masks it to 0..7.
        state[CURBE / 4 + 8 * i] = i as u32;
        let a = DESCRIPTORS / 4 + 8 * i;
        state[a..a + 8].copy_from_slice(&[
            ((i % 2) * PAGE) as u32,
            0,
            1 << 18,
            0,
            0,
            (1 << 16) | i as u32,
            1,
            0,
        ]);
    }
    state[PAGE_WORDS..PAGE_WORDS + head_words::WORD.len()].copy_from_slice(&head_words::WORD);
    state[2 * PAGE_WORDS..2 * PAGE_WORDS + head_words::BYTE.len()]
        .copy_from_slice(&head_words::BYTE);
}

impl Image {
    #[cfg(feature = "native-session")]
    pub(in crate::igpu) fn session_limit(&mut self, limit: u32) -> Result<()> {
        if self.full || self.thread_limit.is_some() || !matches!(limit, 64 | 112 | 224 | 336) {
            return Err("session-mode");
        }
        self.thread_limit = Some(limit);
        Ok(())
    }

    pub(in crate::igpu) fn enable_head(&mut self, map: &Layout) -> Result<()> {
        if self.window.addr() != STRIP || self.eu.is_some() || self.full {
            return Err("head-window");
        }
        #[cfg(feature = "native-session")]
        let limit = self.thread_limit;
        #[cfg(not(feature = "native-session"))]
        let limit = None;
        #[cfg(feature = "native-stream")]
        let mocs = self.policy.index();
        #[cfg(not(feature = "native-stream"))]
        let mocs = 0;
        #[cfg(feature = "native-share")]
        let panels = self.sharing.panels();
        #[cfg(not(feature = "native-share"))]
        let panels = [1; 4];
        let packet = build_packets(Work::Head, limit, mocs, panels);
        let offset = COMMANDS * PAGE_WORDS + self.tail as usize / 4;
        // The two final pages are initially zero (MI_NOOP). Speed mode starts
        // on the first of them and aligns each dispatch before a boundary.
        #[cfg(feature = "native-speed")]
        let offset = offset.next_multiple_of(PAGE_WORDS);
        let end = offset + packet.len();
        if end + 32 > OUTPUT * PAGE_WORDS
            || (!cfg!(feature = "native-speed") && offset / PAGE_WORDS != (end - 1) / PAGE_WORDS)
        {
            return Err("head-size");
        }
        tables(self, false);
        // Drop the synthetic input leaf. This run reads the external slot.
        set_entry(
            &mut self.words,
            PML4 + 3,
            (gpu(INPUT) >> 12) as usize & 511,
            0,
        );
        for i in 0..CHUNKS {
            let entry = (map.table + (i * PAGE) as u64) | 3;
            #[cfg(feature = "native-stream")]
            let entry = if self.policy.large() {
                map.large_pde(i).unwrap_or(entry)
            } else {
                entry
            };
            set_entry(&mut self.words, PML4 + 2, pde(i), entry);
        }
        #[cfg(not(feature = "native-speed"))]
        payload(&mut self.words);
        #[cfg(feature = "native-speed")]
        speed::payload(self);
        self.words[offset..end].copy_from_slice(&packet);
        self.tail = ((end - COMMANDS * PAGE_WORDS) * 4) as u32;
        self.words[(CONTEXT + 1) * PAGE_WORDS + 7] = self.tail;
        self.full = true;
        Ok(())
    }
}

pub(in crate::igpu) fn expected(i: usize) -> Option<u32> {
    if (MARKER..MARKER + 4).contains(&i) {
        Some(MARKS[i - MARKER])
    } else {
        None
    }
}

pub(in crate::igpu) fn timestamp_word(i: usize) -> bool {
    (TIME..TIME + 2 * STAMPS).contains(&i)
}

pub(in crate::igpu) fn timestamps(buf: &impl Buffer) -> [u64; STAMPS] {
    core::array::from_fn(|i| {
        let base = TIME + 2 * i;
        (u64::from(buf.word(base + 1)) << 32) | u64::from(buf.word(base))
    })
}
