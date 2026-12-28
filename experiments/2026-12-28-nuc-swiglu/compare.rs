//! Synthetic comparisons only. With wide kernels the guard is entered once per row.
use crate::swiglu::math::{narrow, wide, Row, F};
use alloc::{vec, vec::Vec};

fn fill(kind: usize, gate: &mut [f32], up: &mut [f32], seed: &mut u32) {
    let edges = [
        0.,
        -0.,
        f32::from_bits(1),
        -f32::from_bits(1),
        f32::MIN_POSITIVE,
        -f32::MIN_POSITIVE,
        80f32.next_up(),
        80.,
        80f32.next_down(),
        (-80f32).next_up(),
        -80.,
        (-80f32).next_down(),
        f32::MAX,
        f32::MIN,
        1.,
        -1.,
        13.5,
        -13.5,
        0.3465736,
        -0.3465736,
    ];
    let factors = [
        1.,
        -1.,
        0.,
        -0.,
        0.25,
        -0.25,
        f32::MIN_POSITIVE,
        -f32::MIN_POSITIVE,
        0.5,
    ];
    let mut draw = || {
        *seed ^= *seed << 13;
        *seed ^= *seed >> 17;
        *seed ^= *seed << 5;
        (*seed as i32 as f32) * (1. / 2147483648.)
    };
    for (i, (x, y)) in gate.iter_mut().zip(up).enumerate() {
        if kind == 2 {
            *x = edges[i % edges.len()];
            *y = factors[(i / edges.len()) % factors.len()];
        } else {
            *x = draw() * if kind == 0 { 10. } else { 128. };
            *y = draw() * 7.;
        }
    }
}

pub fn verify() -> (usize, usize, usize) {
    let sentinel = f32::from_bits(0x7fc05151);
    let mut checked = 0;
    let mut saves = 0;
    let mut tests = 0;
    for (kind, mut seed) in [0x51a0173du32, 0xc0defeed, 0].into_iter().enumerate() {
        for n in [1, 2, 3, 4, 16] {
            let mut gate = vec![sentinel; F * n + 2];
            let mut up = vec![sentinel; F * n + 2];
            fill(kind, &mut gate[1..=F * n], &mut up[1..=F * n], &mut seed);
            let original: Vec<u32> = up.iter().map(|v| v.to_bits()).collect();
            let mut reference = gate.clone();
            for (g, u) in reference[1..=F * n]
                .chunks_exact_mut(F)
                .zip(up[1..=F * n].chunks_exact(F))
            {
                crate::net::activate_slice(g);
                crate::net::combine::<true>(g, u);
            }
            assert!(reference[1..=F * n].iter().all(|v| v.is_finite()));
            for version in 0..3 {
                let mut result = gate.clone();
                let rows = result[1..=F * n].as_chunks_mut::<F>().0;
                let factors = up[1..=F * n].as_chunks::<F>().0;
                for (g, u) in rows.iter_mut().zip(factors) {
                    let _: &Row = u;
                    if version == 0 {
                        narrow(g, u);
                    } else {
                        let ok = crate::panel::with_wide_state(|| unsafe {
                            if version == 1 {
                                wide::<1>(g, u)
                            } else {
                                wide::<2>(g, u)
                            }
                        });
                        assert!(ok);
                        saves += 1;
                    }
                }
                assert!(up.iter().zip(&original).all(|(x, b)| x.to_bits() == *b));
                for (i, (v, w)) in reference.iter().zip(&result).enumerate() {
                    assert_eq!(v.to_bits(), w.to_bits(), "case {kind} {n} {version} {i}");
                }
                assert_eq!(result[0].to_bits(), sentinel.to_bits());
                assert_eq!(result[F * n + 1].to_bits(), sentinel.to_bits());
                tests += 1;
                checked += F * n;
            }
        }
    }
    (tests, checked, saves)
}
