pub(crate) fn sqrt(x: f64) -> f64 {
    #[cfg(target_arch = "arm")]
    unsafe {
        let y: f64;
        core::arch::asm!("vsqrt.f64 {y}, {x}",y=out(dreg_low16)y,x=in(dreg_low16)x,
                         options(pure,nomem,nostack));
        y
    }
    #[cfg(all(target_os = "uefi", target_arch = "x86_64"))]
    {
        use core::arch::x86_64::{_mm_cvtsd_f64, _mm_set_sd, _mm_sqrt_sd};
        // The x64 EFI build targets SSE2, but does not link libm.
        unsafe {
            let a = _mm_set_sd(x);
            _mm_cvtsd_f64(_mm_sqrt_sd(a, a))
        }
    }
    #[cfg(not(any(target_arch = "arm", all(target_os = "uefi", target_arch = "x86_64"))))]
    {
        x.sqrt()
    }
}

// Range reduction and a short series on |r| <= ln(2)/2. Split ln(2)
// prevents cancellation when the exponent is large.
#[inline(always)]
fn exp_parts(x: f32) -> (f32, f32) {
    let x = x.min(80.0);
    let n = (x * core::f32::consts::LOG2_E + if x < 0.0 { -0.5 } else { 0.5 }) as i32;
    let r = (x - n as f32 * 0.6933594) + n as f32 * 0.00021219444;
    (f32::from_bits(((127 + n) as u32) << 23), r)
}

pub(crate) fn exp(x: f32) -> f32 {
    if x < -80.0 {
        return 0.0;
    }
    let (scale, r) = exp_parts(x);
    let p = 1.0
        + r * (1.0
            + r * (0.5
                + r * (1.0 / 6.0
                    + r * (1.0 / 24.0 + r * (1.0 / 120.0 + r * (1.0 / 720.0 + r / 5040.0))))));
    scale * p
}

// Independent Horner chains. Keep the innermost division and all the
// rounding points of exp; multiplying by a reciprocal changes some bits.
#[cfg(any(feature = "gate-2", feature="qwen", test))]
#[inline(always)]
fn activate_block<const W: usize>(dest: &mut [f32; W]) {
    let mut scales = [0.0f32; W];
    let mut r = [0.0f32; W];
    for j in 0..W {
        let x = -dest[j];
        if x < -80.0 {
            continue;
        }
        (scales[j], r[j]) = exp_parts(x);
    }
    let mut poly = r.map(|v| 1.0 / 720.0 + v / 5040.0);
    for c in [1.0 / 120.0, 1.0 / 24.0, 1.0 / 6.0, 0.5, 1.0, 1.0] {
        for j in 0..W {
            poly[j] = c + r[j] * poly[j];
        }
    }
    for j in 0..W {
        dest[j] /= 1.0 + scales[j] * poly[j];
    }
}
