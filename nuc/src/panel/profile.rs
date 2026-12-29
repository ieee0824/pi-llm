//! Optional per-request timing. Only the BSP touches this object. No AP
//! clocks are added, and all prefill projections are excluded.
use alloc::{format, string::String};
use core::fmt::Write;

#[derive(Default, Clone, Copy, Debug)]
pub struct Profile {
    start: u64,
    n: usize,
    first: u64,
    decode: u64,
    calls: [usize; 4],
    // Proposal including any extension, input conversion within the matrix
    // budget, rank, then token send. The conversion is not additive.
    aux_calls: [usize; 4],
    aux_ticks: [u64; 4],
    converted: usize,
    guards: usize,
    skipped: [usize; 2],
    pub(crate) heads: usize,
    pub(crate) signature: u64,
    // GQA wall time on the BSP, including RoPE, KV writes, the fork/join
    // (if any) and the per-group state guards. First column is prefill.
    attention_calls: [usize; 2],
    attention_ticks: [u64; 2],
    ids: [u32; 3],
    peer: u32,
    // QKV, attention output, gate+up, down, vocabulary.
    ticks: [[u64; 5]; 4],
}

impl Profile {
    pub(crate) fn new(start: u64) -> Self {
        Self {
            start,
            ..Self::default()
        }
    }

    pub(crate) fn emitted(&mut self, now: u64) {
        self.n += 1;
        let elapsed = now.wrapping_sub(self.start);
        if self.n == 1 {
            self.first = elapsed;
        } else {
            self.decode = elapsed.wrapping_sub(self.first);
        }
    }

    pub(crate) fn add(&mut self, width: usize, rows: usize, cols: usize, pair: bool, ticks: u64) {
        if self.n == 0 || !(1..=4).contains(&width) {
            return;
        }
        let at = match (rows, cols, pair) {
            (2560, 2048, false) => 0,
            (2048, 2048, false) => 1,
            (11008, 2048, true) => 2,
            (2048, 11008, false) => 3,
            (151936, 2048, false) => 4,
            _ => return,
        };
        self.calls[width - 1] += 1;
        self.ticks[width - 1][at] += ticks;
    }

    pub(crate) fn aux(&mut self, index: usize, elapsed: u64) {
        if self.n > 0 {
            self.aux_calls[index] += 1;
            self.aux_ticks[index] += elapsed;
        }
    }

    pub(crate) fn converted(&mut self, groups: usize, guards: usize, skipped: [usize; 2]) {
        if self.n > 0 {
            self.converted += groups;
            self.guards += guards;
            self.skipped[0] += skipped[0];
            self.skipped[1] += skipped[1];
        }
    }

    pub fn auxiliary(&self, bits: u16) -> String {
        let mut s = format!(
            "AUXSTATS {bits} {} {} {} {}",
            self.guards, self.heads, self.converted, self.signature
        );
        for n in self.aux_calls {
            write!(s, " {n}").unwrap();
        }
        for t in self.aux_ticks {
            write!(s, " {t}").unwrap();
        }
        if bits & 2 != 0 {
            write!(s, " {} {}", self.skipped[0], self.skipped[1]).unwrap();
        }
        s
    }

    pub(crate) fn gqa(&mut self, ticks: u64, ids: [u32; 3], sibling: Option<bool>) {
        let stage = usize::from(self.n > 0);
        self.attention_calls[stage] += 1;
        self.attention_ticks[stage] += ticks;
        self.ids = ids;
        self.peer = sibling.map_or(ids[0], |same| ids[1 + usize::from(same)]);
    }

    pub fn attention(&self) -> String {
        let [before, after] = self.attention_calls;
        let [prefill, decode] = self.attention_ticks;
        let [bsp, other, sibling] = self.ids;
        format!(
            "GQASTATS {bsp} {other} {sibling} {} {before} {after} {prefill} {decode}",
            self.peer
        )
    }

    pub fn report(&self) -> String {
        let mut s = format!("PAIRTIME {} {} {}", self.n, self.first, self.decode);
        for n in self.calls {
            write!(s, " {n}").unwrap();
        }
        for t in self.ticks.iter().flatten() {
            write!(s, " {t}").unwrap();
        }
        s
    }
}

#[test]
fn input_counts_exclude_prefill() {
    let mut p = Profile::new(0);
    p.converted(1, 1, [1, 0]);
    p.emitted(5);
    p.converted(200, 2, [7, 0]);
    p.converted(20, 1, [3, 1]);
    assert_eq!(
        p.auxiliary(18),
        "AUXSTATS 18 3 0 220 0 0 0 0 0 0 0 0 0 10 1"
    );
}

#[test]
fn include_only_continuation_aux_times() {
    let mut p = Profile::new(21);
    p.aux(1, 7);
    p.emitted(42);
    p.aux(1, 9);
    p.aux(3, 4);
    assert_eq!(p.auxiliary(16), "AUXSTATS 16 0 0 0 0 0 1 0 1 0 9 0 4");
}

#[test]
fn prefill_and_extra_emissions_are_not_jobs() {
    let mut p = Profile::new(100);
    p.add(2, 2048, 11008, false, 123);
    p.emitted(300);
    p.add(2, 2048, 11008, false, 7);
    p.add(2, 151936, 2048, false, 8);
    p.emitted(330);
    p.emitted(342);
    assert_eq!(p.calls, [0, 2, 0, 0]);
    assert_eq!(p.ticks[1], [0, 0, 0, 7, 8]);
    assert_eq!(p.report().split_whitespace().count(), 28);
    assert!(p.report().starts_with("PAIRTIME 3 200 42 0 2 0 0 "));
}

#[test]
fn attention_clock_keeps_prefill_separate_and_records_target() {
    for (peer, id) in [(None, 0), (Some(false), 2), (Some(true), 1)] {
        let mut profile = Profile::new(15);
        profile.gqa(12, [0, 2, 1], peer);
        profile.emitted(44);
        profile.gqa(19, [0, 2, 1], peer);
        profile.gqa(17, [0, 2, 1], peer);
        assert_eq!(
            profile.attention(),
            format!("GQASTATS 0 2 1 {id} 1 2 12 36")
        );
    }
}
