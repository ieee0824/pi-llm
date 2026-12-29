//! Gen12LP RCS0 compute probes. The speed study also uses multi-thread groups.
//! Execution state, kernel, input and output have identical GPU addresses
//! in GGTT and PPGTT. Only result pages have writable private leaves.
//! There is no path from network data to the command or instruction bytes.
use super::*;
#[cfg(feature = "native-head")]
pub(in crate::igpu) mod head;
#[cfg(feature = "native-head")]
mod head_words;
#[cfg(test)]
mod tests;
mod tile;
mod words;
use crate::panel::eu_tile;

const STATE: usize = 84;
const CODE: usize = 85; // three instruction pages in projection mode
const INPUT: usize = 88;
const RESULTS: usize = 93;
const IDD: usize = 64;
const CURBE: usize = 128;
const MARKER: usize = RESULTS * PAGE_WORDS;
const OUT: usize = MARKER + 32;
const MARKS: [u32; 4] = [0x45550001, 0x45550002, 0x45550003, 0x45550004];
const WBASE: usize = INPUT * PAGE_WORDS + 32;
const X: [i16; 32] = [
    -32768, 32767, 0, 1, -1, 15, -99, 127, 128, -129, 1024, -1025, 87, -42, 23456, -23456, 777,
    -333, 299, -159, 2376, -117, 32001, -30123, 321, -89, 10000, 2, -16383, 16384, 430, -71,
];

const fn gpu(page: usize) -> u32 {
    STRIP + (page * PAGE) as u32
}
const _: () = {
    assert!(gpu(INPUT) + 128 == 0x7d8080 && gpu(RESULTS) + 128 == 0x7dd080);
    assert!(gpu(STATE) >> 21 == gpu(RESULTS) >> 21);
    assert!(words::KERNEL.len() * 4 <= PAGE);
};
fn code(row: usize, col: usize) -> u32 {
    (((13 * row + 7 * col) ^ ((row * col) >> 2) ^ (col >> 1) ^ ((row * col) >> 5)) & 15) as u32
}
fn activation(pair: usize) -> u32 {
    X[pair * 2] as u16 as u32 | ((X[pair * 2 + 1] as u16 as u32) << 16)
}
fn weight(row: usize, octet: usize) -> u32 {
    let mut d = 0;
    for j in 0..8 {
        d |= code(row, 8 * octet + j) << (16 * (j % 2) + 4 * (j / 2));
    }
    d
}

pub(super) struct Expected([[u32; 16]; 5], Option<eu_tile::Reference>);
impl Expected {
    fn new() -> Self {
        let mut e = [[0; 16]; 5];
        for row in 0..16 {
            e[0][row] = 0x475055a5 ^ (4 * row) as u32;
            e[1][row] = activation(row % 8);
            e[2][row] = activation(8 + row % 8);
            e[3][row] = weight(row, 0);
            // Independent direct scalar product, never written into the GPU image.
            e[4][row] = X
                .iter()
                .enumerate()
                .map(|(j, &a)| (code(row, j) as i32 - 8) * i32::from(a))
                .sum::<i32>() as u32;
        }
        Self(e, None)
    }
    pub(super) fn value(&self, i: usize) -> Option<u32> {
        if (MARKER..MARKER + 4).contains(&i) {
            return Some(MARKS[i - MARKER]);
        }
        if (OUT..OUT + 80).contains(&i) {
            return Some(self.0[(i - OUT) / 16][(i - OUT) % 16]);
        }
        self.1.as_ref().and_then(|r| tile::value(r, i))
    }
}
#[derive(Debug, Default)]
pub(in crate::igpu) struct Evidence {
    pub marks: [u32; 4],
    pub tile: Option<tile::Proof>,
    pub matches: [u8; 5],
    pub values: [i32; 16],
    pub first: [u32; 4],
}
impl Evidence {
    pub(super) fn capture(buf: &impl Buffer, expected: &Expected) -> Self {
        let mut proof = Self::default();
        for i in 0..4 {
            proof.marks[i] = buf.word(MARKER + i);
            proof.first[i] = buf.word(OUT + i * 16);
        }
        for (b, block) in expected.0.iter().enumerate() {
            for (i, &answer) in block.iter().enumerate() {
                let v = buf.word(OUT + b * 16 + i);
                proof.matches[b] += u8::from(v == answer);
                if b == 4 {
                    proof.values[i] = v as i32;
                }
            }
        }
        proof.tile = expected.1.as_ref().map(|r| tile::Proof::capture(buf, r));
        proof
    }
}
pub(super) fn reached_end(buf: &impl Buffer) -> bool {
    buf.word(MARKER + 3) == MARKS[3]
}

fn set_entry(words: &mut [u32], page: usize, idx: usize, entry: u64) {
    let base = page * PAGE_WORDS + 2 * idx;
    words[base] = entry as u32;
    words[base + 1] = (entry >> 32) as u32;
}
fn tables(image: &mut Image, project: bool) {
    // Only entries on the single 2MiB branch containing our state. PML4
    // itself has already been passed to the context as the DMA address.
    let dma = image.pte(0) & !4095;
    let device = |n: usize| dma + (n * PAGE) as u64;
    let mem = &mut image.words;
    mem[PML4 * PAGE_WORDS..STATE * PAGE_WORDS].fill(0);
    set_entry(mem, PML4, 0, device(PML4 + 1) | 3);
    set_entry(mem, PML4 + 1, 0, device(PML4 + 2) | 3);
    set_entry(
        mem,
        PML4 + 2,
        (gpu(STATE) >> 21) as usize,
        device(PML4 + 3) | 3,
    );
    let extra = if project { &tile::EXTRA[..] } else { &[] };
    for page in [STATE, CODE, CODE + 1, INPUT, RESULTS]
        .into_iter()
        .chain(extra.iter().copied())
    {
        let idx = (gpu(page) >> 12) as usize & 511;
        let flags = if matches!(page, RESULTS | tile::DOTS | tile::TERMS) {
            3
        } else {
            1
        };
        set_entry(mem, PML4 + 3, idx, device(page) | flags);
    }
}
fn payload(mem: &mut [u32]) {
    let state = &mut mem[STATE * PAGE_WORDS..(CODE + 2) * PAGE_WORDS];
    state.fill(0);
    // Kernel start at instruction base, single program flow, no samplers,
    // no binding table, two GRFs of constant input, one thread per group.
    state[IDD / 4..IDD / 4 + 8].copy_from_slice(&[0, 0, 1 << 18, 0, 0, 2 << 16, 1, 0]);
    for i in 0..16 {
        state[CURBE / 4 + i] = activation(i);
    }
    state[PAGE_WORDS..PAGE_WORDS + words::KERNEL.len()].copy_from_slice(&words::KERNEL);
    for b in 0..4 {
        for r in 0..16 {
            mem[WBASE + 16 * b + r] = weight(r, b);
        }
    }
}
fn packets(project: bool) -> Vec<u32> {
    build_packets(
        if project { Work::Tile } else { Work::Synthetic },
        None,
        0,
        [1; 4],
    )
}

#[derive(Clone, Copy)]
enum Work {
    Synthetic,
    Tile,
    #[cfg(feature = "native-head")]
    Head,
}

fn build_packets(work: Work, _limit: Option<u32>, mocs: u32, _panels: [u32; 4]) -> Vec<u32> {
    // TGL PRM Vol.2a pp.1138–1151,1274–1283 and Vol.14 pp.8–10.
    // The SBA is set in 3D mode. Each pipeline transition is preceded by
    // its stalling flush. Depth flush is paired with the TGL depth stall WA.
    const STALL: u32 = 1 << 20;
    const DC: u32 = 1 << 5;
    const RT: u32 = 1 << 12;
    const DEPTH: u32 = (1 << 13) | 1;
    const CLEAR: u32 = 1 << 16;
    const INVALIDATE: u32 = (1 << 29) | (1 << 18) | (1 << 11) | (1 << 10) | (1 << 3) | (1 << 2);
    const SELECT_3D: u32 = 0x6904_0300;
    const SELECT_GPGPU: u32 = 0x6904_0302;
    fn control(stream: &mut Vec<u32>, hdc: bool, flags: u32) {
        stream.extend_from_slice(&[
            0x7a00_0004 | (u32::from(hdc) << 9),
            STALL | flags,
            0,
            0,
            0,
            0,
        ]);
    }
    fn mark(stream: &mut Vec<u32>, n: usize) {
        // MI_STORE_DATA_IMM only targets the four progress words, disjoint
        // from the shader's result range 128 bytes into this page.
        stream.extend_from_slice(&[0x1040_0002, gpu(RESULTS) + n as u32 * 4, 0, MARKS[n]]);
    }
    let (count, offset, bound, instructions, constants) = match work {
        Work::Synthetic => (1, IDD, gpu(RESULTS + 1), 0x2001, 2),
        Work::Tile => (3, tile::IDD_BASE, gpu(tile::SCALES + 1), 0x3001, 2),
        #[cfg(feature = "native-head")]
        Work::Head => (
            head::SLOTS,
            head::DESCRIPTORS,
            head::BOUND,
            0x2001,
            head::SLOTS,
        ),
    };
    let (dynamics, code, instructions) = (0x1001, CODE, instructions);
    #[cfg(feature = "native-speed")]
    let (dynamics, code, instructions) = if matches!(work, Work::Head) {
        (0x3001, STATE + 3, 0x5001)
    } else {
        (dynamics, code, instructions)
    };
    let mut p = Vec::with_capacity(352);
    mark(&mut p, 0);
    control(&mut p, true, RT | DC | DEPTH);
    p.push(SELECT_3D);
    control(&mut p, true, RT | DC);
    // TGL PRM 2a pp.1266–8 and Vol.14. Program the context in 3D mode,
    // after the stalling HDC flush. Force non-coherent for *all* stream
    // presets, including the FF control. Mask only DW1 bits 4:3.
    #[cfg(feature = "native-stream")]
    if matches!(work, Work::Head) {
        p.extend_from_slice(&[0x6105_0000, 0x0018_0010]);
    }
    // STATE_BASE_ADDRESS. Stateless A32 addresses are absolute offsets
    // from base 0. Constrain the general state size and each other heap.
    p.extend_from_slice(&[
        0x6101_0014,
        1,
        0,
        mocs << 17,
        gpu(STATE) | 1,
        0,
        gpu(STATE) | 1,
        0,
        gpu(STATE) | 1,
        0,
        gpu(code) | 1,
        0,
        bound | 1,
        dynamics,
        0x1001,
        instructions,
        0,
        0,
        0,
        0,
        0,
        0,
    ]);
    control(&mut p, false, INVALIDATE);
    control(&mut p, true, RT | DC | DEPTH);
    p.push(SELECT_GPGPU);
    control(&mut p, true, DC);
    mark(&mut p, 1);
    #[cfg(feature = "native-speed")]
    if matches!(work, Work::Head) {
        head::speed::walkers(&mut p, _limit, _panels);
        p.push(SELECT_3D);
        control(&mut p, true, RT | DC);
        mark(&mut p, 3);
        p.resize(p.len().next_multiple_of(16), 0);
        return p;
    }
    // MEDIA_VFE_STATE, CURBE_LOAD and INTERFACE_DESCRIPTOR_LOAD. No scratch
    // or SLM is used. 64 is the minimum supported maximum thread count.
    p.extend_from_slice(&[
        0x7000_0007,
        0,
        0,
        (63 << 16) | (1 << 8),
        0,
        (2 << 16) | constants,
        0,
        0,
        0,
    ]);
    p.extend_from_slice(&[0x7001_0002, 0, constants * 32, CURBE as u32]);
    p.extend_from_slice(&[0x7002_0002, 0, 32 * count, offset as u32]);
    mark(&mut p, 2);
    // GPGPU_WALKER, one SIMD8 thread in each group. Throw away
    // media state only after the last consumer of the shared IDD table.
    #[cfg(feature = "native-head")]
    let stamp = |p: &mut Vec<u32>, index: u32| {
        // PRM 2a p.1144 post-sync TIMESTAMP, PPGTT, aligned 64-bit store.
        // A separate stalling HDC flush precedes each timestamp.
        p.extend_from_slice(&[
            0x7a00_0004,
            STALL | (3 << 14),
            gpu(RESULTS) + 128 + 8 * index,
            0,
            0,
            0,
        ]);
    };
    #[cfg(feature = "native-head")]
    if matches!(work, Work::Head) {
        stamp(&mut p, 0);
    }
    for step in 0..count {
        let (id, groups) = match work {
            #[cfg(feature = "native-head")]
            Work::Head => (head::ORDER[step as usize] as u32, 18992),
            _ => (step, if step == 1 { 128 } else { 2 }),
        };
        p.extend_from_slice(&[
            0x7105_000d,
            id,
            0,
            0,
            0,
            0,
            0,
            groups,
            0,
            0,
            1,
            0,
            1,
            0xff,
            0xff,
        ]);
        p.extend_from_slice(&[0x7004_0000, (1 << 7) | id]);
        control(&mut p, true, DC | if step + 1 == count { CLEAR } else { 0 });
        #[cfg(feature = "native-head")]
        if matches!(work, Work::Head) {
            stamp(&mut p, step + 1);
        }
    }
    p.push(SELECT_3D);
    control(&mut p, true, RT | DC);
    mark(&mut p, 3);
    while p.len() % 16 != 0 {
        p.push(0);
    }
    p
}

impl Image {
    pub(in crate::igpu) fn enable_eu(&mut self, data: Option<&[u8]>) -> Result<()> {
        if self.window.addr() != STRIP || self.eu.is_some() {
            return Err("eu-window");
        }
        #[cfg(feature = "native-head")]
        if self.full {
            return Err("eu-window");
        }
        let project = data.is_some();
        let packet = packets(project);
        let offset = COMMANDS * PAGE_WORDS + self.tail as usize / 4;
        let end = offset + packet.len();
        if end + 32 > OUTPUT * PAGE_WORDS || offset / PAGE_WORDS != (end - 1) / PAGE_WORDS {
            return Err("eu-size");
        }
        let model = data.map(eu_tile::fixture).transpose()?;
        let mut expected = Expected::new();
        tables(self, project);
        payload(&mut self.words);
        if let Some((input, reference)) = model {
            tile::install(&mut self.words, &input);
            expected.1 = Some(reference);
        }
        self.words[offset..end].copy_from_slice(&packet);
        self.tail += (packet.len() * 4) as u32;
        self.words[(CONTEXT + 1) * PAGE_WORDS + 7] = self.tail;
        self.eu = Some(expected);
        Ok(())
    }
}
