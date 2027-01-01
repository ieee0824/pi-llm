//! Four independent QSA dots per key. Each guard operates on at most
//! 128 KiB of query, contiguous key rows and disjoint output entries.
use super::{math, parallel::Lane, Query, Result, DIM, HEADS};
use core::arch::x86_64::*;

const LANES: usize = 16;
const ROWS: usize =
    ((128 << 10) - size_of::<Query>()) / (size_of::<[f32; DIM]>() + size_of::<(f32, usize)>());
const _: () = assert!(DIM % LANES == 0 && ROWS > 0);

pub(super) fn scores(
    lane: &Lane,
    query: &Query,
    keys: &[[f32; DIM]],
    first: usize,
    rows: &mut [(f32, usize)],
    scale: f32,
) -> Result<()> {
    for (i, (keys, out)) in keys.chunks(ROWS).zip(rows.chunks_mut(ROWS)).enumerate() {
        let mut result = Ok(());
        // SAFETY: guard enables the required wide state on the owning CPU
        // and restores it even if a dot or score fails its finite check.
        lane.guard(|| {
            result = unsafe { chunk(query, keys, first + i * ROWS, out, scale) };
        })?;
        result?;
    }
    Ok(())
}

#[target_feature(enable = "avx512f,fma")]
unsafe fn chunk(
    query: &Query,
    keys: &[[f32; DIM]],
    first: usize,
    rows: &mut [(f32, usize)],
    scale: f32,
) -> Result<()> {
    let scale = _mm_set_ss(scale);
    for (id, (key, row)) in keys.iter().zip(rows).enumerate() {
        let mut sums = [_mm512_setzero_ps(); HEADS];
        for i in (0..DIM).step_by(LANES) {
            // SAFETY: all four heads and the key have DIM complete elements.
            let k = unsafe { _mm512_loadu_ps(key[i..][..LANES].as_ptr()) };
            for h in 0..HEADS {
                let q = &query[h * DIM + i..][..LANES];
                let q = unsafe { _mm512_loadu_ps(q.as_ptr()) };
                sums[h] = _mm512_fmadd_ps(q, k, sums[h]);
            }
        }
        // Preserve math::dot's 16-lane reduction, then accumulate rectified
        // scores one head at a time with exactly one rounding per head.
        let mut score = _mm_setzero_ps();
        for sum in sums {
            let mut partial = [0.; LANES];
            // SAFETY: partial holds precisely one unaligned vector.
            unsafe { _mm512_storeu_ps(partial.as_mut_ptr(), sum) };
            let dot = math::reduce16(partial);
            if !dot.is_finite() {
                return Err("Q4 invalid index dot");
            }
            score = _mm_fmadd_ss(_mm_set_ss(dot.max(0.)), scale, score);
        }
        let score = _mm_cvtss_f32(score);
        if !score.is_finite() {
            return Err("Q4 invalid index score");
        }
        *row = (score, first + id);
    }
    Ok(())
}
