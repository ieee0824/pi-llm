// Evaluate exp on a small interval in binary64, then round to FP32 once.
// Used by scalar gates and recurrence.
#[inline]
pub fn exp(x: f32) -> f32 {
    exp_intermediate(x) as f32
}

#[inline]
pub fn exp_intermediate(x: f32) -> f64 {
    if x < -104. {
        return 0.;
    }
    if x > 89. {
        return f64::INFINITY;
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
    poly * f64::from_bits(((1023 + n) as u64) << 52)
}

// In this interval exp(x) is normal in both f32 and f64. A normal
// f64 loses 29 mantissa bits in the conversion to f32. The half-way
// point is therefore 2^28. This is a property checked against the
// actual profile at build time, not a bound on arbitrary math libraries.
#[allow(dead_code)]
pub const RADIUS: i64 = 1 << 23;
#[allow(dead_code)]
pub const LIMIT: f32 = 80.;
#[allow(dead_code)]
pub fn may_correct(x: f32) -> bool {
    if x.abs() > LIMIT {
        return true;
    }
    let bits = exp_intermediate(x).to_bits();
    (bits & ((1 << 29) - 1)).abs_diff(1 << 28) <= RADIUS as u64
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
