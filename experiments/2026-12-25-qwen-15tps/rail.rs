//! Independent Rust reference for the ARM input of the three-position experiment.
core::arch::global_asm!(include_str!("rail.S"), options(raw));

extern "C" {
    fn qw_rail_pack(dst: *mut u32, src: *const f32, k: usize) -> u32;
}
fn pack(x: &[f32], dst: &mut [u32]) -> bool {
    if x.is_empty() || x.len() % 96 != 0 || dst.len() != x.len() / 96 * 69 {
        return false;
    }
    unsafe { qw_rail_pack(dst.as_mut_ptr(), x.as_ptr(), x.len() / 3) == 0 }
}

fn verify(x: &[f32], dst: &[u32]) {
    let k = x.len() / 3;
    for (g, d) in dst.chunks_exact(69).enumerate() {
        let mut vals = [[0i32; 32]; 3];
        for i in 0..3 {
            let a = &x[k * i + g * 32..][..32];
            let mut tree = [0.; 8];
            for (j, &v) in a.iter().enumerate() {
                tree[j % 8] += v.abs();
            }
            for stride in [4, 2, 1] {
                for j in 0..stride {
                    tree[j] += tree[j + stride];
                }
            }
            let denom = tree[0];
            assert_eq!(d[66 + i], (denom / 4076f32).to_bits());
            let inv = if denom == 0. { 0. } else { 4076. / denom };
            let mut ttl = 0;
            for (j, &v) in a.iter().enumerate() {
                let f = v * inv;
                // Independent ties-to-even check without magic constants.
                let mut u = f.abs() as i32;
                let frac = f.abs() - u as f32;
                u += i32::from(frac > 0.5 || (frac == 0.5 && u & 1 == 1));
                ttl += u;
                vals[i][j] = if f < 0. { -u } else { u };
            }
            assert!(ttl <= 4095);
        }
        let mut bias = [32768u32; 2];
        for j in 0..32 {
            let b = vals[1][j];
            let v = 128 - (b & 63);
            let u = v + (b >> 6) + 2;
            for (i, z) in [
                (vals[0][j] + (u << 16)) as u32,
                (vals[2][j] + (v << 16)) as u32,
            ]
            .into_iter()
            .enumerate()
            {
                assert!(z > 0 && z < 1 << 24);
                assert_eq!(d[2 * j + i], z);
                bias[i] = bias[i].wrapping_sub(z << 3);
            }
        }
        assert_eq!(&d[64..66], &bias);
    }
}

pub(super) fn check() {
    let mut x = [0f32; 4864 * 3];
    let mut dst = [0u32; 69 * 152 + 2];
    let mut seed = 73u32;
    let mode = super::fpscr();
    for k in [32, 64, 896, 4864] {
        let y = &mut x[..3 * k];
        let end = 1 + k / 32 * 69;
        for scale in [0., 1e-6, 0.001, 1., -0.25, 15.375, 1e6, 1e-19] {
            for z in y.iter_mut() {
                seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                *z = ((seed >> 8) as i32 - 8388608) as f32 * scale;
            }
            if scale == 1. {
                // Exact halves (sum = 4076) and one-hot maximum magnitude.
                for row in 0..3 {
                    let d = &mut y[k * row..][..32];
                    d.fill(0.);
                    d[0] = if row == 1 { -4076. } else { 4072. };
                    if row != 1 {
                        d[1] = 0.5;
                        d[2] = -1.5;
                        d[3] = 2.;
                    }
                }
            }
            dst.fill(0xdeadc0de);
            assert!(pack(y, &mut dst[1..end]));
            assert_eq!(super::fpscr(), mode);
            assert_eq!(dst[0], 0xdeadc0de);
            assert_eq!(dst[end], 0xdeadc0de);
            verify(y, &dst[1..end]);
        }
        for bad in [f32::INFINITY, f32::NEG_INFINITY, f32::NAN, f32::MAX] {
            for pos in [0, 31, k, k + 31, k * 2, k * 3 - 1] {
                y.fill(1.);
                y[pos] = bad;
                assert!(!pack(y, &mut dst[1..end]));
                assert_eq!(super::fpscr(), mode);
            }
        }
        assert!(!pack(&y[1..], &mut dst[1..end]));
        assert!(!pack(y, &mut dst[1..end - 1]));
    }
}
