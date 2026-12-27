//! Shared Q4 draft network. Only the target can commit a proposal.
use crate::{
    accel::Matrix,
    net::{exp, interrupted, sqrt, D},
};

pub(super) fn classify<'a, const HIDDEN: usize>(
    last: &[f32],
    embed: Matrix<'_>,
    id: usize,
    scores: &mut [f32; 1024],
    b: &'a [u8],
    read: impl Fn(&mut &'a [u8], usize, usize) -> Matrix<'a>,
) -> Option<&'a [u8]> {
    let mut input = [0f32; 2 * D];
    classify_into::<HIDDEN>(last, embed, id, scores, b, read, &mut input)
}

// Accept an explicit workspace so the 1.5B EFI profile can supply its own
// width without using a large temporary array on the firmware stack.
pub(super) fn classify_into<'a, const HIDDEN: usize>(
    last: &[f32],
    embed: Matrix<'_>,
    id: usize,
    scores: &mut [f32; 1024],
    mut b: &'a [u8],
    read: impl Fn(&mut &'a [u8], usize, usize) -> Matrix<'a>,
    input: &mut [f32],
) -> Option<&'a [u8]> {
    const CLASSES: usize = 1024;
    let width = last.len();
    assert!(width > 0 && input.len() == 2 * width);
    input[..width].copy_from_slice(last);
    embed.extract(id, &mut input[width..]);
    for chunk in input.chunks_exact_mut(width) {
        let sum = chunk.iter().map(|&v| (v as f64) * (v as f64)).sum::<f64>();
        let inv = (1. / sqrt(sum / (width as f64) + 1e-12)) as f32;
        for v in chunk {
            *v *= inv
        }
    }
    let w = read(&mut b, HIDDEN, 2 * width);
    let h = read(&mut b, CLASSES, HIDDEN);
    let mut rows = [0.; HIDDEN];
    w.apply(input, &mut rows);
    if interrupted() {
        return None;
    }
    for v in &mut rows {
        *v = v.max(0.)
    }
    h.apply(&rows, scores);
    if interrupted() {
        return None;
    }
    Some(b)
}

#[allow(dead_code)] // Some Pi variants use only the largest logit.
pub(super) fn softmax(scores: &mut [f32; 1024]) -> Option<()> {
    let peak = scores.iter().fold(f32::NEG_INFINITY, |a, &b| a.max(b));
    let mut sum = 0.;
    for x in scores.iter_mut() {
        *x = exp(*x - peak);
        sum += *x
    }
    if !sum.is_finite() || sum <= 0. {
        return None;
    }
    let inv = 1. / sum;
    for x in scores.iter_mut() {
        *x *= inv
    }
    Some(())
}
