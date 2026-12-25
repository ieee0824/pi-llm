//! Stream the 32 x values followed by their shared Q4 zero correction.
//! This layout is private to single-position QPU submissions. Retain
//! the original inputs for the ARM path, mixed-width prefill and probes.

#[inline(always)]
fn correction(group: &[f32; 32]) -> f32 {
    // Pairwise tree, so a large first coefficient or group cancellation
    // doesn't accumulate 31 sequential FP32 rounding errors.
    let mut p = [0.; 16];
    for i in 0..16 {
        p[i] = group[i] + group[i + 16];
    }
    for n in [8, 4, 2, 1] {
        for i in 0..n {
            p[i] += p[i + n];
        }
    }
    p[0] * 8.
}

pub(super) fn pack(dst: &mut [f32], x: &[f32]) {
    let (blocks, rem) = x.as_chunks::<32>();
    assert!(rem.is_empty() && dst.len() == blocks.len() * 33);
    for (d, g) in dst.chunks_exact_mut(33).zip(blocks) {
        d[..32].copy_from_slice(g);
        d[32] = correction(g);
    }
}

/// # Safety
/// q_submit checks that k is a positive multiple of 32 and <= QCols.
/// Its private QBatch * QCols output buffer cannot alias the source.
#[cfg(target_os = "none")]
#[no_mangle]
pub unsafe extern "C" fn qw_pack_center(dst: *mut f32, src: *const f32, k: usize) {
    let x = unsafe { core::slice::from_raw_parts(src, k) };
    let y = unsafe { core::slice::from_raw_parts_mut(dst, k + k / 32) };
    pack(y, x);
}

#[test]
fn retains_x_and_inserts_one_sum_per_group() {
    for k in [64, 896, 4864] {
        let x = (0..k)
            .map(|i| ((i * 71 + i / 13 + 31) % 251) as f32 / 128. - 0.9375)
            .collect::<Vec<_>>();
        let mut out = vec![f32::NAN; k + k / 32 + 2];
        pack(&mut out[1..1 + k + k / 32], &x);
        for (g, d) in x.chunks_exact(32).zip(out[1..].chunks_exact(33)) {
            assert_eq!(&d[..32], g);
            assert_eq!(d[32], g.iter().sum::<f32>() * 8.);
        }
        assert!(out[0].is_nan() && out.last().unwrap().is_nan());
    }
}

#[cfg(any(feature = "qwen-two", feature = "qwen-plane", test))]
fn pack_two(dst: &mut [f32], x: &[f32]) {
    let (a, b) = x.split_at(x.len() / 2);
    let (a, r) = a.as_chunks::<32>();
    let (b, s) = b.as_chunks::<32>();
    assert!(r.is_empty() && s.is_empty() && a.len() == b.len() && dst.len() == a.len() * 66);
    for (d, (u, v)) in dst.chunks_exact_mut(66).zip(a.iter().zip(b)) {
        for i in 0..32 {
            let scale = if i % 8 < 4 { 1.0 } else { 1.0 / 16.0 };
            d[i * 2] = u[i] * scale;
            d[i * 2 + 1] = v[i] * scale;
        }
        d[64] = correction(u);
        d[65] = correction(v);
    }
}

/// # Safety
/// q_submit checked n=2, stride=k, k%32=0, 0<k<=4864; its distinct
/// output buffer can hold at least (2*k + k/16) FP32 values.
#[cfg(all(any(feature = "qwen-two", feature = "qwen-plane"), target_os = "none"))]
#[no_mangle]
pub unsafe extern "C" fn qw_pack_two(dst: *mut f32, src: *const f32, k: usize) {
    let x = unsafe { core::slice::from_raw_parts(src, 2 * k) };
    let y = unsafe { core::slice::from_raw_parts_mut(dst, 2 * k + k / 16) };
    pack_two(y, x)
}

#[test]
fn pack_separate_columns() {
    for k in [64, 896, 4864] {
        let data = (0..k * 2)
            .map(|i| (i % 127) as f32 - 50.)
            .collect::<Vec<_>>();
        let mut dst = vec![f32::NAN; 2 * k + k / 16 + 2];
        pack_two(&mut dst[1..1 + 2 * k + k / 16], &data);
        for i in 0..2 {
            for j in 0..k {
                assert_eq!(
                    dst[1 + (j + j / 32) * 2 + i],
                    data[i * k + j] * if j % 8 < 4 { 1.0 } else { 1.0 / 16. }
                );
            }
            for g in 0..k / 32 {
                assert_eq!(
                    dst[1 + g * 66 + 64 + i],
                    8. * data[i * k + g * 32..][..32].iter().sum::<f32>()
                )
            }
        }
        assert!(dst[0].is_nan() && dst.last().unwrap().is_nan());
    }
}

#[cfg(all(any(feature = "qwen-plane", feature = "qwen-bank"), target_os = "none"))]
#[no_mangle]
pub(crate) unsafe extern "C" fn qw_pack_bank(dst: *mut f32, src: *const f32, k: usize) {
    let x = unsafe { core::slice::from_raw_parts(src, k) };
    let y = unsafe { core::slice::from_raw_parts_mut(dst, k + k / 32) };
    pack(y, x);
    for d in y.chunks_exact_mut(33) {
        for i in 0..32 {
            if i % 8 >= 4 {
                d[i] *= 0.0625
            }
        }
    }
}

// The row kernel replays one prepared group for each output slot. Keep
// the streaming kernel's left-to-right FP32 correction. The existing
// bank/two variants intentionally use the pairwise tree above.
#[cfg(test)]
fn pack_row<const N: usize>(dst: &mut [f32], x: &[f32], k: usize) {
    assert!((N == 1 || N == 2) && k % 32 == 0);
    assert_eq!(x.len(), k * N);
    assert_eq!(dst.len(), N * (k + k / 32));
    for (g, out) in dst.chunks_exact_mut(33 * N).enumerate() {
        let mut sum = [0.; N];
        for j in 0..32 {
            for a in 0..N {
                let v = x[a * k + g * 32 + j];
                sum[a] = if j == 0 { v } else { sum[a] + v };
                out[j * N + a] = if j % 8 < 4 { v } else { v * 0.0625 };
            }
        }
        for a in 0..N {
            out[32 * N + a] = 8. * sum[a];
        }
    }
}

// The ARM version explicitly sets and restores FPSCR in the same routine.
// QPU FADD is modelled with round-to-zero. Rust's normal mode is nearest.
#[cfg(all(feature = "qwen-row", target_os = "none"))]
core::arch::global_asm!(include_str!("row.S"), options(raw));

#[test]
fn row_replay_includes_one_sequential_correction_per_input() {
    fn test<const N: usize>(k: usize) {
        let len = (k + k / 32) * N;
        let mut dst = vec![f32::NAN; len + 2];
        let mut x = (0..k * N)
            .map(|i| ((i % 461) as f32 - 205.) / 107.)
            .collect::<Vec<_>>();
        // Deliberately give a different answer from a pairwise reduction.
        x[..32].fill(1.);
        x[0] = 1e9;
        x[16] = -1e9;
        pack_row::<N>(&mut dst[1..1 + len], &x, k);
        assert!(dst[0].is_nan() && dst[len + 1].is_nan());
        assert_eq!(dst[1 + 32 * N], 15. * 8.);
        for a in 0..N {
            for (g, src) in x[a * k..][..k].chunks_exact(32).enumerate() {
                let base = 1 + 33 * N * g + a;
                let mut sum = src[0];
                for (j, &v) in src.iter().enumerate() {
                    if j != 0 {
                        sum += v;
                    }
                    let scale = if j & 4 == 0 { 1. } else { 0.0625 };
                    assert_eq!(dst[base + N * j].to_bits(), (v * scale).to_bits());
                }
                assert_eq!(dst[base + N * 32].to_bits(), (8. * sum).to_bits());
            }
        }
    }
    for k in [896, 4864] {
        test::<1>(k);
        test::<2>(k);
    }
}
