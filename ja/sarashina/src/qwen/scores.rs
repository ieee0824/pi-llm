//! The vocabulary table has already passed the DMA finite check.
//! Keep the score, tie rule, and order of the f64 reductions unchanged.

// A positive normal floor is greater than every negative value, both
// zeros and all subnormals, including with ARM run-fast mode enabled.
// The signed bit order of positive normals is their floating-point order.
#[inline(always)]
fn below(v: f32, floor: f32) -> bool {
    let x = floor.to_bits() as i32;
    x >= f32::MIN_POSITIVE.to_bits() as i32 && (v.to_bits() as i32) < x
}

#[cfg(feature = "qwen-ranked")]
pub(super) fn rank(p: &mut super::Prediction, scores: &[f32], ids: &[u32]) {
    assert_eq!(scores.len(), ids.len());
    for (&v, &id) in scores.iter().zip(ids) {
        if below(v, p.runner) {
            continue;
        }
        let id = id as usize;
        if v > p.score || v == p.score && id < p.best {
            p.second = p.best;
            p.runner = p.score;
            p.best = id;
            p.score = v;
        } else if v > p.runner || v == p.runner && id < p.second {
            p.second = id;
            p.runner = v;
        }
    }
}

#[cfg(feature = "qwen-bands")]
pub(super) fn moments(scores: &[f32]) -> (f64, f64, f32) {
    let (four, extra) = scores.as_chunks::<4>();
    // The smallest fixed band has 256 scores. No prompt items or padding
    // enter this function.
    assert!(extra.is_empty());
    let (mut sum, mut squares, mut peak) = (0f64, 0f64, f32::NEG_INFINITY);
    for chunk in four {
        let converted = chunk.map(f64::from);
        let products = converted.map(|x| x * x);
        for i in 0..4 {
            sum += converted[i];
            squares += products[i];
            let v = chunk[i];
            if !below(v, peak) && v > peak {
                peak = v;
            }
        }
    }
    (sum, squares, peak)
}
