//! Replay FFN values captured by the independent Mac QW41 forward.
//! QEMU loads the fixture at 128 MiB, above the test image and its stack.
use super::{fpscr, fused, inplace, original, same};

core::arch::global_asm!(
    ".text", ".arm", ".fpu vfp", ".balign 32",
    include_str!(env!("QW_MUL")), early=const 1u32
);
unsafe extern "C" {
    fn qw_mul_checked(src: *const f32, dst: *mut f32, n: usize) -> usize;
}
const D: usize = 4864;
const MAIN: usize = 4608;
const N: usize = 5 * 24 * 6;

fn multiply(src: &[f32], dst: &mut [f32]) -> usize {
    assert!(src.len() == dst.len() && !src.is_empty() && src.len() % 8 == 0);
    unsafe { qw_mul_checked(src.as_ptr(), dst.as_mut_ptr(), dst.len()) }
}

pub fn run() {
    let mode = fpscr();
    let words = unsafe { core::slice::from_raw_parts(0x08000000 as *const u32, N * 2 * D + 2) };
    let data = &words[..2 * N * D];
    let checksum = |x: &[u32]| {
        x.iter()
            .fold(0u32, |s, v| s.wrapping_mul(31).wrapping_add(*v))
    };
    assert_eq!(words[2 * N * D], N as u32);
    assert_eq!(words[2 * N * D + 1], checksum(data));
    let inputs = unsafe { core::slice::from_raw_parts(data.as_ptr().cast::<f32>(), data.len()) };
    let mut expected = [0f32; D];
    let mut golden = [0f32; D];
    let mut got = [-97f32; D + 2];
    for pair in inputs.chunks_exact(2 * D) {
        let (gate, up) = pair.split_at(D);
        original(gate, &mut expected);
        for i in 0..D {
            golden[i] = expected[i] * up[i]
        }
        for f in [inplace, fused] {
            got[1..=D].fill(f32::NAN);
            let dst = &mut got[1..=D];
            // Both firmware variants finish the 256 tail first. Only
            // gate-bank consumes the main tile directly from a free bank.
            inplace(&gate[MAIN..], &mut dst[MAIN..]);
            same(&expected[MAIN..], &dst[MAIN..]);
            assert_eq!(multiply(&up[MAIN..], &mut dst[MAIN..]), 0);
            f(&gate[..MAIN], &mut dst[..MAIN]);
            same(&expected[..MAIN], &dst[..MAIN]);
            assert_eq!(multiply(&up[..MAIN], &mut dst[..MAIN]), 0);
            same(&golden, dst);
            assert_eq!(got[0], -97.);
            assert_eq!(got[D + 1], -97.);
            assert_eq!(fpscr(), mode);
        }
    }
    assert_eq!(words[2 * N * D + 1], checksum(data));
    for bad in [
        f32::INFINITY,
        f32::NEG_INFINITY,
        f32::NAN,
        f32::from_bits(0xffffffff),
    ] {
        for i in 0..24 {
            let mut a = [2.; 24];
            let mut b = [3.; 24];
            a[i] = bad;
            let done = i / 8 * 8;
            assert_eq!(multiply(&a, &mut b), 24 - done);
            assert!(b[..done].iter().all(|v| *v == 6.));
            assert!(b[done..].iter().all(|v| *v == 3.));
            assert_eq!(fpscr(), mode);
        }
    }
}
