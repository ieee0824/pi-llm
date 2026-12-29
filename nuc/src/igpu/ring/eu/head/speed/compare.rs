//! The 40 single-position dispatches run on the original development fixture.
use super::*;
pub(in crate::igpu) const SLOTS: u32 = 40;
pub(in crate::igpu) const BOUND: u32 = 0x12a0_0000;
pub(super) const RESULT_SKIP: usize = 1;
const PER_INPUT: usize = SLOTS as usize / 4;

// Conditions are numbered by the plan. Slot = condition * 4 + position.
// Reverse the order between positions to expose monotone drift.
pub(super) const SEQUENCE: [usize; SLOTS as usize] = {
    let mut out = [0; SLOTS as usize];
    let mut i = 0;
    while i < out.len() {
        let pos = i / PER_INPUT;
        let j = i % PER_INPUT;
        let case = if pos % 2 == 0 { j } else { PER_INPUT - 1 - j };
        out[i] = case * 4 + pos;
        i += 1;
    }
    out
};

pub(super) const KERNELS: [Kernel; 7] = [
    Kernel {
        offset: 0,
        code: &head_words::BYTE,
    },
    Kernel {
        offset: 2048,
        code: &speed_words::GROUP8,
    },
    Kernel {
        offset: 4096,
        code: &speed_words::XOR8,
    },
    Kernel {
        offset: 6144,
        code: &speed_words::WIDE16,
    },
    Kernel {
        offset: 8192,
        code: &speed_words::BLOCK16,
    },
    Kernel {
        offset: 12288,
        code: &speed_words::PIPE16,
    },
    Kernel {
        offset: 16384,
        code: &speed_words::PAIR32,
    },
];

pub(super) const fn case(slot: usize) -> Case {
    let (name, kernel) = [
        ("base64", 0),
        ("base336", 0),
        ("group8", 1),
        ("hot8", 1),
        ("xor8", 2),
        ("wide16", 3),
        ("block16", 4),
        ("hot16", 4),
        ("pipe16", 5),
        ("pair32", 6),
    ][slot / 4];
    Case {
        name,
        first: slot,
        position: slot % 4,
        width: 1,
        argument: if slot < 8 { slot } else { slot - 8 },
        kernel,
        limit: if slot < 4 { 64 } else { THREADS },
        threads: match kernel {
            0 => 1,
            6 => 4,
            _ => 8,
        },
        simd: if kernel < 3 { 8 } else { 16 },
        panels: if kernel == 6 { 2 } else { 1 },
        panel_mask: if matches!(slot / 4, 3 | 7) {
            15
        } else {
            u32::MAX
        },
    }
}

// Independent reference for the data-movement control. Fold weight words
// once per row, and the 3 activation columns once per lane and position.
pub(in crate::igpu) fn checksums(packed: &[u8], x: &[u8]) -> [Vec<u32>; 5] {
    let mut out: [Vec<u32>; 5] = core::array::from_fn(|i| vec![0; if i == 0 { ROWS } else { 8 }]);
    for (panel, dst) in packed.chunks_exact(20480).zip(out[0].chunks_exact_mut(16)) {
        for (i, v) in panel.chunks_exact(4).enumerate() {
            dst[i % 16] ^= u32::from_le_bytes(v.try_into().unwrap());
        }
    }
    for (input, dst) in x.chunks_exact(8192).zip(&mut out[1..]) {
        for (i, v) in input[..64 * 96].chunks_exact(4).enumerate() {
            dst[i % 8] ^= u32::from_le_bytes(v.try_into().unwrap());
        }
    }
    out
}
