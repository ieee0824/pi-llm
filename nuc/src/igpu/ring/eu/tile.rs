//! All A32 loads and stores in the two extra shaders are statically bounded.
//! Only the data pages below depend on the diagnostic sample.
use super::*;
use crate::panel::eu_tile::{Inputs, Reference};

pub(super) const DOTS: usize = 69;
pub(super) const TERMS: usize = 70;
const PAIRS: usize = 71;
const WEIGHTS: usize = 89;
pub(super) const SCALES: usize = 94;
const FACTORS: usize = INPUT * PAGE_WORDS + 128;
const SCORES: usize = RESULTS * PAGE_WORDS + 128;
pub(super) const IDD_BASE: usize = 256;
pub(super) const EXTRA: [usize; 9] = [DOTS, TERMS, PAIRS, CODE + 2, WEIGHTS, 90, 91, 92, SCALES];

const _: () = {
    assert!(CONTEXT + 64 < DOTS && PAIRS + 1 == COMMANDS);
    assert!(gpu(DOTS) == 0x7c5000 && gpu(TERMS) == 0x7c6000 && gpu(PAIRS) == 0x7c7000);
    assert!(gpu(WEIGHTS) == 0x7d9000 && gpu(SCALES) == 0x7de000);
    assert!(WEIGHTS + 4 == RESULTS && SCALES < PAGES - 1);
    assert!(words::TILE.len() * 4 <= PAGE && words::SUM.len() * 4 + 128 <= PAGE);
};

pub(super) fn install(mem: &mut [u32], input: &Inputs) {
    let idd = STATE * PAGE_WORDS + IDD_BASE / 4;
    for n in 0..3 {
        let start = idd + 8 * n;
        mem[start..start + 8].copy_from_slice(&[
            (n * PAGE) as u32,
            0,
            1 << 18,
            0,
            0,
            2 << 16,
            1,
            0,
        ]);
    }
    mem[(CODE + 1) * PAGE_WORDS..INPUT * PAGE_WORDS].fill(0);
    for (start, data) in [
        ((CODE + 1) * PAGE_WORDS, &words::TILE[..]),
        ((CODE + 2) * PAGE_WORDS, &words::SUM[..]),
        (WEIGHTS * PAGE_WORDS, &input.codes[..]),
        (SCALES * PAGE_WORDS, &input.scales[..]),
        (PAIRS * PAGE_WORDS, &input.pairs[..]),
        (FACTORS, &input.factors[..]),
    ] {
        mem[start..start + data.len()].copy_from_slice(data);
    }
}

pub(super) fn value(r: &Reference, i: usize) -> Option<u32> {
    match i / PAGE_WORDS {
        DOTS => Some(r.dots[i % PAGE_WORDS]),
        TERMS => Some(r.terms[i % PAGE_WORDS]),
        RESULTS if (SCORES..SCORES + 16).contains(&i) => Some(r.scores[i - SCORES]),
        _ => None,
    }
}

#[derive(Default, Debug)]
pub(in crate::igpu) struct Proof {
    pub matched: [u16; 3],
    pub crc: [u32; 2],
    pub scores: [u32; 16],
    pub first: Option<(usize, usize, u32, u32)>,
}

impl Proof {
    pub(super) fn capture(buf: &impl Buffer, r: &Reference) -> Self {
        let mut p = Self::default();
        for (k, (start, reference)) in [
            (DOTS * PAGE_WORDS, &r.dots[..]),
            (TERMS * PAGE_WORDS, &r.terms[..]),
            (SCORES, &r.scores[..]),
        ]
        .into_iter()
        .enumerate()
        {
            for (j, &expected) in reference.iter().enumerate() {
                let actual = buf.word(start + j);
                if k == 2 {
                    p.scores[j] = actual;
                } else {
                    p.crc[k] = crate::model::crc32(p.crc[k], &actual.to_le_bytes());
                }
                if actual == expected {
                    p.matched[k] += 1;
                } else if p.first.is_none() {
                    p.first = Some((k, j, expected, actual));
                }
            }
        }
        p
    }
}
