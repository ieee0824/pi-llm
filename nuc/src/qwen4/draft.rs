//! Prompt lookup for one greedy request. Only committed IDs enter the index.
//! Neither a cached conversation nor an unverified proposal can train it.
use super::{MAX_CTX, MAX_OUTPUT};
use alloc::{vec, vec::Vec};

const SPECIAL: u32 = 248044; // End of text and all chat/control IDs follow.
const BUCKETS: usize = 8192;
const VISITS: usize = 32;
const SUFFIX: usize = 32;
const NONE: ([u32; 3], usize) = ([0; 3], 0);

pub struct Draft {
    ids: Vec<u32>,
    // Linked lists of prior positions by final token. Hash collisions are
    // harmless because every match is checked against the actual IDs.
    head: Vec<usize>,
    prev: Vec<usize>,
    debt: usize,
    last_feedback: usize,
}

impl Draft {
    /// One bounded reply to a single request. Never accept a stale position,
    /// a partial verification group or a proposal without room for the bonus.
    pub fn offer(line: &str, pos: usize, remaining: usize) -> Option<([u32; 3], usize)> {
        let mut fields = line.strip_prefix("Q4 OFFER ")?.split(' ');
        let number = |s: &str| {
            (!s.is_empty() && s.bytes().all(|b| b.is_ascii_digit()))
                .then(|| s.parse::<u32>().ok())
                .flatten()
        };
        if number(fields.next()?)? as usize != pos {
            return None;
        }
        let mut ids = [0; 3];
        let mut n = 0;
        for word in fields {
            let id = number(word)?;
            if id as usize >= super::VOCAB {
                return None;
            }
            *ids.get_mut(n)? = id;
            n += 1;
        }
        (matches!(n, 0 | 1 | 3) && n < remaining).then_some((ids, n))
    }

    pub fn new(prompt: &[u32]) -> Self {
        let capacity = (prompt.len() + MAX_OUTPUT).min(MAX_CTX + 1);
        let mut this = Self {
            ids: Vec::with_capacity(capacity),
            head: vec![usize::MAX; BUCKETS],
            prev: Vec::with_capacity(capacity),
            debt: 0,
            last_feedback: 0,
        };
        for &id in prompt {
            this.push(id);
        }
        this
    }

    pub fn push(&mut self, id: u32) {
        let head = &mut self.head[id as usize % BUCKETS];
        self.prev.push(*head);
        *head = self.ids.len();
        self.ids.push(id);
    }

    /// A miss costs more than a hit saves. Let a run of misses increase the
    /// required suffix length, then relax it as new text becomes available.
    fn penalty(&self) -> usize {
        self.debt
            .saturating_sub((self.ids.len() - self.last_feedback) / 8)
    }

    pub fn feedback(&mut self, proposed: usize, accepted: usize) {
        if !matches!(proposed, 1 | 3) || accepted > proposed {
            return;
        }
        self.debt = (self.penalty() + 2 * (proposed - accepted))
            .saturating_sub(accepted)
            .min(6);
        self.last_feedback = self.ids.len();
    }

    /// Returns zero, one or three candidates. The budget includes the
    /// verifier's final prediction, even when all candidates are accepted.
    pub fn propose(&self, mode: u8, remaining: usize) -> ([u32; 3], usize) {
        if !matches!(mode, 1..=3) || remaining < 2 || self.ids.len() < 3 {
            return NONE;
        }
        let mut examples = [[SPECIAL; 3]; VISITS];
        let mut count = 0;
        let mut longest = 0;
        let mut end = self.prev[self.ids.len() - 1];
        // Bound the work even on a long run of identical padding tokens.
        for _ in 0..VISITS {
            if end == usize::MAX {
                break;
            }
            let prefix = &self.ids[..=end];
            let n = prefix
                .iter()
                .rev()
                .zip(self.ids.iter().rev())
                .take(SUFFIX)
                .take_while(|(a, b)| a == b && **a < SPECIAL)
                .count();
            end = self.prev[end];
            if n == 0 || n < longest {
                continue;
            }
            if n > longest {
                longest = n;
                count = 0;
            }
            let tail = &self.ids[prefix.len()..];
            let mut example = [SPECIAL; 3];
            // If the copy reaches the present, extend only established
            // short periods. Never look past the committed sequence.
            for (i, slot) in example.iter_mut().enumerate() {
                if i >= tail.len() && n < 2 * tail.len() {
                    break;
                }
                let id = tail[i % tail.len()];
                if id >= SPECIAL {
                    break;
                }
                *slot = id;
            }
            examples[count] = example;
            count += 1;
        }
        if count == 0 {
            return NONE;
        }

        // Prefer agreement on the first ID, then on the whole continuation.
        // A proposed triple must always occur as a unit, never as a splice.
        let options = &examples[..count];
        let votes = |x: &[u32; 3]| {
            let first = options.iter().filter(|y| x[0] == y[0]).count();
            let all = options.iter().filter(|&y| x == y).count();
            (first, all)
        };
        let &best = options.iter().rev().max_by_key(|x| votes(x)).unwrap();
        let (first, all) = votes(&best);
        if best[0] >= SPECIAL || 2 * first <= count {
            return NONE;
        }
        // A single token (often punctuation) is weak evidence by itself.
        if longest == 1 && (count < 3 || first != count) {
            return NONE;
        }
        let strict = mode == 3;
        let penalty = if strict { self.penalty() } else { 0 };
        if strict && (first != count || longest < 3 + penalty && !(count >= 2 && penalty == 0)) {
            return NONE;
        }
        let triple = mode != 1
            && remaining >= 4
            && best[2] < SPECIAL
            && longest >= 3
            && 2 * all > count
            && (!strict || (all == count && longest >= 5 + penalty));
        if triple {
            (best, 3)
        } else {
            ([best[0], 0, 0], 1)
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn external_offer_requires_position_budget_and_complete_group() {
        assert_eq!(Draft::offer("Q4 OFFER 4182", 4182, 2), Some(NONE));
        assert_eq!(
            Draft::offer("Q4 OFFER 1 248319", 1, 2),
            Some(([248319, 0, 0], 1))
        );
        assert_eq!(Draft::offer("Q4 OFFER 1 3 4 5", 1, 4), Some(([3, 4, 5], 3)));
        assert_eq!(Draft::offer("Q4 OFFER 1 3 4 5", 1, 3), None);
        assert_eq!(Draft::offer("Q4 OFFER 1 3", 1, 1), None);
        for bad in [
            "Q4 OFFER 0 3",
            "Q4 OFFER 1 3 4",
            "Q4 OFFER 1 0 1 2 3",
            "Q4 OFFER 1 248320",
            "Q4 OFFER 1 +3",
            "Q4 OFFER 1  3",
            "Q4 OFFER 1 2\nQUIT",
            "Q4 OFFER 1 ",
            "QUIT",
        ] {
            assert_eq!(Draft::offer(bad, 1, 8), None);
        }
    }

    #[test]
    fn causal_lookup_obeys_modes_and_budget() {
        let mut d = Draft::new(&[1, 2, 3, 4, 5, 6, 248046, 1, 2]);
        d.push(3);
        for mode in [0, 4, 255] {
            assert_eq!(d.propose(mode, 10), NONE);
        }
        assert_eq!(d.propose(1, 10), ([4, 0, 0], 1));
        assert_eq!(d.propose(2, 10), ([4, 5, 6], 3));
        for remaining in 0..=3 {
            assert_eq!(d.propose(2, remaining).1, usize::from(remaining >= 2));
        }
        // Feedback only affects the policy. A rejected candidate is never
        // inserted. A new request starts with no prior request history.
        d.feedback(3, 0);
        assert_eq!(d.propose(2, 10), ([4, 5, 6], 3));
        d.push(9);
        assert_eq!(d.propose(2, 10), NONE);
        assert_eq!(Draft::new(&[1, 2, 3]).propose(2, 10), NONE);
    }

    #[test]
    fn only_longest_matches_vote_and_control_ids_stop_copies() {
        let proposal = |ids: &[u32]| Draft::new(ids).propose(2, 10);
        assert_eq!(proposal(&[2, 3, 4, 2, 3, 5, 2, 3]), NONE);
        assert_eq!(proposal(&[2, 3, 4, 2, 3, 4, 2, 3, 5, 2, 3]).0[0], 4);
        assert_eq!(
            proposal(&[1, 2, 3, 4, 5, 6, 2, 3, 7, 1, 2, 3]),
            ([4, 5, 6], 3)
        );
        for control in [248044, 248045, 248046, 248065, 248319] {
            assert_eq!(proposal(&[1, 2, 3, control, 7, 1, 2, 3]), NONE);
            assert_eq!(proposal(&[1, 2, 3, 4, control, 1, 2, 3]), ([4, 0, 0], 1));
        }
        assert_eq!(proposal(&[1, 2, 3, 4, 1, 2, 3 + BUCKETS as u32]), NONE);
    }

    #[test]
    fn low_acceptance_raises_threshold_then_recovers() {
        let mut d = Draft::new(&[1, 2, 3, 4, 5, 6, 7, 8, 1, 2, 3, 4, 5]);
        assert_eq!(d.propose(3, 4), ([6, 7, 8], 3));
        d.feedback(3, 0);
        assert_eq!(d.propose(3, 4), NONE);
        for _ in 0..2 {
            d.feedback(3, 3);
        }
        assert_eq!(d.propose(3, 4), ([6, 7, 8], 3));
        d.feedback(3, 0);
        for _ in 0..48 {
            d.push(9);
        }
        assert_eq!(d.penalty(), 0);
        assert_eq!(d.propose(3, 4), ([9; 3], 3));
    }
}
