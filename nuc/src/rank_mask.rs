//! Filter vocabulary blocks against the current second score, then visit
//! surviving IDs in reference order. The caller excludes padding and any
//! speculative row that has not passed the preceding token check.
use crate::net::Prediction;

const BLOCK: usize = 16;

#[cfg(target_arch = "x86_64")]
#[inline(always)]
fn candidates(block: &[f32; BLOCK], runner: f32) -> u16 {
    use core::arch::x86_64::*;
    // SAFETY: SSE2 is baseline on x86-64. Four unaligned loads of four
    // floats each cover exactly one block. A comparison produces -1 or 0,
    // so signed narrowing preserves every lane's sign and original order.
    unsafe {
        let threshold = _mm_set1_ps(runner);
        let test = |i| {
            let values = _mm_loadu_ps(block.as_ptr().add(i));
            _mm_castps_si128(_mm_cmplt_ps(threshold, values))
        };
        let lo = _mm_packs_epi32(test(0), test(4));
        let hi = _mm_packs_epi32(test(8), test(12));
        _mm_movemask_epi8(_mm_packs_epi16(lo, hi)) as u16
    }
}

// Exercise the same traversal and edge cases on non-x86 development hosts.
#[cfg(not(target_arch = "x86_64"))]
#[inline]
fn candidates(block: &[f32; BLOCK], runner: f32) -> u16 {
    let mut mask = 0;
    for (i, &value) in block.iter().enumerate() {
        mask |= u16::from(value > runner) << i;
    }
    mask
}

#[inline(always)]
fn visit(p: &mut Prediction, id: usize, value: f32) {
    if value > p.score {
        p.second = p.best;
        p.runner = p.score;
        p.best = id;
        p.score = value;
    } else if value > p.runner {
        p.second = id;
        p.runner = value;
    }
}

pub(crate) fn select(scores: &[f32]) -> Prediction {
    let mut p = Prediction {
        best: 0,
        score: f32::NEG_INFINITY,
        second: 0,
        runner: f32::NEG_INFINITY,
    };
    let (blocks, tail) = scores.as_chunks::<BLOCK>();
    for (i, block) in blocks.iter().enumerate() {
        // The runner never decreases. A lane failing the entry test cannot
        // win later in the block. A passing lane must still beat the updated
        // scores. Strict comparisons ignore NaNs and retain the earlier ID
        // on ties, including the original sign of zero.
        let mut mask = candidates(block, p.runner);
        while mask != 0 {
            let j = mask.trailing_zeros() as usize;
            visit(&mut p, i * BLOCK + j, block[j]);
            mask &= mask - 1;
        }
    }
    for (j, &v) in tail.iter().enumerate() {
        visit(&mut p, blocks.len() * BLOCK + j, v);
    }
    p
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::vec::Vec;

    fn check(scores: &[f32]) {
        let bits = |p: Prediction| (p.best, p.second, p.score.to_bits(), p.runner.to_bits());
        assert_eq!(bits(select(scores)), bits(Prediction::reference(scores)));
    }

    #[test]
    fn every_mask_lane_and_threshold_tie() {
        for mask in 0..=u16::MAX {
            let block = core::array::from_fn(|i| if mask & (1 << i) != 0 { 2. } else { 1. });
            assert_eq!(candidates(&block, 1.), mask);
        }
    }

    #[test]
    fn ordered_scan_handles_tails_sentinels_and_nonfinite_values() {
        let mut scores = [f32::NEG_INFINITY; 4 * BLOCK + 1];
        for n in 0..=scores.len() {
            check(&scores[..n]);
        }
        for value in [
            f32::NAN,
            f32::from_bits(0x7f80_0001),
            f32::from_bits(0xffc0_0123),
            -f32::MAX,
            -f32::from_bits(1),
            -0.,
            0.,
            f32::from_bits(1),
            f32::MAX,
            f32::INFINITY,
        ] {
            scores.fill(value);
            check(&scores);
            for i in 0..scores.len() {
                scores[i] = if i % 2 == 0 { -0. } else { 0. };
                check(&scores);
            }
        }
        for (i, x) in scores.iter_mut().enumerate() {
            *x = i as f32;
        }
        for n in 0..=scores.len() {
            check(&scores[..n]);
        }
        scores.reverse();
        check(&scores);

        scores.fill(-1.);
        scores[BLOCK - 1] = 0.;
        scores[BLOCK] = -0.;
        scores[BLOCK + 1] = 0.;
        check(&scores);
    }

    #[test]
    fn vocabulary_with_unaligned_start_and_ties_across_blocks() {
        let mut data: Vec<_> = (0..crate::text::PIECES + 1)
            .map(|i| f32::from_bits((i as u32).wrapping_mul(0x9e37_79b9)))
            .collect();
        let scores = &mut data[1..];
        check(scores);
        let last = scores.len() - 1;
        for id in [last, BLOCK, BLOCK - 1, 0] {
            scores[id] = f32::INFINITY;
            check(scores);
        }
    }
}
