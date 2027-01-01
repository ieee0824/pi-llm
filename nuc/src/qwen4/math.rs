//! CPU rounding used in the comparison against the pinned GGML build.
//! The scalar and vector exponentials there use different approximations.
pub(super) use super::quant::fma;
mod coefficients;
mod sigmoid;
mod silu;
pub(super) use sigmoid::{sigmoid_batch, sigmoid_mix};
pub(super) use silu::{silu_batch, softmax_batch, softmax_masked_batch};

#[inline]
pub(super) fn sqrt(x: f32) -> f32 {
    crate::net::sqrt(x as f64) as f32
}

use super::{portable, rounding};
static PROFILE: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/q4-math.bin"));

#[inline]
pub(super) fn exp(x: f32) -> f32 {
    rounding::apply(PROFILE, 0, x, portable::exp(x))
}

// Match the coefficient bits and FMA tree in ggml_v_expf for AArch64
// (ggml/src/ggml-cpu/vec.h at e7cf044, derived from Arm optimized routines).
// Scalar implementation, including on x86. License in ggml.LICENSE.
#[inline]
fn vector_exp(x: f32) -> f32 {
    let c = f32::from_bits;
    let z = fma(x, c(0x3fb8aa3b), 12582912.);
    let n = z - 12582912.;
    if n.abs() > 126. {
        return exp(x);
    }
    let b = fma(-n, c(0x35bfbe8e), fma(-n, c(0x3f317200), x));
    let u = b * b;
    let lo = fma(c(0x3e2aaf33), b, c(0x3efffedb));
    let hi = fma(c(0x3c072010), b, c(0x3d2b9f17));
    let j = fma(fma(hi, u, lo), u, c(0x3f7ffff6) * b);
    let scale = c(((n as i32 + 127) as u32) << 23);
    fma(j, scale, scale)
}

#[inline]
pub(super) fn sigmoid(x: f32) -> f32 {
    1.0 / (1.0 + exp(-x))
}

#[inline]
pub(super) fn silu(x: f32) -> f32 {
    x / (1.0 + vector_exp(-x))
}

#[inline]
pub(super) fn softplus(x: f32) -> f32 {
    if x > 20.0 {
        return x;
    }
    rounding::apply(PROFILE, 1, x, portable::log1p(exp(x)))
}

#[inline]
pub(super) fn reduce16(mut sums: [f32; 16]) -> f32 {
    for stride in [8, 4] {
        for i in 0..stride {
            sums[i] += sums[i + stride];
        }
    }
    (sums[0] + sums[1]) + (sums[2] + sums[3])
}

#[inline]
pub(super) fn dot(x: &[f32], y: &[f32]) -> f32 {
    debug_assert_eq!(x.len(), y.len());
    let mut sums = [0.; 16];
    for (i, (&a, &b)) in x.iter().zip(y).enumerate() {
        sums[i % 16] = fma(a, b, sums[i % 16]);
    }
    reduce16(sums)
}

pub(super) fn rms(x: &mut [f32], weight: &[f32]) {
    debug_assert_eq!(x.len(), weight.len());
    let sum = x.iter().map(|&v| (v * v) as f64).sum::<f64>();
    let inv = 1.0 / sqrt((sum / x.len() as f64) as f32 + 1e-6);
    for (v, &w) in x.iter_mut().zip(weight) {
        *v = (*v * inv) * w;
    }
}

pub(super) fn softmax(x: &mut [f32]) {
    let max = x.iter().copied().fold(f32::NEG_INFINITY, f32::max);
    let mut sum = 0.0f64;
    for row in x.chunks_mut(4) {
        let mut g = [0.; 4];
        for (v, a) in row.iter_mut().zip(&mut g) {
            *v = vector_exp(*v - max);
            *a = *v;
        }
        sum += ((g[0] + g[1]) + (g[2] + g[3])) as f64;
    }
    let inv = (1.0 / sum) as f32;
    for v in x {
        *v *= inv;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn text_rotation_matches_pinned_mac_coefficients() {
        assert!(coefficients::CORRECTIONS
            .windows(2)
            .all(|w| w[0].0 < w[1].0));
        for (pos, index, sin, cos) in [
            (0, 0, 0, 0x3f800000),
            (400, 25, 0x3ab229f4, 0x3f7ffff0),
            (442, 4, 0x3f2e3d5e, 0xbf3b8dd6),
        ] {
            let mut theta = pos as f32;
            for _ in 0..index {
                next_angle(&mut theta);
            }
            let (s, c) = next_angle(&mut theta);
            assert_eq!((s.to_bits(), c.to_bits()), (sin, cos));
        }
    }

    #[test]
    fn activations_for_delta_gates() {
        for i in -2000..=2000 {
            let x = i as f32 * 0.05;
            let expected = (x as f64).exp().ln_1p() as f32;
            assert!((softplus(x) - expected).abs() <= 2.4e-7 + expected * 1.2e-7);
            assert!((sigmoid(x) - (1.0 / (1.0 + (-(x as f64)).exp())) as f32).abs() < 2.4e-7);
        }
        let mut v = [-1234.0, 10.0, 10.0];
        softmax(&mut v);
        assert_eq!(v, [0.0, 0.5, 0.5]);
    }
}

// Each IMRoPE axis has the same position for text. Only the first
// 64 elements rotate, arranged as two 32-element halves.
pub(super) fn rope(x: &mut [f32], pos: usize) {
    debug_assert!(matches!(x.len(), 128 | 256) && pos < super::MAX_CTX);
    let mut theta = pos as f32;
    for i in 0..32 {
        rotate_pair(x, i, next_angle(&mut theta));
    }
}

// The same 32 angles apply to every K and Q head at this position.
pub(super) struct Rotation([(f32, f32); 32]);

impl Rotation {
    pub(super) fn new(pos: usize) -> Self {
        debug_assert!(pos < super::MAX_CTX);
        let mut theta = pos as f32;
        Self(core::array::from_fn(|_| next_angle(&mut theta)))
    }

    pub(super) fn apply(&self, x: &mut [f32]) {
        debug_assert_eq!(x.len(), 256);
        for (i, &pair) in self.0.iter().enumerate() {
            rotate_pair(x, i, pair);
        }
    }
}

#[inline]
fn next_angle(theta: &mut f32) -> (f32, f32) {
    let pair = angle(*theta);
    *theta *= 0.6042964; // (10^7)^(-2/64) in binary32
    pair
}

#[inline]
fn rotate_pair(x: &mut [f32], i: usize, (s, c): (f32, f32)) {
    let (a, b) = (x[i], x[i + 32]);
    // Round the second product before adding the first with FMA.
    x[i] = fma(a, c, -b * s);
    x[i + 32] = fma(a, s, b * c);
}

fn angle(theta: f32) -> (f32, f32) {
    let table = coefficients::CORRECTIONS;
    if let Ok(i) = table.binary_search_by_key(&theta.to_bits(), |v| v.0) {
        let (_, s, c) = table[i];
        return (f32::from_bits(s), f32::from_bits(c));
    }
    portable_angle(theta)
}

fn portable_angle(theta: f32) -> (f32, f32) {
    // theta in [0,32767]. Reduce to +/- pi/4 and evaluate in binary64.
    use core::f64::consts::{FRAC_2_PI, FRAC_PI_2};
    let n = (theta as f64 * FRAC_2_PI + 0.5) as usize;
    let r = theta as f64 - (n as f64) * FRAC_PI_2;
    let z = -r * r;
    let mut s = 1.;
    let mut c = 1.;
    for j in (1..=7).rev() {
        let k = (2 * j) as f64;
        s = 1. + s * z / (k * (k + 1.));
        c = 1. + c * z / (k * (k - 1.));
    }
    let (s, c) = ((s * r) as f32, c as f32);
    match n & 3 {
        0 => (s, c),
        1 => (c, -s),
        2 => (-s, -c),
        _ => (-c, s),
    }
}

#[cfg(test)]
#[test]
fn text_rotary_across_context() {
    let k = (1e7f32).powf(-2. / 64.);
    assert_eq!(k, 0.6042964f32);
    for pos in 0..super::MAX_CTX {
        let mut v = [1.; 256];
        v[32..64].fill(0.);
        let mut cached = v;
        Rotation::new(pos).apply(&mut cached);
        rope(&mut v, pos);
        assert_eq!(cached.map(f32::to_bits), v.map(f32::to_bits));
        let mut theta = pos as f32;
        for i in 0..32 {
            let (s, c) = theta.sin_cos();
            assert!((v[i] - c).abs() < 1.2e-7);
            assert!((v[32 + i] - s).abs() < 1.2e-7);
            theta *= k;
        }
        assert_eq!(v[64..], [1.; 192]);
    }
}
