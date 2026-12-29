//! One weight copy, no dynamic code selection. Only the last condition
//! computes the actual projection. The others probe repeated memory reads.
use super::*;

pub(in crate::igpu) const SLOTS: u32 = 32;
pub(in crate::igpu) const BOUND: u32 = 0x23a0_0000;
pub(super) const RESULT_SKIP: usize = 5;
pub(super) const KERNELS: [Kernel; 1] = [Kernel {
    offset: 0,
    code: &sweep_words::SWEEP,
}];
pub(super) const SEQUENCE: [usize; 32] = {
    let mut out = [0; 32];
    let mut i = 0;
    while i < out.len() {
        let pos = i / 8;
        let kind = if pos % 2 == 0 { i % 8 } else { 7 - i % 8 };
        out[i] = 4 * kind + pos;
        i += 1;
    }
    out
};

pub(super) const fn case(slot: usize) -> Case {
    let (name, mask) = [
        ("fold16", 15),
        ("fold64", 63),
        ("fold128", 127),
        ("fold256", 255),
        ("fold512", 511),
        ("fold1024", 1023),
        ("fold4096", 4095),
        ("stripe", u32::MAX),
    ][slot / 4];
    Case {
        name,
        width: 1,
        first: slot,
        position: slot % 4,
        kernel: 0,
        argument: slot,
        limit: THREADS,
        threads: 8,
        simd: 16,
        panels: 1,
        panel_mask: mask,
    }
}
