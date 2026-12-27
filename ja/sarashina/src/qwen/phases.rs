//! Phase boundaries in the single-core polled firmware. Do not add these
//! times to d_ff/d_down: these are subintervals of the same operations.
#[cfg(any(feature = "qwen-phases", test))]
use super::{D, F};

#[cfg(any(feature = "qwen-phases", test))]
pub(super) fn panel(cols: usize, rows: usize, up: bool) -> Option<usize> {
    match (cols, rows, up) {
        (D, 4608, false) => Some(1),
        (D, 4608, true) => Some(2),
        (F, 128, _) => Some(3),
        (F, 768, _) => Some(4),
        _ => None,
    }
}

#[cfg(feature = "qwen-phases")]
pub(crate) type Panels = [[[u64; 5]; 5]; 2];

#[cfg(any(feature = "qwen-phases", test))]
fn add(row: &mut [u64; 5], stamps: [u32; 5]) {
    row[0] += 1;
    for (out, pair) in row[1..].iter_mut().zip(stamps.windows(2)) {
        *out += pair[1].wrapping_sub(pair[0]) as u64;
    }
}

#[cfg(all(target_os = "none", feature = "qwen-phases"))]
static mut PARTS: Panels = [[[0; 5]; 5]; 2];

#[cfg(all(target_os = "none", feature = "qwen-phases"))]
pub(super) fn job(width: usize, kind: usize, stamps: [u32; 5]) {
    // Only the synchronous inference loop touches PARTS, never an interrupt.
    if (1..=2).contains(&width) {
        unsafe {
            add(&mut PARTS[width - 1][kind], stamps);
        }
    }
}

#[cfg(all(target_os = "none", feature = "qwen-phases"))]
pub(crate) fn reset() {
    unsafe {
        PARTS = [[[0; 5]; 5]; 2];
    }
}
#[cfg(all(target_os = "none", feature = "qwen-phases"))]
pub(crate) fn panels() -> Panels {
    unsafe { PARTS }
}

// Rows are positions 1..64, 65..128, 129.. of the post-first sequence.
// A pair belongs to the region in which the first position was evaluated.
#[derive(Default)]
pub(crate) struct Ranges(pub [[[u64; 2]; 3]; 3]);

impl Ranges {
    pub fn record(&mut self, first: usize, kind: usize, us: u64) {
        debug_assert!(first > 0);
        let row = &mut self.0[((first - 1) / 64).min(2)][kind];
        row[0] += 1;
        row[1] += us;
    }

    #[cfg(any(target_os = "none", test))]
    pub fn finish(&mut self, count: usize, queued: Option<u64>) {
        if let Some(us) = queued {
            self.record(count - 1, 1, us);
        }
    }
}

// Read the already accumulated section timers without adding timer
// calls. The two parts of a hit belong to ONE forward pass.
#[cfg(feature = "qwen-budget")]
#[derive(Default)]
pub(crate) struct Budget {
    prior: [u64; 8],
    pending: Option<[u64; 8]>,
    pub by_kind: [[u64; 8]; 3],
}

#[cfg(feature = "qwen-budget")]
impl Budget {
    fn add(&mut self, kind: usize, delta: [u64; 8]) {
        for (dest, value) in self.by_kind[kind].iter_mut().zip(delta) {
            *dest += value;
        }
    }

    pub fn record(&mut self, sums: [u64; 8], tried: bool, hit: bool) {
        let delta = core::array::from_fn(|i| sums[i] - self.prior[i]);
        self.prior = sums;
        // A rejection may be followed immediately by another proposal.
        if let Some(saved) = self.pending.take() {
            self.add(if hit { 2 } else { 1 }, saved);
        }
        if tried {
            self.pending = Some(delta);
        } else {
            self.add(if hit { 2 } else { 0 }, delta);
        }
    }

    pub fn finish(mut self) -> [[u64; 8]; 3] {
        if let Some(last) = self.pending.take() {
            self.add(1, last);
        }
        self.by_kind
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[cfg(feature = "qwen-budget")]
    #[test]
    fn budget_assigns_retries_pending_end_and_cached_result() {
        let mut b = Budget::default();
        for (total, tried, hit) in [
            (3, false, false),
            (10, true, false),
            (20, true, false),
            (21, false, true),
            (36, true, false),
            (38, false, false),
            (45, true, false),
        ] {
            b.record([total; 8], tried, hit);
        }
        assert_eq!(b.finish(), [[5; 8], [29; 8], [11; 8]]);
    }

    #[test]
    fn timer_wrap_and_bins() {
        let mut row = [0; 5];
        add(&mut row, [u32::MAX - 4, u32::MAX, 2, 7, 17]);
        assert_eq!(row, [1, 4, 3, 5, 10]);
        let mut m = Ranges::default();
        for pos in [1, 64, 65, 128, 129, 4095] {
            m.record(pos, 2, 100);
        }
        for row in m.0 {
            assert_eq!(row, [[0, 0], [0, 0], [2, 200]]);
        }
        m.finish(1, None);
        m.finish(65, Some(31));
        m.finish(66, Some(27));
        assert_eq!(m.0[0][1], [1, 31]);
        assert_eq!(m.0[1][1], [1, 27]);
        assert_eq!(panel(D, 4608, true), Some(2));
        assert_eq!(panel(F, 128, false), Some(3));
        assert_eq!(panel(D, D, false), None);
    }
}
