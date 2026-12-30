//! Process two independent value rows together, keeping the two chains of
//! eight FMAs in order. Neither a horizontal intrinsic nor a change in the
//! number of partial sums would guarantee the scalar oracle's rounding.

use super::{math, paired, Input, HEAD};
use core::arch::x86_64::*;

const LANES: usize = 16;
const BLOCKS: usize = HEAD / LANES;
const ROWS: usize = 2;

#[inline]
fn reduce(x: &__m512) -> f32 {
    // SAFETY: a register and its 16 contiguous f32 lanes have the same layout.
    math::reduce16(unsafe { core::mem::transmute::<__m512, [f32; LANES]>(*x) })
}

/// # Safety
/// Requires FMA, AVX-512F and the full vector state guard on the current CPU.
#[target_feature(enable = "fma,avx512f")]
#[inline(never)]
/// STREAM also requires a full aligned head with exclusive access until the fence.
pub(super) unsafe fn update<const STREAM: bool>(
    input: &Input<'_>,
    h: usize,
    old: &[f32],
    next: &mut [f32],
    head: &mut [f32],
) {
    let (q, k) = (paired(input.q, h), paired(input.k, h));
    let decay = _mm512_set1_ps(input.decay[h]);
    let zero = _mm512_setzero_ps();
    let rows = old
        .chunks_exact(ROWS * HEAD)
        .zip(next.chunks_exact_mut(ROWS * HEAD));
    for (pair, (src, dst)) in rows.enumerate() {
        let mut scaled = [[zero; ROWS]; BLOCKS];
        let mut pred = [zero; ROWS];
        // SAFETY: q and k each contain HEAD values, and src and dst are
        // distinct complete ROWS * HEAD chunks. Block b spans [16b,16b+16).
        unsafe {
            for (b, block) in scaled.iter_mut().enumerate() {
                let key = _mm512_loadu_ps(k.as_ptr().add(b * LANES));
                for r in 0..ROWS {
                    let s = _mm512_loadu_ps(src.as_ptr().add(r * HEAD + b * LANES));
                    // This multiply must round before the key dot product.
                    block[r] = _mm512_mul_ps(s, decay);
                    pred[r] = _mm512_fmadd_ps(block[r], key, pred[r]);
                }
            }
        }
        let mut delta = [zero; ROWS];
        for r in 0..ROWS {
            let value = input.v[h * HEAD + pair * ROWS + r];
            delta[r] = _mm512_set1_ps((value - reduce(&pred[r])) * input.beta[h]);
        }
        let mut readout = [zero; ROWS];
        // SAFETY: same full chunks as above. Streaming heads are
        // 64-byte aligned and all column offsets are multiples of 16.
        unsafe {
            for (b, block) in scaled.iter().enumerate() {
                let key = _mm512_loadu_ps(k.as_ptr().add(b * LANES));
                let query = _mm512_loadu_ps(q.as_ptr().add(b * LANES));
                for r in 0..ROWS {
                    let s = _mm512_fmadd_ps(key, delta[r], block[r]);
                    let dest = dst.as_mut_ptr().add(r * HEAD + b * LANES);
                    if STREAM {
                        _mm512_stream_ps(dest, s);
                    } else {
                        _mm512_storeu_ps(dest, s);
                    }
                    readout[r] = _mm512_fmadd_ps(s, query, readout[r]);
                }
            }
        }
        for r in 0..ROWS {
            head[pair * ROWS + r] = reduce(&readout[r]) * input.scale;
        }
    }
    if STREAM {
        // All writes are disjoint. Finish on this same logical CPU before
        // leaving its guard, publishing completion, or accessing next again.
        _mm_sfence();
    }
}
