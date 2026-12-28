//! Shared between the host test and a disposable Bochs build.
use crate::attention::{CacheRow, Row, Scores};
use crate::CTX;
use alloc::{vec, vec::Vec};

pub const LENGTHS: [usize; 32] = [
    1, 2, 3, 4, 7, 8, 15, 16, 17, 31, 32, 33, 63, 64, 65, 127, 128, 129, 191, 192, 193, 255, 256,
    257, 511, 512, 513, 1023, 1024, 2048, 4095, 4096,
];

pub type Apply = fn(&[CacheRow], &[CacheRow], &[Row], &mut [Row], &mut Scores);

pub fn fixture(kind: usize) -> (Vec<CacheRow>, Vec<CacheRow>, [Row; 8]) {
    let mut seed = [0x13579bdfu32, 0x2468ace1u32][kind % 2];
    let mut sample = || {
        seed ^= seed << 13;
        seed ^= seed >> 17;
        seed ^= seed << 5;
        (seed as i32 as f32) * (1. / 1073741824.)
    };
    let bf = |x: f32| (x.to_bits() >> 16) as u16;
    let mut keys = vec![[0; 128]; CTX];
    let mut values = vec![[0; 128]; CTX];
    let mut q = [[0.; 128]; 8];
    for (a, head) in q.iter_mut().enumerate() {
        for (j, x) in head.iter_mut().enumerate() {
            *x = match kind {
                0 | 1 => sample(),
                2 => {
                    if (a + j) % 2 == 0 {
                        -0.
                    } else {
                        0.
                    }
                }
                3 => {
                    if a < 4 {
                        8.
                    } else {
                        -8.
                    }
                }
                _ => unreachable!(),
            }
        }
    }
    for t in 0..CTX {
        for j in 0..128 {
            let (k, v) = match kind {
                0 | 1 => (sample(), sample()),
                2 => (1., if j % 3 == 0 { -0. } else { -1.5 }),
                3 => (if t % 3 == 0 { -8. } else { 8. }, sample()),
                _ => unreachable!(),
            };
            keys[t][j] = bf(k);
            values[t][j] = bf(v);
        }
    }
    (keys, values, q)
}

pub fn verify(reference: Apply, candidate: Apply) -> (usize, usize) {
    let sent = f32::from_bits(0x7fc05151);
    let mut wanted = vec![[sent; CTX]; 8];
    let mut seen = vec![[sent; CTX]; 8];
    let mut x = [[0.; 128]; 8];
    let mut y = [[sent; 128]; 8];
    let mut answers = 0;
    let mut weights = 0;
    for kind in 0..4 {
        let (k, v, q) = fixture(kind);
        for n in LENGTHS {
            let wanted: &mut Scores = wanted.as_mut_slice().try_into().unwrap();
            let seen: &mut Scores = seen.as_mut_slice().try_into().unwrap();
            for a in 0..8 {
                wanted[a].fill(sent);
                seen[a].fill(sent);
                y[a].fill(sent);
            }
            reference(&k[..n], &v[..n], &q, &mut x, wanted);
            candidate(&k[..n], &v[..n], &q, &mut y, seen);
            for a in 0..8 {
                for j in 0..128 {
                    assert!(x[a][j].is_finite());
                    assert_eq!(
                        x[a][j].to_bits(),
                        y[a][j].to_bits(),
                        "output {kind} {n} {a} {j}"
                    );
                }
                for t in 0..CTX {
                    if t < n {
                        assert!(wanted[a][t].is_finite());
                    } else {
                        assert_eq!(wanted[a][t].to_bits(), sent.to_bits());
                    }
                    assert_eq!(
                        wanted[a][t].to_bits(),
                        seen[a][t].to_bits(),
                        "weight {kind} {n} {a} {t}"
                    );
                }
            }
            answers += 8 * 128;
            weights += n * 8;
        }
    }
    (answers, weights)
}
