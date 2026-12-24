//! Scalar VFP execution for QEMU. Decode into the two accumulators
//! for a single input. During prefill, share a row across all live queries.
use super::*;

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
pub(super) fn keys(src: &[u8; KEY], mut emit: impl FnMut(usize, f32)) {
    let scale = f32::from_le_bytes(src[..4].try_into().unwrap());
    let Some(lut) = Products::for_scale(&K_PRODUCTS, scale) else {
        return unusual(src, 8, &mut emit);
    };
    align_inner();
    for (j, &code) in src[4..].iter().enumerate() {
        emit(j, lut.value(code as usize));
    }
}

#[inline(always)]
pub(super) fn values(src: &[u8; VALUE], mut emit: impl FnMut(usize, f32)) {
    // A V row is 74 bytes. Every other scale is only two-byte aligned.
    let scale = f32::from_le_bytes(src[..4].try_into().unwrap());
    let Some(lut) = Products::for_scale(&V_PRODUCTS, scale) else {
        return unusual(src, 7, &mut emit);
    };

    align_inner();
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

#[inline(never)]
fn single_score(col: usize, q: &[f32], keys_live: &[[u8; KEY]], scores: &mut [Scores]) {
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
}
#[inline(never)]
fn single_weighted(col: usize, out: &mut [f32], vals_live: &[[u8; VALUE]], scores: &[Scores]) {
    let pair = &mut out[col..col + PAIR];
    for (t, val) in vals_live.iter().enumerate() {
        let (a, b) = (scores[0][0][t], scores[0][1][t]);
        values(val, |j, x| {
            pair[j] = mac(pair[j], a, x);
            pair[HEAD + j] = mac(pair[HEAD + j], b, x);
        });
    }
}

#[inline(never)]
pub(super) fn score(used: usize, col: usize, q: &[f32], live: &[[u8; KEY]], scores: &mut [Scores]) {
    if scores.len() == 1 {
        return single_score(col, q, live, scores);
    }
    let mut row = [0.; HEAD];
    for (t, key) in live.iter().enumerate() {
        keys(key, |j, x| row[j] = x);
        score_batch(t, col, t.saturating_sub(used), q, &row, scores);
    }
}

#[inline(never)]
pub(super) fn weighted(
    used: usize,
    col: usize,
    out: &mut [f32],
    live: &[[u8; VALUE]],
    scores: &[Scores],
) {
    if scores.len() == 1 {
        return single_weighted(col, out, live, scores);
    }
    let mut row = [0.; HEAD];
    for (t, val) in live.iter().enumerate() {
        values(val, |j, x| row[j] = x);
        value_batch(t, col, t.saturating_sub(used), out, &row, scores);
    }
}
