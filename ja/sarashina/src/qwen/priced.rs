//! Cost-aware lookahead. Prices are measured on the four development
//! responses, grouped by the next decode step, excluding the first token.
//! These are only priors for choosing a draft, never acceptance thresholds.

// Threshold logit = ln((M - S)/(2*S - P)). See the cost table emitted by
// experiments/2026-12-26-qwen-15tps-plan/analyze.sh under "prices".
pub(super) fn cutoff(penalized: bool, output_len: usize) -> f32 {
    const LOGITS: [[f32; 3]; 2] = [
        [-1.251_524, -1.044_203_6, -1.190_123_6],
        [-1.251_438_3, -1.030_685_7, -1.059_079_5],
    ];
    LOGITS[penalized as usize][(output_len.saturating_sub(1) / 64).min(2)]
}

#[cfg(feature = "qwen-route-wide")]
pub(super) fn add(
    first: [usize; 4],
    ids: &[usize],
    probs: &[f32; 1024],
    best: usize,
    id_at: impl Fn(usize) -> usize,
) -> [usize; 17] {
    let mut out = [super::NONE; 17];
    out[..4].copy_from_slice(&first);
    let mut second = usize::from(best == 0);
    // The final class stands for all tokens outside the small vocabulary.
    for i in 0..1023 {
        if i != best && probs[i] > probs[second] {
            second = i;
        }
    }
    out[4] = id_at(second);
    out[5..].copy_from_slice(&followers(ids));
    out
}

// Sort only previously observed followers of the last ID. The high bits
// group tokens, and the low 12 bits encode which occurrence was latest.
// A single pass over each group counts suffix lengths 1..=12, without
// allocating a token-vocabulary-sized histogram or a quadratic search.
#[cfg(feature = "qwen-route-wide")]
fn followers(ids: &[usize]) -> [usize; 12] {
    const _: () = assert!(crate::net::CTX <= 4096 && crate::text::PIECES < (1 << 20));
    let mut keys = [0u32; 4096];
    let last = ids.len() - 1;
    let mut n = 0;
    for j in 0..last {
        if ids[j] == ids[last] {
            keys[n] = ((ids[j + 1] as u32) << 12) | (j as u32);
            n += 1;
        }
    }
    let keys = &mut keys[..n];
    keys.sort_unstable();
    let mut score = [(0usize, 0usize); 12];
    let mut out = [super::NONE; 12];
    let mut i = 0;
    while i < n {
        let id = keys[i] >> 12;
        let mut count = [0usize; 12];
        while i < n && keys[i] >> 12 == id {
            let j = (keys[i] & 4095) as usize;
            for back in 0..=j.min(11) {
                if ids[j - back] != ids[last - back] {
                    break;
                }
                count[back] += 1;
                let key = (count[back], j);
                if key > score[back] {
                    score[back] = key;
                    out[11 - back] = id as usize;
                }
            }
            i += 1;
        }
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn correct_price_bucket() {
        for penalized in [true, false] {
            assert_eq!(cutoff(penalized, 1), cutoff(penalized, 64));
            assert_ne!(cutoff(penalized, 64), cutoff(penalized, 65));
            assert_eq!(cutoff(penalized, 65), cutoff(penalized, 128));
            assert_ne!(cutoff(penalized, 128), cutoff(penalized, 129));
            assert_eq!(cutoff(penalized, 129), cutoff(penalized, 4095));
        }
    }
    #[test]
    #[cfg(feature = "qwen-route-wide")]
    fn suffix_ties_overlaps_and_bounds() {
        use super::super::NONE;
        assert_eq!(followers(&[7]), [NONE; 12]);
        assert_eq!(followers(&[1, 2, 8, 2, 4, 1, 2])[10..], [8, 4]);
        assert_eq!(followers(&[3, 4, 3, 4, 3, 9, 3])[11], 4);
        assert_eq!(followers(&[151644; 4096]), [151644; 12]);
        let mut p = [0.; 1024];
        p[1023] = 1.;
        p[1] = 0.5;
        p[0] = 0.3;
        p[2] = 0.3;
        assert_eq!(add([1; 4], &[1], &p, 1, |i| i + 31)[4], 31);
    }
    #[test]
    #[cfg(feature = "qwen-route-wide")]
    fn agrees_with_count_by_length() {
        use super::super::NONE;
        let mut seed = 11u32;
        let mut ids = std::vec![];
        for _ in 0..256 {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            ids.push(150000 + (seed >> 29) as usize);
            let got = followers(&ids);
            for len in 1..=12 {
                let mut counts = std::collections::BTreeMap::new();
                for j in len..ids.len() {
                    if ids[j - len..j] == ids[ids.len() - len..] {
                        let x = counts.entry(ids[j]).or_insert((0, 0));
                        x.0 += 1;
                        x.1 = j;
                    }
                }
                let want = counts.into_iter().max_by_key(|x| x.1).map_or(NONE, |x| x.0);
                assert_eq!(got[12 - len], want);
            }
        }
    }
}
