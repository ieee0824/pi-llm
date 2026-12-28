//! Optional one-token drafts. Only the verified request prefix and the
//! existing guide participate. No scores are transferred to the target.
use super::CLASSES;
use crate::sfm::u32at;

#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum Policy {
    CopyFirst = 0,
    Single,
    Head,
    Prefer,
    Blend,
}

impl Policy {
    pub fn parse(mode: Option<&str>, limit: u8, percent: u8) -> Option<Self> {
        match (mode, limit, percent) {
            (None, _, _) => Some(Self::CopyFirst),
            (Some("single"), 1, 100) => Some(Self::Single),
            (Some("head"), 1, _) => Some(Self::Head),
            (Some("prefer"), 1, _) => Some(Self::Prefer),
            (Some("blend"), 1, _) => Some(Self::Blend),
            _ => None,
        }
    }
}

// Track up to sixteen continuations of the longest matching suffix.
// Shorter matches do not vote once a longer one is available.
fn followers(ids: &[usize], out: &mut [usize; 16]) -> (usize, usize) {
    if ids.len() < 3 {
        return (0, 0);
    }
    let last = ids.len() - 1;
    let (mut longest, mut count) = (0, 0);
    for j in (1..last).rev() {
        if ids[j] != ids[last] || ids[j - 1] != ids[last - 1] || ids[j + 1] >= 151643 {
            continue;
        }
        let mut n = 2;
        while n <= j && n < 16 && ids[j - n] == ids[last - n] {
            n += 1;
        }
        if n > longest {
            longest = n;
            count = 0;
        }
        if n == longest && count < out.len() {
            out[count] = ids[j + 1];
            count += 1;
        }
    }
    (longest, count)
}

pub(super) fn select(
    table: &[u8],
    scores: &[f32; CLASSES],
    prefix: &[usize],
    threshold: f32,
    policy: Policy,
) -> Option<(usize, f32)> {
    let mut k = 0;
    for i in 1..CLASSES {
        if scores[i] > scores[k] {
            k = i;
        }
    }
    let id = |i| u32at(table, 4 * i) as usize;
    let top = id(k);
    let plain =
        || (k < CLASSES - 1 && top < 151643 && scores[k] >= threshold).then_some((top, scores[k]));
    if policy != Policy::Blend {
        return plain();
    }

    let mut votes = [0; 16];
    let (length, count) = followers(prefix, &mut votes);
    if count == 0 {
        return plain();
    }
    // Fixed interpolation weights for the experiment. An out-of-table
    // history token gets history mass only, not the whole abstain class.
    let mix = match length {
        2 => 0.26,
        3 => 0.38,
        4 => 0.47,
        _ => 0.62,
    };
    let mut best = top;
    let mut value = (1. - mix) * scores[k];
    for (i, &candidate) in votes[..count].iter().enumerate() {
        if votes[..i].contains(&candidate) {
            continue;
        }
        let n = votes[i..count].iter().filter(|&&v| v == candidate).count();
        let p = (0..CLASSES - 1)
            .find(|&j| id(j) == candidate)
            .map_or(0., |j| scores[j]);
        let v = (1. - mix) * p + mix * (n as f32 / count as f32);
        if v > value {
            best = candidate;
            value = v;
        }
    }
    (best < 151643 && value >= threshold).then_some((best, value))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn vote_uses_only_longest_suffix_and_rejects_control_ids() {
        let mut votes = [0; 16];
        let prefix = [1, 2, 3, 8, 2, 3, 6, 2, 3, 151643, 1, 2, 3];
        assert_eq!(followers(&prefix, &mut votes), (3, 1));
        assert_eq!(votes[0], 8);
        assert_eq!(followers(&[9, 8, 151645, 9, 8], &mut votes), (0, 0));
        assert_eq!(followers(&[2; 100], &mut votes), (16, 16));
        assert_eq!(followers(&[2], &mut votes), (0, 0));
    }

    #[test]
    fn guide_and_history_disagreement_and_abstain() {
        let mut table = [0u8; 4 * CLASSES];
        for i in 0..CLASSES {
            table[i * 4..][..4].copy_from_slice(&(i as u32).to_le_bytes());
        }
        table[4 * (CLASSES - 1)..].fill(0xff);
        let mut p = [0.; CLASSES];
        p[7] = 0.8;
        p[8] = 0.2;
        let combined =
            |ids: &[usize], cutoff| select(&table, &p, ids, cutoff, Policy::Blend).map(|v| v.0);
        assert_eq!(combined(&[1, 2, 8, 1, 2], 0.5), Some(7));
        assert_eq!(combined(&[1, 2, 8, 1, 2], 0.7), None);
        assert_eq!(
            combined(&[1, 2, 3, 4, 5, 87654, 1, 2, 3, 4, 5], 0.5),
            Some(87654)
        );
        assert_eq!(combined(&[1, 2, 7, 1, 2], 0.85), Some(7));
        assert_eq!(select(&table, &p, &[], 0.81, Policy::Head), None);
        p[CLASSES - 1] = 0.95;
        for mode in [Policy::CopyFirst, Policy::Head, Policy::Blend] {
            assert_eq!(select(&table, &p, &[], 0.25, mode), None);
        }
    }
}
