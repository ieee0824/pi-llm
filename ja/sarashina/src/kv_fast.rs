//! K8V7 attention for the fixed 80-column grouped-query heads.
//! The persistent rows and the reduction order match the generic evaluator.
use super::*;

pub(super) const KEY: usize = width(8);
pub(super) const VALUE: usize = width(7);
const PAIR: usize = 2 * HEAD;
const _: () =
    assert!(HEAD == 80 && KEY == 84 && VALUE == 74 && GROUPS * PAIR == D && GROUPS * HEAD == KV);

type Scores = [[f32; CTX]; 2];
type Vector = [f32; HEAD];

#[cfg_attr(feature = "kv-vfp", path = "kv_vfp.rs")]
#[cfg_attr(not(feature = "kv-vfp"), path = "kv_scalar.rs")]
mod kernel;

#[cfg(any(test, feature = "kv-fast-bench"))]
#[inline(always)]
pub(super) fn read<const W: usize>(src: &[u8; W], out: &mut Vector) {
    const {
        assert!(W == KEY || W == VALUE);
    }
    if W == KEY {
        kernel::keys(src.as_slice().try_into().unwrap(), |i, x| out[i] = x);
    } else {
        #[cfg(feature = "kv-vfp")]
        kernel::values(src.as_slice().try_into().unwrap(), out);
        #[cfg(not(feature = "kv-vfp"))]
        kernel::values(src.as_slice().try_into().unwrap(), |i, x| out[i] = x);
    }
}

// VFPv2 VMLA rounds the product, then adds it to the accumulator. Do not
// substitute a fused operation (including f32::mul_add).
#[inline(always)]
fn mac(mut acc: f32, x: f32, y: f32) -> f32 {
    #[cfg(target_arch = "arm")]
    // SAFETY: start.S enables scalar VFPv2 before inference. Only scalar
    // registers are used, without pointers or a change to the VFP mode.
    unsafe {
        core::arch::asm!("vmla.f32 {acc}, {x}, {y}", acc=inout(sreg) acc,
            x=in(sreg) x, y=in(sreg) y, options(pure,nomem,nostack));
    }
    #[cfg(not(target_arch = "arm"))]
    {
        acc += x * y;
    }
    acc
}

// QEMU cannot directly chain a branch across a target page. Give
// short scalar loops a fresh 64-byte region. The jump skips padding.
// This hint is deliberately absent from the Pi's vector implementation.
#[inline(always)]
fn align_inner() {
    #[cfg(all(target_arch = "arm", not(feature = "kv-vfp")))]
    // SAFETY: local forward branch only. Registers and flags are unchanged.
    unsafe {
        core::arch::asm!(
            "b 2f",
            ".balign 64",
            "2:",
            options(nostack, nomem, preserves_flags)
        );
    }
}

#[inline(always)]
fn dot(query: &[f32], row: &Vector) -> [f32; 2] {
    let (mut a, mut b) = (0., 0.);
    align_inner();
    for j in 0..HEAD {
        a = mac(a, query[j], row[j]);
        b = mac(b, query[HEAD + j], row[j]);
    }
    [a * 0.1118034, b * 0.1118034]
}

#[inline(always)]
fn score_batch(t: usize, col: usize, first: usize, q: &[f32], row: &Vector, scores: &mut [Scores]) {
    for (i, s) in scores.iter_mut().enumerate().skip(first) {
        let off = i * D + col;
        [s[0][t], s[1][t]] = dot(&q[off..off + PAIR], row);
    }
}

#[inline(always)]
fn value_batch(
    t: usize,
    col: usize,
    first: usize,
    out: &mut [f32],
    row: &Vector,
    scores: &[Scores],
) {
    for (i, s) in scores.iter().enumerate().skip(first) {
        let off = i * D + col;
        let pair = &mut out[off..off + PAIR];
        let (a, b) = (s[0][t], s[1][t]);
        align_inner();
        for j in 0..HEAD {
            pair[j] = mac(pair[j], a, row[j]);
            pair[j + HEAD] = mac(pair[j + HEAD], b, row[j]);
        }
    }
}

// Flip the magnitude bits of a negative float, so signed integer max
// gives the FP32 maximum. The transform is its own inverse.
#[inline(always)]
fn ordered(bits: i32) -> i32 {
    bits ^ ((bits >> 31) & 0x7fff_ffff)
}

// Independent Horner chains. Sum in the original order with f64, round
// the denominator once, and retain the final FP32 divisions.
#[inline(never)]
fn softmax(live: &mut [f32]) {
    const W: usize = 8;
    let high = live
        .iter()
        .map(|v| ordered(v.to_bits() as i32))
        .max()
        .unwrap();
    let mut peak = f32::from_bits(ordered(high) as u32);
    if !peak.is_finite() {
        peak = live.iter().copied().fold(f32::NEG_INFINITY, f32::max);
    }
    let mut den = 0f64;
    let (blocks, tail) = live.as_chunks_mut::<W>();
    for block in blocks {
        let (mut scales, mut r) = ([0f32; W], [0f32; W]);
        for i in 0..W {
            let x = block[i] - peak;
            // x is nonpositive: no upper clamp and both signs of zero
            // round to the same exponent. Preserve exp's NaN handling.
            if x >= -80.0 {
                let n = (x * core::f32::consts::LOG2_E - 0.5) as i32;
                r[i] = (x - n as f32 * 0.6933594) + n as f32 * 0.00021219444;
                scales[i] = f32::from_bits(((127 + n) as u32) << 23);
            } else if x.is_nan() {
                (scales[i], r[i]) = exp_parts(x);
            }
        }
        // Only for |r| < 0.35 and this non-fused FP32 polynomial:
        // its final bits agree with division by 5040 (see range.txt
        // in experiments/2026-12-24-competitive-softmax).
        let mut p = r.map(|v| 1.0 / 720.0 + v * (1.0f32 / 5040.0));
        for c in [1.0 / 120.0, 1.0 / 24.0, 1.0 / 6.0, 0.5, 1., 1.] {
            for i in 0..W {
                p[i] = c + r[i] * p[i];
            }
        }
        for i in 0..W {
            block[i] = scales[i] * p[i];
        }
        for &v in block.iter() {
            den += f64::from(v);
        }
    }
    for z in tail {
        *z = exp(*z - peak);
        den += f64::from(*z);
    }
    for z in live {
        *z /= den as f32;
    }
}

#[inline(never)]
fn compute<const CAP: usize>(
    cache: &mut DeviceLayer,
    used: usize,
    q: &mut [f32],
    k: &mut [f32],
    v: &[f32],
    out: &mut [f32],
    #[cfg(feature = "kv-probe")] trace: &mut impl probe::Measure,
) {
    const {
        assert!(CAP == 1 || CAP == BATCH);
    }
    #[cfg(feature = "kv-probe")]
    trace.begin();
    let n = q.len() / D;
    assert!(n > 0 && n <= CAP && used + n <= CTX);
    let (kk, vv) = cache.0.split_at_mut(GROUPS * CTX * KEY);
    let kk = kk.as_chunks_mut::<KEY>().0;
    let vv = vv.as_chunks_mut::<VALUE>().0;
    for i in 0..n {
        rotate(&mut q[i * D..(i + 1) * D], used + i);
        rotate(&mut k[i * KV..(i + 1) * KV], used + i);
        for g in 0..GROUPS {
            let row = g * CTX + used + i;
            let src = i * KV + g * HEAD;
            put(&mut kk[row], &k[src..src + HEAD], 8);
            put(&mut vv[row], &v[src..src + HEAD], 7);
        }
    }
    #[cfg(feature = "kv-probe")]
    trace.mark(probe::APPEND);
    out.fill(0.);
    let mut scratch = [[[0.; CTX]; 2]; CAP];
    let scores = &mut scratch[..n];
    #[cfg(feature = "kv-probe")]
    trace.mark(probe::ZERO);
    for g in 0..GROUPS {
        crate::service();
        #[cfg(feature = "kv-probe")]
        trace.mark(probe::POLL);
        let base = g * CTX;
        let col = g * PAIR;
        let keys_live = &kk[base..base + used + n];
        kernel::score(used, col, q, keys_live, scores);
        #[cfg(feature = "kv-probe")]
        trace.mark(probe::QK);
        for (i, heads) in scores.iter_mut().enumerate() {
            for head in heads {
                softmax(&mut head[..=used + i]);
            }
        }
        #[cfg(feature = "kv-probe")]
        trace.mark(probe::SOFTMAX);
        let vals_live = &vv[base..base + used + n];
        kernel::weighted(used, col, out, vals_live, scores);
        #[cfg(feature = "kv-probe")]
        trace.mark(probe::PV);
    }
}

#[inline(always)]
pub(super) fn dispatch(
    cache: &mut DeviceLayer,
    used: usize,
    q: &mut [f32],
    k: &mut [f32],
    v: &[f32],
    out: &mut [f32],
    #[cfg(feature = "kv-probe")] trace: &mut impl probe::Measure,
) {
    // The single-query specialization uses 16 KiB for scores rather
    // than reserving and clearing the full 256 KiB prefill buffer.
    if q.len() == D {
        compute::<1>(
            cache,
            used,
            q,
            k,
            v,
            out,
            #[cfg(feature = "kv-probe")]
            trace,
        )
    } else {
        compute::<BATCH>(
            cache,
            used,
            q,
            k,
            v,
            out,
            #[cfg(feature = "kv-probe")]
            trace,
        )
    }
}

pub(super) fn attention(
    cache: &mut DeviceLayer,
    used: usize,
    q: &mut [f32],
    k: &mut [f32],
    v: &[f32],
    out: &mut [f32],
) {
    #[cfg(feature = "kv-probe")]
    let mut trace = probe::Trace::<1>::default();
    dispatch(
        cache,
        used,
        q,
        k,
        v,
        out,
        #[cfg(feature = "kv-probe")]
        &mut trace,
    );
    #[cfg(all(feature = "kv-probe", target_os = "none"))]
    crate::accel::kv_time(&trace.us);
}

#[cfg(test)]
mod tests {
    use super::*;

    fn check(input: &[f32]) {
        let mut reference = input.to_vec();
        let peak = reference.iter().copied().fold(f32::NEG_INFINITY, f32::max);
        let mut sum = 0f64;
        for v in &mut reference {
            *v = exp(*v - peak);
            sum += f64::from(*v);
        }
        let mut out = input.to_vec();
        softmax(&mut out);
        for (i, (want, got)) in reference.into_iter().zip(out).enumerate() {
            assert_eq!(
                (want / sum as f32).to_bits(),
                got.to_bits(),
                "len={}, pos={i}",
                input.len()
            );
        }
    }

    #[test]
    fn softmax_matches_scalar_exp_through_tail_and_cutoff() {
        let base = [
            0.,
            -0.,
            -0.3465736,
            -0.34657356,
            -f32::MIN_POSITIVE,
            -79.99999,
            -80.,
            -80.00001,
            -90.,
            -1.,
            -16.,
            -f32::MAX,
            0.,
            -0.1,
            -0.3,
            -0.2,
            -0.4,
        ];
        for n in 1..=base.len() {
            check(&base[..n]);
        }
        let mut state = 0x8b91_27feu32;
        for n in [3, 4, 7, 8, 9, 15, 16, 17, 63, 129, 511, 2047, 2048] {
            let mut values: Vec<f32> = (0..n)
                .map(|_| {
                    state = state.wrapping_mul(1664525).wrapping_add(1013904223);
                    (state as i32 as f32) * 4.1e-8
                })
                .collect();
            check(&values);
            values.iter_mut().for_each(|v| *v = -v.abs());
            check(&values);
            values.fill(-0.125);
            check(&values);
        }
    }
}
