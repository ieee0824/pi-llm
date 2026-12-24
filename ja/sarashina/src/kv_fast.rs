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

// put() rounds each component to BF16 before choosing the largest magnitude.
// There are 128 normalized significands. Keep BOTH FP32 rounding points:
// divide the peak by the limit first, then multiply by each signed code.
const fn products<const C: usize>() -> [[u32; C]; 128] {
    let limit = C / 2 - 1;
    let mut rows = [[0; C]; 128];
    let mut i = 0;
    while i < 128 {
        let peak = f32::from_bits(0x3f800000 | (i as u32) << 16);
        let scale = peak / limit as f32;
        let mut j = 0;
        while j < C {
            let product = ((j as i32 - limit as i32) as f32 * scale).to_bits();
            rows[i][j] = if product == 0 {
                0
            } else {
                // Nonzero magnitudes lie between 1/127 and 128/63.
                // Bias the exponent into 128..136, then rotate the new
                // tag to bit 31 and the original sign to bit 0.
                let exp = (product >> 23) & 255;
                assert!(exp >= 120 && exp <= 128);
                product.wrapping_add(8 << 23).rotate_left(1)
            };
            j += 1;
        }
        i += 1;
    }
    rows
}

static K_PRODUCTS: [[u32; 256]; 128] = products();
static V_PRODUCTS: [[u32; 128]; 128] = products();

struct Products<const C: usize> {
    row: &'static [u32; C],
    bias: u32,
}

impl<const C: usize> Products<C> {
    #[inline(always)]
    fn for_scale(rows: &'static [[u32; C]; 128], scale: f32) -> Option<Self> {
        let limit = C / 2 - 1;
        let bits = scale.to_bits();
        let peak = (scale * limit as f32).to_bits().wrapping_add(0x8000);
        let exp = peak >> 23;
        // A change of exponent is exact for normal, finite products.
        // At least |1*scale| must be normal. Keep one exponent in reserve
        // at the upper end, including the unused all-ones code.
        if bits < 1 << 23 || !(1..=253).contains(&exp) {
            return None;
        }
        let row = &rows[((peak >> 16) & 127) as usize];
        let bias = (exp << 23).wrapping_sub(135 << 23);
        // The source of truth is the actual stored scale. This entry
        // represents +1. Fall back even on a one-bit discrepancy.
        (row[limit + 1].rotate_right(1).wrapping_add(bias) == bits).then_some(Self { row, bias })
    }

    #[inline(always)]
    fn value(&self, code: usize) -> f32 {
        // A nonzero value has its top bit set, so the arithmetic
        // right shift selects either the entire exponent bias or zero.
        let word = self.row[code];
        #[cfg(target_arch = "arm")]
        {
            let adjusted: u32;
            // SAFETY: integer registers only, no flags or memory access.
            // Explicit instructions keep LLVM from inserting a condition.
            unsafe {
                core::arch::asm!(
                    "and {out}, {bias}, {src}, asr #31",
                    "add {out}, {out}, {src}, ror #1",
                    out = out(reg) adjusted, bias = in(reg) self.bias, src = in(reg) word,
                    options(pure, nomem, nostack, preserves_flags),
                );
            }
            f32::from_bits(adjusted)
        }
        #[cfg(not(target_arch = "arm"))]
        {
            let mask = ((word as i32) >> 31) as u32;
            f32::from_bits(word.rotate_right(1).wrapping_add(self.bias & mask))
        }
    }
}

#[cold]
#[inline(never)]
fn unusual(src: &[u8], bits: usize, emit: &mut impl FnMut(usize, f32)) {
    let mut v = [0.; HEAD];
    get(src, bits, &mut v);
    for (i, x) in v.into_iter().enumerate() {
        emit(i, x)
    }
}

#[inline(always)]
fn keys(src: &[u8; KEY], mut emit: impl FnMut(usize, f32)) {
    let scale = f32::from_le_bytes(src[..4].try_into().unwrap());
    let Some(lut) = Products::for_scale(&K_PRODUCTS, scale) else {
        return unusual(src, 8, &mut emit);
    };
    for (j, &code) in src[4..].iter().enumerate() {
        emit(j, lut.value(code as usize));
    }
}

#[inline(always)]
fn values(src: &[u8; VALUE], mut emit: impl FnMut(usize, f32)) {
    // A V row is 74 bytes. Every other scale is only two-byte aligned.
    let scale = f32::from_le_bytes(src[..4].try_into().unwrap());
    let Some(lut) = Products::for_scale(&V_PRODUCTS, scale) else {
        return unusual(src, 7, &mut emit);
    };

    for (j, b) in src[4..].as_chunks::<7>().0.iter().enumerate() {
        // Read two overlapping words, never a byte past the row. Eight
        // 7-bit codes are contained in exactly these seven bytes.
        let lo = u32::from_le_bytes([b[0], b[1], b[2], b[3]]);
        let hi = u32::from_le_bytes([b[3], b[4], b[5], b[6]]);
        for i in 0..8 {
            let c = if i < 4 {
                lo >> (i * 7)
            } else {
                hi >> (4 + (i - 4) * 7)
            };
            emit(8 * j + i, lut.value((c & 127) as usize));
        }
    }
}

#[cfg(any(test, feature = "kv-fast-bench"))]
#[inline(always)]
pub(super) fn read<const W: usize>(src: &[u8; W], out: &mut Vector) {
    const {
        assert!(W == KEY || W == VALUE);
    }
    #[cfg(feature = "kv-vfp")]
    use self::vfp::{keys, values};
    if W == KEY {
        keys(src.as_slice().try_into().unwrap(), |i, x| out[i] = x);
    } else {
        values(src.as_slice().try_into().unwrap(), |i, x| out[i] = x);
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

#[inline(always)]
fn dot(query: &[f32], row: &Vector) -> [f32; 2] {
    let (mut a, mut b) = (0., 0.);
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
        for j in 0..HEAD {
            pair[j] = mac(pair[j], a, row[j]);
            pair[j + HEAD] = mac(pair[j + HEAD], b, row[j]);
        }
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
    #[cfg(not(feature = "kv-vfp"))]
    let mut row = [0.; HEAD];
    #[cfg(feature = "kv-probe")]
    trace.mark(probe::ZERO);
    for g in 0..GROUPS {
        crate::service();
        #[cfg(feature = "kv-probe")]
        trace.mark(probe::POLL);
        let base = g * CTX;
        let col = g * PAIR;
        let keys_live = &kk[base..base + used + n];
        #[cfg(feature = "kv-vfp")]
        vfp::score(used, col, q, keys_live, scores);
        #[cfg(not(feature = "kv-vfp"))]
        if CAP == 1 {
            let pair = &q[col..col + PAIR];
            for (t, key) in keys_live.iter().enumerate() {
                let (mut a, mut b) = (0., 0.);
                keys(key, |j, x| {
                    a = mac(a, pair[j], x);
                    b = mac(b, pair[HEAD + j], x);
                });
                scores[0][0][t] = a * 0.1118034;
                scores[0][1][t] = b * 0.1118034;
            }
        } else {
            for (t, key) in keys_live.iter().enumerate() {
                keys(key, |j, x| row[j] = x);
                score_batch(t, col, t.saturating_sub(used), q, &row, scores);
            }
        }
        #[cfg(feature = "kv-probe")]
        trace.mark(probe::QK);
        for (i, heads) in scores.iter_mut().enumerate() {
            for head in heads {
                let live = &mut head[..=used + i];
                let peak = live.iter().copied().fold(f32::NEG_INFINITY, f32::max);
                let mut den = 0f64;
                for z in live.iter_mut() {
                    *z = exp(*z - peak);
                    den += f64::from(*z);
                }
                for z in live {
                    *z /= den as f32;
                }
            }
        }
        #[cfg(feature = "kv-probe")]
        trace.mark(probe::SOFTMAX);
        let vals_live = &vv[base..base + used + n];
        #[cfg(feature = "kv-vfp")]
        vfp::weighted(used, col, out, vals_live, scores);
        #[cfg(not(feature = "kv-vfp"))]
        if CAP == 1 {
            let pair = &mut out[col..col + PAIR];
            for (t, val) in vals_live.iter().enumerate() {
                let (a, b) = (scores[0][0][t], scores[0][1][t]);
                values(val, |j, x| {
                    pair[j] = mac(pair[j], a, x);
                    pair[HEAD + j] = mac(pair[HEAD + j], b, x);
                });
            }
        } else {
            for (t, val) in vals_live.iter().enumerate() {
                values(val, |j, x| row[j] = x);
                value_batch(t, col, t.saturating_sub(used), out, &row, scores);
            }
        }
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

#[cfg(feature = "kv-vfp")]
#[path = "kv_vfp.rs"]
mod vfp;
