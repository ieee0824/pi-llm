//! 4 rounds of four single projections and 2-, 3-, 4-column kernels.
//! Optional eighth dispatch: one of those same inputs with striped weights.
//! Interleave the controls by reversing the dispatches every other round.
use super::*;

const EXTRA: usize = cfg!(feature = "native-stripe") as usize;
#[cfg(not(feature = "native-generate"))]
const PER_ROUND: usize = 7 + EXTRA;
// Generation never launches a single-, two- or three-position walker.
// Only four score slots are writable, at the same base as the reuse plan.
#[cfg(feature = "native-generate")]
pub(in crate::igpu) const SLOTS: u32 = 4;
#[cfg(feature = "native-generate")]
pub(in crate::igpu) const BOUND: u32 = 0x10e0_0000;
#[cfg(not(feature = "native-generate"))]
pub(in crate::igpu) const SLOTS: u32 = 52 + 4 * EXTRA as u32;
#[cfg(not(feature = "native-generate"))]
pub(in crate::igpu) const BOUND: u32 = if EXTRA == 1 { 0x23a0_0000 } else { 0x13e0_0000 };
pub(super) const RESULT_SKIP: usize = 5;
pub(super) const KERNELS: [Kernel; 4 + EXTRA] = [
    Kernel {
        offset: 0,
        code: &speed_words::BLOCK16,
    },
    Kernel {
        offset: 4096,
        code: &reuse_words::BATCH2,
    },
    Kernel {
        offset: 8192,
        code: &reuse_words::BATCH3,
    },
    Kernel {
        offset: 12288,
        code: &reuse_words::BATCH4,
    },
    #[cfg(feature = "native-stripe")]
    Kernel {
        offset: 16384,
        code: &stripe_words::STRIPE,
    },
];
#[cfg(feature = "native-generate")]
pub(super) const SEQUENCE: [usize; 1] = [0];
#[cfg(not(feature = "native-generate"))]
pub(super) const SEQUENCE: [usize; 4 * PER_ROUND] = {
    let mut out = [0; 4 * PER_ROUND];
    let mut i = 0;
    while i < out.len() {
        let round = i / PER_ROUND;
        let j = i % PER_ROUND;
        out[i] = round * PER_ROUND + if round % 2 == 0 { j } else { PER_ROUND - 1 - j };
        i += 1;
    }
    out
};

pub(super) const fn case(id: usize) -> Case {
    #[cfg(feature = "native-generate")]
    let (name, width, first, position, within) = {
        assert!(id == 0);
        ("batch4", 4, 0, 0, 6)
    };
    #[cfg(not(feature = "native-generate"))]
    let round = id / PER_ROUND;
    #[cfg(not(feature = "native-generate"))]
    let within = id % PER_ROUND;
    #[cfg(not(feature = "native-generate"))]
    let (name, width, first, position) = match within {
        0..=3 => ("solo", 1, round * 4 + within, within),
        4 => ("batch2", 2, 16 + round * 9, 0),
        5 => ("batch3", 3, 18 + round * 9, 0),
        6 => ("batch4", 4, 21 + round * 9, 0),
        #[cfg(feature = "native-stripe")]
        7 => ("stripe", 1, 52 + round, round),
        _ => panic!("invalid dispatch"),
    };
    Case {
        name,
        width,
        first,
        position,
        kernel: if within == 7 { 4 } else { width - 1 },
        argument: first,
        limit: THREADS,
        threads: 8,
        simd: 16,
        panels: 1,
        panel_mask: u32::MAX,
    }
}
