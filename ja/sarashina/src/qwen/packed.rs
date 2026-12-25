//! Optional W4A8 experiment. Only two-position FFN panels use this input
//! stream. The model, FP32 group scales and BF16 cache are never modified.
const G: usize = 32;
const SIGN: bool = cfg!(feature = "qwen-signed");
pub(super) const RECORD: usize = G + 3 + 4 * SIGN as usize;
// Maximum weight L1 over all QW41 C FFN main rows is 207. Each of
// the two signed 16-bit sums is therefore bounded by 207*158=32706.
// Re-scan the model before permitting this mode on different weights.
#[cfg(all(feature = "qwen-limit", target_os = "none"))]
const _: () = assert!(crate::MODEL_CRC == 0xbe34_a60c);
#[cfg(all(feature = "qwen-limit", feature = "qwen-l1"))]
compile_error!("choose one accumulator bound");
#[cfg(all(feature = "qwen-low", feature = "qwen-signed"))]
compile_error!("low is a two-sided biased pack, not the nibble-flip format");
const LEVEL: f32 = if cfg!(feature = "qwen-l1") || cfg!(feature = "qwen-low") {
    4076.
} else if cfg!(feature = "qwen-limit") {
    158.
} else {
    127.
};

fn params(x: &[f32; G], high: bool) -> Option<(f32, f32)> {
    let mut peak = 0;
    for &v in x {
        peak = peak.max(v.to_bits() & 0x7fffffff);
    }
    if peak == 0 {
        return Some((0., 0.));
    }
    let mut a = f32::from_bits(peak);
    if !a.is_finite() {
        return None;
    }
    if cfg!(feature = "qwen-l1") || (cfg!(feature = "qwen-low") && !high) {
        // At most 4076+32/2 plus FP32 round-off, below 4095.
        // The high part of a 24-bit product must also be <= 255.
        let mut lane = [0.; 8];
        for (i, v) in x.iter().enumerate() {
            lane[i % 8] += v.abs();
        }
        for d in [4, 2, 1] {
            for i in 0..d {
                lane[i] += lane[i + d];
            }
        }
        a = if high { lane[0].max(a * 16.) } else { lane[0] };
    }
    let level = if cfg!(feature = "qwen-low") && high {
        127.
    } else {
        LEVEL
    };
    let inv = level / a;
    if !a.is_finite() || !inv.is_finite() {
        return None;
    }
    Some((inv, a / level))
}

// Adding 1.5*2^23 aligns the units bit at the low bit of the mantissa.
// The input is already bounded by 4095. ARM uses round-to-nearest-even.
#[inline(always)]
fn quantize(x: f32) -> u32 {
    const OFFSET: f32 = 12582912.;
    (x + OFFSET).to_bits().wrapping_sub(OFFSET.to_bits())
}

fn pack(dst: &mut [u32], src: &[f32]) -> Option<()> {
    let (a, b) = src.split_at(src.len() / 2);
    if a.len() != b.len() || a.is_empty() || a.len() % G != 0 || dst.len() != a.len() / G * RECORD {
        return None;
    }
    for ((u, v), out) in a
        .as_chunks::<G>()
        .0
        .iter()
        .zip(b.as_chunks::<G>().0)
        .zip(dst.as_chunks_mut::<RECORD>().0)
    {
        let (ia, sa) = params(u, false)?;
        let (ib, sb) = params(v, true)?;
        let mut budgets = [0u32; 2];
        let mut adjust = if SIGN { 32768u32 } else { 0x80008000 };
        for i in 0..G {
            let l = quantize(u[i] * ia);
            let h = quantize(v[i] * ib);
            if cfg!(any(feature = "qwen-l1", feature = "qwen-low")) {
                budgets[0] += (l as i32).unsigned_abs();
                budgets[1] += (h as i32).unsigned_abs();
                if budgets[0] > 4095 || budgets[1] > 4095 || (h as i32).unsigned_abs() > 255 {
                    return None;
                }
            }
            let both = (h << 16).wrapping_add(l);
            let p = if SIGN {
                let word = 9 * (i / 8) + 8;
                if i % 8 == 0 {
                    out[word] = 0;
                }
                let abs = (both as i32).unsigned_abs();
                if (both as i32) < 0 {
                    out[word] |= 15 << ((i % 4) * 8 + (i / 4 % 2) * 4);
                    adjust = adjust.wrapping_add(abs);
                }
                abs
            } else {
                both.wrapping_add(128 << 16)
            };
            out[i + SIGN as usize * (i / 8)] = p;
            adjust = adjust.wrapping_sub(p << 3);
        }
        out[RECORD - 3] = adjust;
        out[RECORD - 2] = sa.to_bits();
        out[RECORD - 1] = sb.to_bits();
    }
    Some(())
}

#[cfg(all(target_os = "none", feature = "qwen-pack-vfp"))]
mod producer {
    macro_rules! assemble {
        ($config:literal) => {
            core::arch::global_asm!($config, include_str!("pack8.S"), options(raw));
        };
    }
    #[cfg(feature = "qwen-low")]
    assemble!(".set Q_L1,2\n.set Q_SIGN,0\n.set Q_LEVEL,0x457ec000");
    #[cfg(not(any(feature = "qwen-signed", feature = "qwen-low")))]
    assemble!(".set Q_L1,0\n.set Q_SIGN,0\n.set Q_LEVEL,0x42fe0000");
    #[cfg(all(
        feature = "qwen-signed",
        not(any(feature = "qwen-limit", feature = "qwen-l1"))
    ))]
    assemble!(".set Q_L1,0\n.set Q_SIGN,1\n.set Q_LEVEL,0x42fe0000");
    #[cfg(feature = "qwen-limit")]
    assemble!(".set Q_L1,0\n.set Q_SIGN,1\n.set Q_LEVEL,0x431e0000");
    #[cfg(feature = "qwen-l1")]
    assemble!(".set Q_L1,1\n.set Q_SIGN,1\n.set Q_LEVEL,0x457ec000");
}

#[cfg(all(target_os = "none", feature = "qwen-pack-vfp"))]
fn vfp(out: &mut [u32], input: &[f32]) -> bool {
    extern "C" {
        fn qw_pack8_vfp(dst: *mut u32, a: *const f32, b: *const f32, k: usize) -> u32;
    }
    let k = input.len() / 2;
    assert!(k > 0 && k % G == 0 && input.len() == 2 * k && out.len() == k / G * RECORD);
    unsafe { qw_pack8_vfp(out.as_mut_ptr(), input.as_ptr(), input.as_ptr().add(k), k) == 0 }
}

#[cfg(all(target_os = "none", feature = "qwen-pack-vfp"))]
pub(super) fn check_pack(x: &[f32], scratch: &mut [f32]) -> Result<(), u32> {
    // The checked form compares every bit, including both FP32 scales,
    // with the independent scalar producer, before any integer GPU job.
    let tmp = unsafe {
        core::slice::from_raw_parts_mut(scratch.as_mut_ptr().cast::<u32>(), scratch.len())
    };
    let mut probe = [0f32; 128];
    for (i, f) in probe[..32].iter_mut().enumerate() {
        *f = i as f32 - 15.5;
    }
    probe[30] = 127.;
    probe[31] = -127.;
    probe[64..96].fill(-127.);
    for src in [&probe[..], &x[..1792], &x[..9728]] {
        let words = src.len() / 2 / G * RECORD;
        let (gold, buf) = tmp.split_at_mut(words);
        let out = &mut buf[..words];
        pack(gold, src).ok_or(26u32)?;
        if !vfp(out, src) || out != gold {
            return Err(26);
        }
    }
    for invalid in [f32::NAN, f32::INFINITY, f32::NEG_INFINITY] {
        for lane in [0, 31, 32, 63] {
            let mut bad = [1f32; 64];
            bad[lane] = invalid;
            if vfp(&mut tmp[..RECORD], &bad) {
                return Err(26);
            }
        }
    }
    Ok(())
}

/// # Safety
/// Only called by the two-column panel path with contiguous inputs and a
/// separate 16 * 4864 word HAL scratch, before publishing its contents.
#[cfg(target_os = "none")]
#[no_mangle]
pub unsafe extern "C" fn qw_pack8(dst: *mut f32, src: *const f32, k: usize) -> u32 {
    if k != 896 && k != 4864 {
        return 1;
    }
    let output = unsafe { core::slice::from_raw_parts_mut(dst.cast::<u32>(), (k / G) * RECORD) };
    let input = unsafe { core::slice::from_raw_parts(src, k * 2) };
    #[cfg(feature = "qwen-pack-vfp")]
    return u32::from(!vfp(output, input));
    #[cfg(not(feature = "qwen-pack-vfp"))]
    u32::from(pack(output, input).is_none())
}

#[cfg(target_os = "none")]
pub(crate) fn enable(on: bool) {
    extern "C" {
        fn hal_q_mix(enabled: u32);
    }
    unsafe { hal_q_mix(on as u32) }
}

#[cfg(all(target_os = "none", feature = "qwen-packed8"))]
pub(super) fn check(
    gate: super::Matrix<'_>,
    up: super::Matrix<'_>,
    down: super::Matrix<'_>,
    x: &[f32],
    y: &mut [f32],
    worst: &mut f32,
) -> Result<(), u32> {
    extern "C" {
        fn hal_q_observed(i: u32) -> u32;
        fn hal_q_mix_calls() -> u32;
    }
    for (i, word) in [0x04fffff6, (-3f32).to_bits(), (-32767f32).to_bits(), 640]
        .into_iter()
        .enumerate()
    {
        if unsafe { hal_q_observed(i as u32) } != word {
            return Err(23);
        }
    }
    #[cfg(feature = "qwen-pack-vfp")]
    check_pack(x, y)?;
    let mut calls = 0;
    for m in [gate.rows(0, 4608), up.rows(0, 4608), down.rows(0, 768)] {
        let k = m.cols;
        if (k == 4864 && cfg!(feature = "qwen-pack-up"))
            || (k == 896 && cfg!(feature = "qwen-pack-down"))
        {
            continue;
        }
        let (actual, tmp) = y.split_at_mut(2 * m.rows);
        let quantized = &mut tmp[..2 * k];
        for (chunk, (g, values)) in x[..2 * k]
            .as_chunks::<G>()
            .0
            .iter()
            .zip(quantized.chunks_exact_mut(G))
            .enumerate()
        {
            let (inverse, scale) = params(g, chunk >= k / G).ok_or(14u32)?;
            for (&src, dst) in g.iter().zip(values) {
                // Use the individual signed integers, without packing or
                // carry correction, for the independent CPU dot product.
                *dst = (quantize(src * inverse) as i32) as f32 * scale;
            }
        }
        m.gpu(&x[..2 * k], 2, actual, m.rows, false, || {})?;
        calls += 1;
        for (a, row) in actual.chunks_exact(m.rows).enumerate() {
            for base in (0..m.rows).step_by(16) {
                let i = base + (base / 16) % 16;
                let want = m.dot(i, &quantized[a * k..][..k]);
                let rel = (want - row[i]).abs() / (1. + want.abs());
                if !rel.is_finite() || rel > 0.0002 {
                    return Err(24);
                }
                *worst = worst.max(rel);
            }
        }
        crate::service();
    }
    if unsafe { hal_q_mix_calls() } != calls {
        return Err(25);
    }
    Ok(())
}

#[test]
fn bound_and_roundtrip() {
    for i in -8190..=8190 {
        let v = i as f32 / 2.;
        assert_eq!(quantize(v) as i32, v.round_ties_even() as i32);
    }
    for k in [32, 896, 4864] {
        let mut x: Vec<_> = (0..2 * k)
            .map(|j| ((j * 3551 + j / 17) % 3001) as f32 - 1500.)
            .collect();
        x[..32].fill(0.);
        let mut dst = vec![0xffff_ffff; (k / G) * RECORD + 2];
        pack(&mut dst[1..=(k / G) * RECORD], &x).unwrap();
        assert_eq!(dst[0], u32::MAX);
        assert_eq!(dst.last(), Some(&u32::MAX));
        for (g, data) in dst[1..].chunks_exact(RECORD).enumerate() {
            let mut want = [0, 0];
            let mut sum = data[RECORD - 3];
            let mut correction = 0;
            for i in 0..32 {
                let p = data[i + SIGN as usize * (i / 8)];
                assert!(p <= 0xffffff);
                let w = (i as i32 % 16) - 8;
                for a in 0..2 {
                    let group = &x[g * G + a * k..][..G];
                    let (inv, scale) = params(group.try_into().unwrap(), a == 1).unwrap();
                    let q = (group[i] * inv).round_ties_even() as i32;
                    assert_eq!(f32::from_bits(data[RECORD - 2 + a]), scale);
                    want[a] += q * w;
                }
                let mut code = (w + 8) as u32;
                if SIGN {
                    let mask = (data[i / 8 * 9 + 8] >> ((i % 4) * 8 + (i / 4 % 2) * 4)) & 15;
                    assert!(mask == 0 || mask == 15);
                    code ^= mask;
                } else {
                    correction += code;
                }
                sum = sum.wrapping_add(code * p);
            }
            let value = sum.wrapping_sub(correction << 23) ^ 0x8000;
            assert_eq!([value as i16 as i32, (value >> 16) as i16 as i32], want)
        }
    }
}

#[test]
fn invalid_input() {
    for bad in [f32::NAN, f32::INFINITY, f32::NEG_INFINITY] {
        let mut x = [0.; 64];
        x[38] = bad;
        assert!(pack(&mut [0; RECORD], &x).is_none());
    }
    assert!(pack(&mut [0; RECORD], &[1.; 63]).is_none());
    assert!(pack(&mut [0; RECORD - 1], &[1.; 64]).is_none());
}
