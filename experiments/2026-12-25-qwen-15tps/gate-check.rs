//! QEMU ARM1176 correctness and instruction-count proxy. No GPU timings.
#[cfg(gate_replay)]
#[path = "gate-replay.rs"]
mod replay;
use super::{
    fpscr,
    vector::{gate8, gate_run::process},
};
core::arch::global_asm!(include_str!(env!("QW_COPY")), options(raw));
unsafe extern "C" {
    fn qw_copy_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
}

fn output(n: u32) {
    let mut text = [b'0'; 12];
    text[10] = b'\n';
    text[11] = 0;
    let mut v = n;
    for j in (0..10).rev() {
        text[j] += (v % 10) as u8;
        v /= 10;
    }
    unsafe {
        core::arch::asm!("svc 0x123456",inout("r0")4u32=>_,in("r1")text.as_ptr(),options(nostack))
    };
}
fn now() -> u32 {
    unsafe { core::ptr::read_volatile(0x20003004usize as *const u32) }
}

#[inline(never)]
fn original(src: &[f32], dst: &mut [f32]) {
    assert!(src.len() == dst.len() && src.len() % 8 == 0 && !src.is_empty());
    assert_eq!(
        unsafe { qw_copy_checked(src.as_ptr(), dst.as_mut_ptr(), src.len()) },
        0
    );
    for x in dst.as_chunks_mut::<8>().0 {
        gate8(x);
    }
}
#[inline(never)]
fn inplace(src: &[f32], dst: &mut [f32]) {
    assert!(src.len() == dst.len() && src.len() % 8 == 0 && !src.is_empty());
    assert_eq!(
        unsafe { qw_copy_checked(src.as_ptr(), dst.as_mut_ptr(), src.len()) },
        0
    );
    assert!(process(None, dst));
}
#[inline(never)]
fn fused(src: &[f32], dst: &mut [f32]) {
    assert!(process(Some(src), dst));
}

fn same(a: &[f32], b: &[f32]) {
    assert!(a.len() == b.len());
    for (i, (x, y)) in a.iter().zip(b).enumerate() {
        if x.to_bits() != y.to_bits() {
            output(i as u32);
            output(x.to_bits());
            output(y.to_bits());
            panic!("SiLU differs");
        }
    }
}
fn compare(src: &[f32]) {
    let mode = fpscr();
    let mut expected = [0f32; 256];
    let mut scratch = [-42f32; 258];
    let k = src.len();
    original(src, &mut expected[..k]);
    for f in [inplace, fused] {
        f(src, &mut scratch[1..k + 1]);
        same(&expected[..k], &scratch[1..k + 1]);
        assert_eq!(scratch[0], -42.);
        assert_eq!(scratch[k + 1], -42.);
        assert_eq!(fpscr(), mode);
    }
}
pub fn check() {
    assert!(super::vector::check_gate());
    #[cfg(gate_replay)]
    replay::run();
    let mut seed = 0x12cd5678u32;
    let mut random = || {
        seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
        ((seed >> 8) as i32 - 8388608) as f32 / 8388608.
    };
    let mut x = [0f32; 256];
    compare(&[
        0.,
        -0.,
        f32::MIN_POSITIVE,
        -f32::MIN_POSITIVE,
        f32::from_bits(1),
        -f32::from_bits(1),
        80.,
        -80.,
        81.,
        -81.,
        -0.,
        0.,
        1.,
        -1.,
        2.,
        -2.,
    ]);
    for a in -116..116 {
        let h = ((a as f32 + 0.5) * core::f32::consts::LN_2).to_bits();
        // Put a near-half in one lane while all other lanes are ordinary.
        for i in 0..32 {
            x[i * 8..i * 8 + 8].fill(1.25);
            x[i * 8 + i % 8] = f32::from_bits(h - 16 + i as u32);
        }
        compare(&x);
    }
    for h in 0..1024 {
        for (j, v) in x.iter_mut().enumerate() {
            *v = (h * 256 + j) as f32 / 1600. - 81.92;
        }
        compare(&x);
        for v in &mut x {
            *v = random() * 80.;
        }
        compare(&x);
    }
    for z in [
        f32::NAN,
        f32::INFINITY,
        f32::NEG_INFINITY,
        f32::from_bits(0xffffffff),
    ] {
        for j in 0..24 {
            let mut bad = [1f32; 24];
            bad[j] = z;
            let mut y = [-1f32; 24];
            assert!(!process(Some(&bad), &mut y));
            assert!(y[j / 8 * 8..].iter().all(|x| *x == -1.));
        }
    }
    let mut data = [0f32; 9216];
    for item in &mut data {
        *item = random() * 6.;
    }
    let mut golden = [0f32; 9216];
    let mut dst = [0f32; 9216];
    for n in [4608, 9216] {
        let src = &data[..n];
        original(src, &mut golden[..n]);
        output(n as u32);
        for _ in 0..3 {
            for f in [original, inplace, fused] {
                let t = now();
                for _ in 0..8 {
                    f(src, &mut dst[..n]);
                }
                let dt = now().wrapping_sub(t);
                assert!(dt > 0);
                same(&golden[..n], &dst[..n]);
                output(dt);
            }
        }
    }
}
