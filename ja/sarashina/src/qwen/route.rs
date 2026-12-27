//! Decide whether to check one additional position. The controller is
//! local to this decode, including all history and its uncommitted guess.
//! Only the target model can commit a proposed ID.
use super::ROUTE_COEFS as COEFS;
use crate::net::{sqrt, D};
use crate::sfm::u32at;
#[cfg(any(
    all(feature = "qwen-route-skip", feature = "qwen-route-next"),
    all(
        feature = "qwen-route-price",
        any(feature = "qwen-route-skip", feature = "qwen-route-next")
    )
))]
compile_error!("choose just one Qwen proposal policy");
const NONE: usize = usize::MAX;
const COUNT: usize = 128;
const _: () = assert!(D == 7 * COUNT);

pub(super) struct Recent {
    recent: [[f32; COUNT]; COUNT],
    used: usize,
}
impl Default for Recent {
    fn default() -> Self {
        Self {
            recent: [[0.; COUNT]; COUNT],
            used: 0,
        }
    }
}
impl Recent {
    // The circular rows are read only after a new observation wrote them.
    #[allow(dead_code)]
    pub(super) fn reset(&mut self) {
        self.used = 0;
    }

    // Only observations from this answer are stored. Recover the next ID
    // from the committed prefix, never from speculative KV or a later row.
    pub(super) fn observe(&mut self, ids: &[usize], x: &[f32]) -> (usize, f32) {
        let last = ids.len() - 1;
        let mut v = [0f32; COUNT];
        let mut mag = 0f64;
        for (i, z) in v.iter_mut().enumerate() {
            *z = x[7 * i];
            mag += (*z as f64) * (*z as f64);
        }
        let scale = (1. / sqrt(mag + 1e-12)) as f32;
        for z in &mut v {
            *z *= scale
        }
        let mut best = (NONE, -2f32);
        for ago in 1..=self.used.min(COUNT).min(last) {
            if ids[last - ago] != ids[last] {
                continue;
            }
            let p = &self.recent[(self.used - ago) % COUNT];
            let dot = p.iter().zip(&v).fold(0f32, |s, (a, b)| s + a * b);
            if dot > best.1 {
                best = (ids[last - ago + 1], dot)
            }
        }
        self.recent[self.used % COUNT] = v;
        self.used += 1;
        best
    }
}

fn prefix(ids: &[usize]) -> (usize, usize) {
    let mut best = (0, NONE);
    let last = ids.len() - 1;
    for i in (0..last).rev() {
        if ids[i] != ids[last] {
            continue;
        }
        let mut n = 1;
        while n <= i && n < 12 && ids[i - n] == ids[last - n] {
            n += 1
        }
        if n > best.0 {
            best = (n, ids[i + 1]);
            if n == 12 {
                break;
            }
        }
    }
    best
}
fn flag(b: bool) -> f32 {
    u32::from(b) as f32
}
#[cfg(feature = "qwen-route-price")]
#[path = "priced.rs"]
mod priced;
pub(super) fn select(
    ids: &[usize],
    runner: usize,
    near: (usize, f32),
    vocab: &[u8],
    probs: &[f32; 1024],
    #[cfg(feature = "qwen-penalty")] _mask: &crate::net::penalty::Mask,
    #[cfg(feature = "qwen-route-price")] context: (bool, usize),
) -> Option<usize> {
    let mut best = 0;
    for i in 1..1023 {
        if probs[i] > probs[best] {
            best = i
        }
    }
    let id_at = |i| u32at(vocab, 4 * i) as usize;
    let net = id_at(best);
    let p = probs[best];
    let other = probs[1023];
    let (len, word) = prefix(ids);
    let last = *ids.last()?;
    let variants = [net, word, runner, near.0];
    #[cfg(feature = "qwen-route-wide")]
    let variants = priced::add(variants, ids, probs, best, id_at);
    // Only the proposal can be changed here. The target still has to
    // verify its ID and apply the original penalty in exactly one place.
    #[cfg(feature = "qwen-route-price")]
    let mut limit = priced::cutoff(context.0, context.1);
    #[cfg(not(feature = "qwen-route-price"))]
    let mut limit = 0.;
    let mut chosen = None;
    for (k, &id) in variants.iter().enumerate() {
        if id >= crate::text::PIECES || variants[..k].contains(&id) {
            continue;
        }
        // The mask for the next position uses committed output only.
        // It may influence a proposal, never the target's verification.
        #[cfg(feature = "qwen-route-next")]
        if _mask.hit(id) {
            continue;
        }
        let idx = if id == net {
            Some(best)
        } else {
            (0..1023).find(|&i| id_at(i) == id)
        };
        let prob = idx.map_or(0., |i| probs[i]);
        let mut seen = 0usize;
        let mut lag = ids.len() + 1;
        let mut same = 0usize;
        let mut follow = 0usize;
        for (i, &v) in ids.iter().enumerate() {
            if v == id {
                seen += 1;
                lag = ids.len() - i
            }
            if v == last && i + 1 < ids.len() {
                same += 1;
                follow += usize::from(ids[i + 1] == id)
            }
        }
        let m = flag(id == word);
        let a = flag(id == near.0);
        // Keep this order synchronized with study_route.go.
        let f = [
            prob,
            prob * prob,
            p,
            other,
            flag(id == net),
            flag(idx.is_none()),
            flag(idx.is_none()) * other,
            m,
            len.min(6) as f32 * m,
            flag(len >= 3) * m,
            flag(id == last),
            flag(seen > 0),
            flag(seen > 0 && lag <= 12),
            seen.min(5) as f32,
            same.min(5) as f32,
            follow as f32 / same.max(1) as f32,
            follow.min(5) as f32,
            flag(ids.len() >= 112),
            flag(id == runner),
            a,
            a * near.1,
        ];
        let coef = |i: usize| f32::from_bits(u32at(COEFS, i * 4));
        let mut score = coef(0);
        for (i, x) in f.into_iter().enumerate() {
            score += x * coef(i + 1)
        }
        if score.is_finite() && score > limit {
            limit = score;
            chosen = Some(id)
        }
    }
    #[cfg(feature = "qwen-route-skip")]
    if chosen.is_some_and(|id| _mask.hit(id)) {
        return None;
    }
    chosen
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn recent_is_causal_and_rolls_over() {
        let mut r = Recent::default();
        let mut ids = std::vec![];
        let mut x = [0.; D];
        x[0] = 1.;
        for t in 0..260 {
            ids.push(t % 4);
            let p = r.observe(&ids, &x);
            if t < 4 {
                assert_eq!(p.0, NONE)
            } else {
                assert_eq!(p.0, (t + 1) % 4);
                assert!((p.1 - 1.).abs() < 1e-6)
            }
        }
        assert_eq!(Recent::default().observe(&ids, &x).0, NONE);
    }
    #[test]
    fn most_recent_longest_match() {
        assert_eq!(prefix(&[1]), (0, NONE));
        assert_eq!(prefix(&[1, 2, 1, 3, 1]), (1, 3));
        assert_eq!(prefix(&[1, 2, 3, 8, 2, 3, 1, 2, 3]), (3, 8));
    }
}
