//! Causal two-position verification. Only accept a draft if the target
//! selects the proposed ID. A rejected second position is overwritten on
//! the next step. A Twin belongs to exactly one greedy request.
#[cfg(all(feature = "qwen-mid", feature = "qwen-mix"))]
compile_error!("choose exactly one source for draft inputs");
use super::{interrupted, vector, Matrix, Network, Prediction, CTX, D, VOCAB};

#[derive(Default)]
pub(crate) struct Twin {
    #[cfg(feature = "qwen-depth3")]
    pub third: third::Trial,
    ready: Option<(usize, usize)>,
    pub tries: usize,
    pub hits: usize,
    #[cfg(feature = "qwen-route")]
    runner: usize,
    #[cfg(feature = "qwen-route")]
    recent: route::Recent,
    #[cfg(all(target_os = "none", feature = "qwen-join"))]
    next_prediction: Option<Prediction>,
}

#[cfg(feature = "qwen-route")]
#[path = "route.rs"]
mod route;

#[cfg(feature = "qwen-depth3")]
#[path = "third.rs"]
mod third;

#[cfg(feature = "qwen-guide")]
#[path = "guide.rs"]
mod guide;

#[cfg(any(test, not(feature = "qwen-guide")))]
fn draft(hist: &[usize]) -> usize {
    for len in (1..=8.min(hist.len() - 1)).rev() {
        for end in (len..hist.len()).rev() {
            if hist[end - len..end] == hist[hist.len() - len..] {
                return hist[end];
            }
        }
    }
    hist[hist.len() - 1]
}

// Search only the prefix of this request. Prefer longer contexts,
// then the most recent follower. Never treat a lookup as an output.
#[cfg(any(test, all(feature = "qwen-copy", not(feature = "qwen-route"))))]
fn previous(hist: &[usize]) -> Option<usize> {
    if hist.len() < 4 {
        return None;
    }
    let last = *hist.last()?;
    let mut best = 2;
    let mut found = None;
    for i in (2..hist.len() - 1).rev() {
        if hist[i] != last {
            continue;
        }
        let mut n = 1;
        while n <= i && n < 12 && hist[i - n] == hist[hist.len() - 1 - n] {
            n += 1
        }
        if n > best {
            best = n;
            found = Some(hist[i + 1]);
            if n == 12 {
                break;
            }
        }
    }
    found
}

impl Twin {
    pub(crate) fn next(
        &mut self,
        net: &mut Network,
        file: &[u8],
        ids: &[usize],
        more: bool,
        #[cfg(feature = "qwen-depth3")] remaining: usize,
        #[cfg(feature = "qwen-penalty")] _repeat: (super::penalty::Rule, &[usize]),
        mut progress: impl FnMut(usize),
    ) -> Option<Prediction> {
        let past = ids.len() - 1;
        // Include accepted second positions, even though they do not
        // launch another verification. The next call needs this state.
        #[cfg(feature = "qwen-route")]
        let near = self.recent.observe(ids, &net.a[..D]);
        let mut b = &file[64..];
        let embed = Matrix::read(&mut b, VOCAB, D);
        let norm = vector(&mut b, D);
        #[cfg(all(target_os = "none", feature = "qwen-depth3"))]
        if self.ready.is_none() {
            if let Some(pair) = self.third.ready.take() {
                assert_eq!(pair, (past, ids[past]));
                net.clock.mark(8);
                for l in [6, 12, 18, 24] {
                    progress(l);
                }
                if interrupted() {
                    return None;
                }
                self.hits += 1;
                // The lookup table only now contains the committed second
                // guess, so only now may it be used to score row three.
                return net.predict(embed, norm, 2);
            }
        }
        if let Some(pair) = self.ready.take() {
            assert_eq!(pair, (past, ids[past]));
            net.clock.mark(8);
            // Both positions completed all layers on the previous call.
            // Only now may the host see progress for this accepted row.
            for l in [6, 12, 18, 24] {
                progress(l);
            }
            if interrupted() {
                return None;
            }
            self.hits += 1;
            #[cfg(all(target_os = "none", feature = "qwen-join"))]
            if let Some(p) = self.next_prediction.take() {
                net.a.copy_within(D..2 * D, 0);
                #[cfg(any(feature = "qwen-mid", feature = "qwen-mix"))]
                net.tap.copy_within(D..2 * D, 0);
                return Some(p);
            }
            return net.predict(embed, norm, 1);
        }
        if !more || ids.len() == CTX {
            return net.advance(file, past, &ids[past..], true, progress);
        }
        #[cfg(not(feature = "qwen-guide"))]
        let choice = draft(ids);
        #[cfg(feature = "qwen-route")]
        let candidate = guide::select(
            &net.a[..D],
            embed,
            ids,
            self.runner,
            near,
            #[cfg(feature = "qwen-penalty")]
            &net.index.penalty[0],
            #[cfg(feature = "qwen-route-price")]
            (_repeat.0.hundredths > 100, _repeat.1.len()),
        );
        #[cfg(all(feature = "qwen-guide", not(feature = "qwen-route")))]
        let candidate = {
            #[cfg(any(feature = "qwen-mid", feature = "qwen-mix"))]
            let state = &net.tap[..D];
            #[cfg(not(any(feature = "qwen-mid", feature = "qwen-mix")))]
            let state = &net.a[..D];
            guide::suggest(state, embed, ids[past], ids.len())
        };
        #[cfg(all(feature = "qwen-copy", not(feature = "qwen-route")))]
        let candidate = if candidate.is_none() && !interrupted() {
            previous(ids)
        } else {
            candidate
        };
        #[cfg(feature = "qwen-guide")]
        let choice = match candidate {
            Some(t) => t,
            None if interrupted() => return None,
            None => return net.advance(file, past, &ids[past..], true, progress),
        };
        self.tries += 1;
        #[cfg(all(target_os = "none", feature = "qwen-depth3"))]
        let proposal = if crate::accel::active() {
            third::propose(ids, choice, remaining, cfg!(feature = "qwen-try3"))
        } else {
            None
        };
        #[cfg(all(target_os = "none", feature = "qwen-depth3"))]
        if let Some(z) = proposal {
            self.tries += 1;
            crate::accel::with_three(|| {
                net.advance(file, past, &[ids[past], choice, z], false, progress)
            });
        } else {
            net.advance(file, past, &[ids[past], choice], false, progress);
        }
        #[cfg(not(all(target_os = "none", feature = "qwen-depth3")))]
        net.advance(file, past, &[ids[past], choice], false, progress);
        if interrupted() {
            return None;
        }
        #[cfg(all(target_os = "none", feature = "qwen-join"))]
        if crate::accel::active() {
            super::norm(&net.x[..2 * D], norm, &mut net.a[..2 * D]);
            net.clock.mark(0);
            // This mask is private to the speculative row. Recompute it
            // for every proposal, even immediately after a rejection.
            #[cfg(all(feature = "qwen-penalty", not(feature = "qwen-mask-overlap")))]
            net.index.penalty[1].prepare(_repeat.0, _repeat.1, Some(choice));
            #[cfg(feature = "qwen-hot")]
            let [p, extra] = net.index.joint(
                embed,
                choice,
                &net.a[..2 * D],
                &mut net.logits,
                #[cfg(feature = "qwen-mask-overlap")]
                _repeat,
            )?;
            #[cfg(not(feature = "qwen-hot"))]
            let [p, extra] = embed.double_head(&net.a[..2 * D], &mut net.logits)?;
            net.clock.mark(6);
            #[cfg(feature = "qwen-depth3")]
            if let Some(z) = proposal {
                self.third.begin(past, z, p.best == choice, extra.best);
            }
            if p.best == choice {
                self.ready = Some((past + 1, choice));
                self.next_prediction = Some(extra);
            }
            return Some(p);
        }
        let p = net.predict(embed, norm, 0)?;
        if p.best == choice {
            self.ready = Some((past + 1, choice));
        }
        Some(p)
    }

    /// Only a committed prediction can supply a runner for the next step.
    #[cfg(feature = "qwen-route")]
    pub(crate) fn remember_runner(&mut self, id: usize) {
        self.runner = id;
    }
}

#[test]
fn suffix_is_causal() {
    assert_eq!(previous(&[]), None);
    assert_eq!(previous(&[1, 2, 1, 2]), None);
    assert_eq!(previous(&[1, 2, 3, 9, 1, 2, 3]), Some(9));
    assert_eq!(
        previous(&[4, 1, 2, 3, 9, 5, 1, 2, 3, 8, 4, 1, 2, 3]),
        Some(9)
    );
    assert_eq!(previous(&[1, 2, 3, 9, 1, 2, 3, 8, 1, 2, 3]), Some(8));
    assert_eq!(draft(&[5]), 5);
    assert_eq!(draft(&[1, 4, 5, 6, 4, 8, 4]), 8);
    assert_eq!(draft(&[1, 4, 5, 6, 4, 8, 1, 4]), 5);
}
