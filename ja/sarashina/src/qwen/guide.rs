//! A small Q4 MLP proposes a token. The main model always runs, and
//! only a match with its greedy choice lets us keep the second state.
//! In qwen-guard the main output head itself may use a shortlist.
#[path = "proposal.rs"]
mod proposal;
#[cfg(not(feature = "qwen-route"))]
use super::super::exp;
use super::super::{Matrix, D};
const HIDDEN: usize = if cfg!(feature = "qwen-cap1024") {
    1024
} else if cfg!(feature = "qwen-cap512") {
    512
} else if cfg!(feature = "qwen-cap256") {
    256
} else {
    128
};
const CLASSES: usize = 1024;
const WEIGHTS: usize = (D * 2 + CLASSES) * HIDDEN * 5 / 8;
const N: usize = WEIGHTS + 4 * CLASSES;
#[repr(align(64))]
struct Data([u8; N]);
static GUIDE: Data = Data(*include_bytes!(concat!(env!("SARA_ASSETS"), "/draft.bin")));

fn classify(
    last: &[f32],
    embed: Matrix<'_>,
    id: usize,
    scores: &mut [f32; CLASSES],
) -> Option<&'static [u8]> {
    proposal::classify::<HIDDEN>(last, embed, id, scores, &GUIDE.0, Matrix::read)
}

#[cfg(feature = "qwen-route")]
pub(super) fn select(
    last: &[f32],
    embed: Matrix<'_>,
    ids: &[usize],
    runner: usize,
    near: (usize, f32),
    #[cfg(feature = "qwen-penalty")] mask: &crate::net::penalty::Mask,
    #[cfg(feature = "qwen-route-price")] context: (bool, usize),
) -> Option<usize> {
    let mut scores = [0.; CLASSES];
    let table = classify(last, embed, *ids.last()?, &mut scores)?;
    proposal::softmax(&mut scores)?;
    super::route::select(
        ids,
        runner,
        near,
        table,
        &scores,
        #[cfg(feature = "qwen-penalty")]
        mask,
        #[cfg(feature = "qwen-route-price")]
        context,
    )
}

#[cfg(not(feature = "qwen-route"))]
pub(super) fn suggest(last: &[f32], embed: Matrix<'_>, id: usize, context: usize) -> Option<usize> {
    let mut scores = [0.; CLASSES];
    let b = classify(last, embed, id, &mut scores)?;
    let mut best = 0;
    for i in 1..CLASSES {
        if scores[i] > scores[best] {
            best = i
        }
    }
    if best == CLASSES - 1 {
        return None;
    }
    // Test p(best) against the cutoff without normalizing the logits.
    const MAX_OTHER: f32 = if cfg!(feature = "qwen-copy") {
        1.
    } else if cfg!(feature = "qwen-eager") {
        2. / 3.
    } else {
        1. / 9.
    };
    let limit = if cfg!(feature = "qwen-adjust") && context >= 112 {
        1. / 3.
    } else {
        MAX_OTHER
    };
    let mut mass = 0.;
    for (i, &v) in scores.iter().enumerate() {
        if i != best {
            mass += exp(v - scores[best]);
        }
        if mass > limit {
            return None;
        }
    }
    let t = crate::sfm::u32at(b, 4 * best) as usize;
    (t < crate::text::PIECES).then_some(t)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn proposal_classes_are_unique_and_outside_is_explicit() {
        let ids = &GUIDE.0[WEIGHTS..];
        let mut seen = std::collections::BTreeSet::new();
        for i in 0..CLASSES - 1 {
            let id = crate::sfm::u32at(ids, 4 * i) as usize;
            assert!(id < crate::text::PIECES && seen.insert(id));
        }
        assert_eq!(crate::sfm::u32at(ids, 4 * (CLASSES - 1)), u32::MAX);
    }
}
