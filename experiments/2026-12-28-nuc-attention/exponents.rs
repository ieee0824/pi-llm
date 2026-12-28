//! Additional test-only vectors for the exact AVX-512 exponential.
use core::arch::x86_64::*;

pub fn samples() -> [f32; 4096] {
    let edge = [
        -80f32.next_up(),
        -80.,
        -80f32.next_down(),
        80f32.next_up(),
        80.,
        80f32.next_down(),
        0.,
        -0.,
        f32::from_bits(1),
        -f32::from_bits(1),
        f32::MIN_POSITIVE,
        -f32::MIN_POSITIVE,
        f32::MIN,
        f32::MAX,
        -f32::INFINITY,
        f32::INFINITY,
    ];
    let mut seed = 0x6174746eu32;
    core::array::from_fn(|i| match i {
        0..16 => edge[i],
        16..712 => {
            let b = ((i - 16) / 3) as f32 - 115.5;
            let x = b / core::f32::consts::LOG2_E;
            [x.next_down(), x, x.next_up()][(i - 16) % 3]
        }
        _ => {
            seed ^= seed << 13;
            seed ^= seed >> 17;
            seed ^= seed << 5;
            (seed as i32 as f32) * (1. / 33554432.)
        }
    })
}

#[target_feature(enable = "avx512f")]
pub unsafe fn check(xs: &[f32; 4096], out: &mut [f32; 4096]) {
    for (input, output) in xs
        .as_chunks::<16>()
        .0
        .iter()
        .zip(out.as_chunks_mut::<16>().0)
    {
        unsafe {
            let x = _mm512_loadu_ps(input.as_ptr());
            _mm512_storeu_ps(output.as_mut_ptr(), crate::wide_exp::exp16(x));
        }
    }
}
