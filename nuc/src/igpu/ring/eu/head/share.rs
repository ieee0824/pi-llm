//! Compiled choices for the same 28 dispatches and 52 destinations.
//! A workgroup always covers exactly 128 rows. A sharing thread consumes
//! two or four adjacent panels and uses fewer local IDs in that group.
use super::{reuse_words, speed_words, PAGE};
#[path = "share_words.rs"]
mod words;
use words::*;

type Codes = [&'static [u32]; 4];

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub(in crate::igpu) struct Mode(usize);

struct Plan {
    name: &'static str,
    panels: [u32; 4],
    code: Codes,
}

const ORIGINAL: Codes = [
    &speed_words::BLOCK16,
    &reuse_words::BATCH2,
    &reuse_words::BATCH3,
    &reuse_words::BATCH4,
];
const BOTH: Codes = [&S1P2T, &S2P2T, &S3P2T, &S4P2T];
// The 64-row programs are too large to map all four together. Keep the
// control kernel in the other two slots and never map a sixth code page.
#[rustfmt::skip]
const PLANS: [Plan; 11] = [
    Plan {name: "original", panels: [1; 4], code: ORIGINAL},
    Plan {name: "ratedcompact", panels: [1; 4], code: [&S1P1T, &S2P1T, &S3P1T, &S4P1T]},
    Plan {name: "ratedpair", panels: [2; 4], code: [&S1P2, &S2P2, &S3P2, &S4P2]},
    Plan {name: "ratedboth", panels: [2; 4], code: BOTH},
    Plan {name: "ratedjoin", panels: [1; 4], code: [&S1P1J, &S2P1J, &S3P1J, &S4P1J]},
    Plan {name: "ratedjoinx", panels: [1; 4], code: [&S1P1TJ, &S2P1TJ, &S3P1TJ, &S4P1TJ]},
    Plan {name: "ratedouter", panels: [4,1,1,4], code: [&S1P4, ORIGINAL[1], ORIGINAL[2], &S4P4]},
    Plan {name: "ratedouterx", panels: [4,1,1,4], code: [&S1P4T, ORIGINAL[1], ORIGINAL[2], &S4P4T]},
    Plan {name: "ratedinner", panels: [1,4,4,1], code: [ORIGINAL[0], &S2P4, &S3P4, ORIGINAL[3]]},
    Plan {name: "ratedinnerx", panels: [1,4,4,1], code: [ORIGINAL[0], &S2P4T, &S3P4T, ORIGINAL[3]]},
    Plan {name: "ratedboth112", panels: [2; 4], code: BOTH},
];

impl Mode {
    pub(in crate::igpu) fn named(s: &str) -> Option<Self> {
        (1..PLANS.len()).find(|&i| PLANS[i].name == s).map(Self)
    }

    pub(in crate::igpu) const fn name(self) -> &'static str {
        PLANS[self.0].name
    }

    pub(in crate::igpu) const fn panels(self) -> [u32; 4] {
        PLANS[self.0].panels
    }

    pub(super) const fn code(self) -> Codes {
        PLANS[self.0].code
    }

    pub(super) const fn offsets(self) -> [usize; 4] {
        let mut offsets = [0; 4];
        let mut end = 0;
        let mut i = 0;
        while i < 4 {
            offsets[i] = if self.0 == 0 { i * PAGE } else { end };
            assert!(offsets[i] >= end && offsets[i] % 64 == 0);
            end = (offsets[i] + self.code()[i].len() * 4 + 128).next_multiple_of(64);
            assert!(end <= 5 * PAGE);
            i += 1;
        }
        offsets
    }
}

const _: () = {
    let mut i = 0;
    while i < PLANS.len() {
        Mode(i).offsets();
        let mut n = 0;
        while n < 4 {
            let p = Mode(i).panels()[n];
            assert!(p == 1 || p == 2 || p == 4);
            n += 1;
        }
        i += 1;
    }
};
