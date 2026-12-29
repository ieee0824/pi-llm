//! Bounded greedy verification. A proposal never supplies output bytes,
//! logits or the contents of the next request's prompt cache.
use crate::{
    accel::Matrix,
    net::{Prediction, VOCAB},
    target::Target,
    text::PIECES,
};
use alloc::vec::Vec;

pub(super) const ROWS: usize = 8;
const _: () = assert!(ROWS <= crate::BATCH);

// Search only tokens already known to this request. Prefer the most recent
// longest match. A unique short suffix gets at most a single follower.
pub(super) fn copy(ids: &[usize], out: &mut [usize]) -> usize {
    if ids.len() < 3 || out.is_empty() {
        return 0;
    }
    let last = ids.len() - 1;
    let mut best = 0;
    let mut start = 0;
    let mut ambiguous = false;
    for j in (1..last).rev() {
        if ids[j] != ids[last] || ids[j - 1] != ids[last - 1] {
            continue;
        }
        let mut n = 2;
        while n <= j && n < 16 && ids[j - n] == ids[last - n] {
            n += 1;
        }
        if n > best {
            best = n;
            start = j + 1;
            ambiguous = false;
            if n == 16 {
                break;
            }
        } else if n == best && ids[start] != ids[j + 1] {
            ambiguous = true;
        }
    }
    if best < 2 || (best == 2 && ambiguous) {
        return 0;
    }
    let limit = match best {
        2 => 1,
        3 => 3,
        _ => out.len(),
    };
    let mut used = 0;
    for (dest, &id) in out.iter_mut().take(limit).zip(&ids[start..]) {
        // Don't copy through a chat role boundary or a reserved token.
        if id >= 151643 {
            break;
        }
        *dest = id;
        used += 1;
    }
    used
}

#[derive(Default)]
pub(super) struct Window {
    scores: Vec<f32>,
    // Index zero is returned immediately. Later rows are available only
    // after all preceding candidates match, and only until the first miss.
    ready: [Option<Prediction>; ROWS],
    pub row: usize,
    verified: usize,
}

impl Window {
    pub fn take(&mut self) -> Option<Prediction> {
        if self.row == self.verified {
            return None;
        }
        self.row += 1;
        self.ready[self.row].take()
    }

    pub fn reset(&mut self) {
        self.row = 0;
        self.verified = 0;
    }

    pub fn score(
        &mut self,
        target: &mut Target<'_>,
        embed: Matrix<'_>,
        norm: &[f32],
        guesses: &[usize],
        rank: impl FnMut(&[f32]) -> Prediction,
    ) -> Result<Prediction, &'static str> {
        let n = (guesses.len() + 1) * VOCAB;
        if self.scores.len() < n {
            self.scores
                .try_reserve_exact(n - self.scores.len())
                .map_err(|_| "memory")?;
            self.scores.resize(n, 0.);
        }
        target.score_rows(embed, norm, &mut self.scores[..n]);
        #[cfg(target_os = "uefi")]
        if embed.aux_failed() {
            return Err("ERROR aux matrix");
        }
        Ok(self.verify_by(guesses, rank))
    }

    #[cfg(test)]
    fn verify(&mut self, guesses: &[usize]) -> Prediction {
        self.verify_by(guesses, Prediction::reference)
    }

    fn verify_by(
        &mut self,
        guesses: &[usize],
        mut rank: impl FnMut(&[f32]) -> Prediction,
    ) -> Prediction {
        self.reset();
        let first = rank(&self.scores[..PIECES]);
        let mut winner = first.best;
        for (j, &id) in guesses.iter().enumerate() {
            // Never inspect an output from a rejected KV row, even if that
            // row happens to predict the next draft token correctly.
            if winner != id || matches!(winner, 151643 | 151645) {
                break;
            }
            let row = j + 1;
            let p = rank(&self.scores[row * VOCAB..][..PIECES]);
            winner = p.best;
            self.ready[row] = Some(p);
            self.verified = row;
        }
        first
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn causal_copy_never_crosses_roles_or_limit() {
        let mut tmp = [0; 7];
        assert_eq!(copy(&[1, 2, 3, 4, 5, 151645, 6, 1, 2, 3], &mut tmp), 2);
        assert_eq!(&tmp[..2], &[4, 5]);
        assert_eq!(copy(&[3, 4, 5, 3, 4, 6, 3, 4], &mut tmp), 0);
        assert_eq!(copy(&[1, 2, 3, 4, 5, 6, 7, 1, 2, 3], &mut tmp[..1]), 1);
        assert_eq!(tmp[0], 4);
        assert_eq!(copy(&[1, 2, 3, 4, 5, 6, 7, 1, 2, 3], &mut []), 0);
        assert_eq!(copy(&[1, 2], &mut tmp), 0);
    }

    #[test]
    fn only_the_verified_prefix_becomes_visible() {
        let mut w = Window::default();
        w.scores = vec![-2.; ROWS * VOCAB];
        for j in 0..ROWS {
            let r = &mut w.scores[j * VOCAB..][..VOCAB];
            r[100 + j] = 3.;
            r[200 + j] = 1.;
            r[PIECES] = 100.; // padding must not win
        }
        for n in 1..ROWS {
            for accepted in 0..=n {
                let mut ids = core::array::from_fn::<_, ROWS, _>(|j| 100 + j);
                if accepted < n {
                    ids[accepted] = 42;
                }
                let p = w.verify(&ids[..n]);
                assert_eq!((p.best, p.second), (100, 200));
                for j in 1..=accepted {
                    let p = w.take().unwrap();
                    assert_eq!(
                        (p.best, p.second, p.score.to_bits(), p.runner.to_bits()),
                        (100 + j, 200 + j, 3f32.to_bits(), 1f32.to_bits())
                    );
                }
                assert!(w.take().is_none());
                assert_eq!(w.row, accepted);
            }
        }
        w.scores[VOCAB + 151645] = 4.;
        w.verify(&[100, 151645, 102]);
        assert_eq!(w.take().unwrap().best, 151645);
        assert!(w.take().is_none());
        w.reset();
        assert_eq!(w.row, 0);
    }
}
