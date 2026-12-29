// Evaluate exp on a small interval in binary64, then round to FP32 once.
// Used by scalar gates and recurrence.
#[inline]
pub fn exp(x: f32) -> f32 {
    if x < -104. {
        return 0.;
    }
    if x > 89. {
        return f32::INFINITY;
    }
    let x = x as f64;
    let n = (x * core::f64::consts::LOG2_E + 0.5f64.copysign(x)) as i32;
    let r = x - n as f64 * core::f64::consts::LN_2;
    let mut poly = 1. / 479001600.;
    for k in [
        39916800., 3628800., 362880., 40320., 5040., 720., 120., 24., 6., 2., 1., 1.,
    ] {
        poly = 1. / k + r * poly;
    }
    (poly * f64::from_bits(((1023 + n) as u64) << 52)) as f32
}

// log1p of the already rounded nonnegative exponential.
#[inline]
pub fn log1p(v: f32) -> f32 {
    let z = v as f64;
    let (n, r) = if z < 1. {
        (0, z)
    } else {
        let w = 1.0 + z;
        let n = ((w.to_bits() >> 52) as i32) - 1023;
        let r = f64::from_bits(w.to_bits() - ((n as u64) << 52)) - 1.0;
        (n, r)
    };
    let t = r / (2.0 + r);
    let u = t * t;
    let mut sum = 1. / 29.;
    for k in (0..14).rev() {
        sum = 1. / (2 * k + 1) as f64 + u * sum;
    }
    (n as f64 * core::f64::consts::LN_2 + 2. * t * sum) as f32
}
