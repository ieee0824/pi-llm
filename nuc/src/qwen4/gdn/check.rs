//! One complete layer with nonzero history. The measured interval covers
//! only the selected recurrence and commit, never setup or the comparison.

use super::{
    math, normalize_qk, proposal, ticks, Input, Result, Run, HEAD, HEAD_STATE, KEYS, N_VALUE,
    VALUES,
};
use alloc::vec;

pub(super) fn same_bits(a: &[f32], b: &[f32]) -> bool {
    a.len() == b.len() && a.iter().zip(b).all(|(&x, &y)| x.to_bits() == y.to_bits())
}

pub(super) fn probe(run: &Run) -> Result<u64> {
    let mut seed = 0x8731_e501u32;
    let mut sample = || {
        seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
        (seed as i32) as f32 * (1.0 / 2147483648.0)
    };
    let mut state = proposal();
    let mut q = vec![0.; KEYS];
    let mut k = vec![0.; KEYS];
    let mut v = vec![0.; VALUES];
    for x in state.iter_mut().chain(&mut q).chain(&mut k).chain(&mut v) {
        *x = sample();
    }
    let mut beta = [0.; N_VALUE];
    let mut decay = [0.; N_VALUE];
    for x in beta.iter_mut().chain(&mut decay) {
        *x = sample().abs();
    }
    let scale = 1.0 / math::sqrt(HEAD as f32);
    normalize_qk(&mut q, scale);
    normalize_qk(&mut k, scale);

    // Exercise cancellation in a fused correction: (1+u)(1-u)-1 = -u².
    q[..HEAD].fill(0.);
    k[..HEAD].fill(0.);
    q[0] = 1.;
    k[0] = 1. + f32::EPSILON;
    v[0] = -2. * f32::EPSILON;
    state[0] = -1.;
    beta[0] = 1.;
    decay[0] = 1.;
    // The second V head that shares K0 also tests gradual underflow.
    beta[16] = 0.;
    decay[16] = 0.5;
    state[16 * HEAD_STATE + 3] = f32::from_bits(3);
    let input = Input {
        q: &q,
        k: &k,
        v: &v,
        beta: &beta,
        decay: &decay,
        scale,
    };
    // Use the same allocations and initialization for both measurements.
    // Run the independent check afterwards so it does not warm just one path.
    let mut expected = proposal();
    expected.copy_from_slice(&state);
    let mut next = proposal();
    next.fill(f32::NAN);
    let mut expected_heads = vec![0.; VALUES];
    let mut heads = vec![f32::NAN; VALUES];
    let mut delta = vec![0.; VALUES];
    let t0 = ticks();
    if run.gdn() {
        input.stage(run, &state, &mut next, &mut heads, run.stream_gdn())?;
        core::mem::swap(&mut state, &mut next);
    } else {
        input.original(&state, &mut delta, &mut heads);
        input.reapply(&mut state, &delta);
    }
    let elapsed = ticks().wrapping_sub(t0);
    if run.gdn() {
        input.original(&expected, &mut delta, &mut expected_heads);
        input.reapply(&mut expected, &delta);
    } else {
        // Cross-check the timed original with the scalar one-pass kernel.
        for h in 0..N_VALUE {
            let r = h * HEAD_STATE..(h + 1) * HEAD_STATE;
            input.scalar_head(
                h,
                &expected[r.clone()],
                &mut next[r],
                &mut expected_heads[h * HEAD..(h + 1) * HEAD],
            );
        }
        core::mem::swap(&mut expected, &mut next);
    }
    if !same_bits(&heads, &expected_heads) || !same_bits(&state, &expected) {
        return Err("GDN recurrence mismatch");
    }
    if state[0] != -(f32::EPSILON * f32::EPSILON) || state[16 * HEAD_STATE + 3].to_bits() != 2 {
        return Err("GDN rounding mismatch");
    }
    Ok(elapsed)
}
