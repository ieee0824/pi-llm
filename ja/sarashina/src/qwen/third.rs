//! One extra proposal from the already committed token history. None of
//! the counters or lookup state survive the end of a greedy request.
use super::CTX;

#[derive(Default)]
pub(crate) struct Trial {
    pub ready: Option<(usize, usize)>,
    pub calls: [u32; 3],
    pub us: [u64; 3],
    left: usize,
    output: usize,
}

impl Trial {
    pub fn begin(&mut self, past: usize, guess: usize, first_ok: bool, second: usize) {
        assert!(self.left == 0 && self.ready.is_none());
        let both = first_ok && second == guess;
        if both {
            self.ready = Some((past + 2, guess));
        }
        self.output = 1 + usize::from(first_ok) + usize::from(both);
        self.left = self.output;
        self.calls[self.output - 1] += 1;
    }

    pub fn account(&mut self, elapsed_us: u64) {
        if self.left != 0 {
            self.us[self.output - 1] += elapsed_us;
            self.left -= 1;
        }
    }
}

fn eos(id: usize) -> bool {
    matches!(id, 151643 | 151645)
}

// Find the longest previous suffix of history + choice that has an
// observed follower. Break ties by recency. Only committed IDs may be
// examined. Even a perfect copy match still needs full model verification.
pub(super) fn propose(
    ids: &[usize],
    choice: usize,
    remaining: usize,
    broad: bool,
) -> Option<usize> {
    if remaining < 3 || ids.len() > CTX - 2 || ids.is_empty() || eos(choice) {
        return None;
    }
    let mut length = if broad { 0 } else { 2 };
    let mut next = None;
    for j in (0..ids.len() - 1).rev() {
        if ids[j] != choice {
            continue;
        }
        let mut n = 1;
        while n <= j && n < 12 && ids[j - n] == ids[ids.len() - n] {
            n += 1;
        }
        if n > length {
            next = Some(ids[j + 1]);
            length = n;
            if n == 12 {
                break;
            }
        }
    }
    next.or_else(|| broad.then_some(choice))
        .filter(|&v| !eos(v))
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn only_from_a_causal_suffix_and_with_room() {
        let ids = [3, 4, 5, 6, 4, 5, 7, 3, 4];
        assert_eq!(propose(&ids, 5, 3, false), Some(6));
        assert_eq!(propose(&ids, 5, 2, true), None);
        assert_eq!(propose(&ids, 151645, 9, true), None);
        assert_eq!(propose(&[3, 4, 5, 151643, 3, 4], 5, 4, false), None);
        assert_eq!(
            propose(&[3, 4, 5, 6, 3, 4, 5, 9, 3, 4], 5, 9, false),
            Some(9)
        );
        assert_eq!(propose(&[3, 4, 5, 6, 4], 5, 9, false), None);
        assert_eq!(propose(&[2], 2, 3, true), Some(2));
        assert_eq!(propose(&vec![1; CTX - 1], 1, 3, true), None);
        assert_eq!(propose(&vec![1; CTX - 2], 1, 3, true), Some(1));
    }
    #[test]
    fn reject_never_exposes_a_future_row() {
        let mut t = Trial::default();
        t.begin(21, 9, false, 9);
        t.account(100);
        assert_eq!(t.ready, None);
        t.begin(22, 9, true, 11);
        t.account(120);
        t.account(1);
        assert_eq!(t.ready, None);
        t.begin(24, 9, true, 9);
        for us in [121, 2, 5, 49] {
            t.account(us);
        }
        assert_eq!(t.ready, Some((26, 9)));
        assert_eq!(t.calls, [1, 1, 1]);
        assert_eq!(t.us, [100, 121, 128]);
    }
}
