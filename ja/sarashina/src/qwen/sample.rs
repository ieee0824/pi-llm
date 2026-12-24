//! Optional Qwen generation_config defaults. The PRNG is local to a
//! request. Only a 19 KiB history bitmap and the best twenty scores
//! are needed, without allocating or sorting an entire second vocabulary.
use super::{exp, Network, Prediction};
const K: usize = 20;
const P: f32 = 0.8;
const TEMPERATURE: f32 = 0.7;
const PENALTY: f32 = 1.05;
pub struct Sampler(u32);

pub fn parse(s: &str) -> Result<(Option<Sampler>, &str), &'static str> {
    let Some(raw) = s.strip_prefix('$') else {
        return Ok((None, s));
    };
    let seed = raw.get(..8).ok_or("seed")?;
    if !seed.as_bytes().iter().all(u8::is_ascii_hexdigit) {
        return Err("seed");
    }
    let value = u32::from_str_radix(seed, 16).map_err(|_| "seed")?;
    Ok((Some(Sampler(value)), &raw[8..]))
}

impl Sampler {
    // Weyl sequence with a 32-bit mixing function. Convert just the top
    // 24 bits, so rounding can never generate the upper bound 1.0.
    fn uniform(&mut self) -> f32 {
        self.0 = self.0.wrapping_add(0x9e3779b9);
        let mut x = self.0;
        x = (x ^ (x >> 16)).wrapping_mul(0x85ebca6b);
        x = (x ^ (x >> 13)).wrapping_mul(0xc2b2ae35);
        ((x ^ (x >> 16)) >> 8) as f32 * (1. / 16777216.)
    }
}
fn penalize(scores: &mut [f32], context: &[usize]) {
    let mut seen = [0u32; crate::text::PIECES.div_ceil(32)];
    for &id in context {
        let word = &mut seen[id / 32];
        let bit = 1u32 << (id % 32);
        if *word & bit == 0 {
            *word |= bit;
            let s = &mut scores[id];
            if *s < 0. {
                *s *= PENALTY
            } else {
                *s /= PENALTY
            }
        }
    }
}
fn select(scores: &[f32], fraction: f32) -> Prediction {
    let mut ids = [0; K];
    let mut top = [f32::NEG_INFINITY; K];
    for (id, &s) in scores.iter().enumerate() {
        if s <= top[K - 1] {
            continue;
        }
        let mut i = K - 1;
        while i > 0 && s > top[i - 1] {
            ids[i] = ids[i - 1];
            top[i] = top[i - 1];
            i -= 1;
        }
        ids[i] = id;
        top[i] = s;
    }
    assert!(top[0].is_finite() && top[1].is_finite());
    let weights = top.map(|s| exp((s - top[0]) / TEMPERATURE));
    let cutoff = weights.iter().sum::<f32>() * P;
    let mut total = 0.;
    let mut last = 0;
    for (i, &w) in weights.iter().enumerate() {
        total += w;
        last = i;
        if total >= cutoff {
            break;
        }
    }
    let mut remain = fraction * total;
    let mut j = 0;
    while j < last && remain >= weights[j] {
        remain -= weights[j];
        j += 1
    }
    let next = usize::from(j == 0);
    Prediction {
        best: ids[j],
        score: top[j],
        second: ids[next],
        runner: top[next],
    }
}
impl Network {
    pub fn sample(&mut self, s: &mut Sampler, history: &[usize]) -> Prediction {
        let logits = &mut self.logits[..crate::text::PIECES];
        penalize(logits, history);
        select(logits, s.uniform())
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn history_penalty_once() {
        let mut v = [-2., 1., 3., 0.];
        penalize(&mut v, &[0, 1, 0, 0, 1]);
        assert_eq!(v, [-2. * PENALTY, 1. / PENALTY, 3., 0.]);
    }
    #[test]
    fn bounds_and_order() {
        let equal = [0.; 25];
        // Uniform top-20 means an 80% nucleus contains exactly 16 IDs.
        for i in 0..1000 {
            let p = select(&equal, (i as f32 + 0.5) / 1000.);
            assert!(p.best < 16 && p.best != p.second);
        }
        assert_eq!(select(&equal, 0.999999).best, 15);
        let mut peak = equal;
        peak[23] = 100.;
        assert_eq!(select(&peak, 0.999999).best, 23);
        let mut x = Sampler(42);
        let mut y = Sampler(42);
        for _ in 0..1000 {
            let p = x.uniform();
            assert_eq!(p, y.uniform());
            assert!((0.0..1.0).contains(&p))
        }
    }
    #[test]
    fn command() {
        assert!(parse("$abc").is_err());
        assert!(parse("$++++++++123").is_err());
        let (rng, limit) = parse("$0000002a64").unwrap();
        assert_eq!(rng.unwrap().0, 42);
        assert_eq!(limit, "64");
        assert!(parse("128").unwrap().0.is_none())
    }
}
