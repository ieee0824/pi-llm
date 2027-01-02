//! Same cold and cache-resident shapes, with and without the Q8 dot product.
//! A vector XOR per cache line is checked against an independent byte walk.
use super::{fixture, prepare_q8, ticks, Cache, Input, Result, Run};
use crate::qwen4::store::tiles::Matrix;
use alloc::{vec, vec::Vec};

#[cfg(target_arch = "x86_64")]
#[target_feature(enable = "avx512f")]
#[inline(never)]
unsafe fn read(data: &[u8], out: &mut [[u32; 16]], tile: usize) {
    use core::arch::x86_64::*;
    assert_eq!(tile % 64, 0);
    assert_eq!(data.len(), tile * out.len());
    for (b, y) in data.chunks_exact(tile).zip(out) {
        let mut sum = _mm512_setzero_si512();
        for v in b.chunks_exact(64) {
            // SAFETY: one entire 64-byte line. No alignment is assumed.
            sum = _mm512_xor_si512(sum, unsafe { _mm512_loadu_si512(v.as_ptr().cast()) });
        }
        // SAFETY: one complete 512-bit result per 8-row unit.
        unsafe { _mm512_storeu_si512(y.as_mut_ptr().cast(), sum) }
    }
}

fn walk(run: &Run, matrix: &Matrix, stride: usize, mut out: &mut [[u32; 16]]) -> Result<()> {
    #[cfg(not(target_arch = "x86_64"))]
    {
        let _ = (run, matrix, stride, &mut out);
        Err("Q4 line walk requires x86")
    }
    #[cfg(target_arch = "x86_64")]
    {
        let tile = 8 * stride;
        let unit = if run.line_q8() { 16 } else { 8 };
        let limit = run.local().single_rows(stride) / unit * unit / 8;
        if limit == 0 || tile % 64 != 0 {
            return Err("Q4 line walk width");
        }
        for slab in matrix.slabs() {
            let n = slab.rows() / 8;
            let src = slab.bytes();
            if n == 0 || n > out.len() || n * tile != src.len() {
                return Err("Q4 line walk size");
            }
            let (dst, rest) = out.split_at_mut(n);
            out = rest;
            run.split(dst, 1, |lane, at, sums| {
                let data = &src[at * tile..][..sums.len() * tile];
                for (chunk, y) in data.chunks(limit * tile).zip(sums.chunks_mut(limit)) {
                    // SAFETY: complete tiles, protected on the executing lane.
                    lane.guard(|| unsafe { read(chunk, y, tile) })?;
                }
                Ok(())
            })?;
        }
        if !out.is_empty() {
            return Err("Q4 line walk coverage");
        }
        Ok(())
    }
}

pub(in crate::qwen4) fn check(run: &Run, task: &str, shape: &mut [u64; 5]) -> Result<u64> {
    let small = matches!(task, "line-lite" | "walk-lite" | "dot-lite");
    let read_only = matches!(task, "walk" | "walk-lite");
    let pairs = matches!(task, "dot" | "dot-lite");
    if !run.supports_prefill() || !(read_only || pairs || matches!(task, "line" | "line-lite")) {
        return Err("Q4 line probe mode");
    }
    let mut seed = 0x28c3_fa14u32;
    let mut count = 0u64;
    let mut scalar = Input::new();
    let mut q = Input::new();
    for (time, (cols, full)) in shape.iter_mut().zip([
        (256, 8192),
        (512, 2048),
        (2048, 32768),
        (4096, 2048),
        (8192, 256),
    ]) {
        // A 48-row lane reaches two triples as well as a group of
        // four followed by a tail of two. Keep the old probes unchanged.
        let rows = if small && pairs && cols == 2048 {
            // 56 rows per CPU, crossing slab boundaries with unpaired tails.
            224
        } else if small && (run.stride().is_some() || run.q8_probe_enabled()) {
            192
        } else if small {
            64
        } else {
            full
        };
        let (t, src) = fixture(cols, rows, &mut seed)?;
        let stride = t.bytes(cols)?;
        let mut cache = if small && run.q8_probe_enabled() {
            // Three slabs also exercise cross-slab lane ownership in a VM.
            // Keep a whole pair per lane for the other candidates.
            #[cfg(target_arch = "x86_64")]
            let span = run.q8_choice(t.family()) == 7;
            #[cfg(not(target_arch = "x86_64"))]
            let span = false;
            if span {
                let m = Matrix::pack_with_limit(t, &src, 64 * stride)?;
                Cache::finish(vec![(t, m)], rows * stride)?
            } else {
                Cache::one(t, &src)?
            }
        } else {
            Cache::one(t, &src)?
        };
        if run.line_q8() && cache.make_lines(true)? != stride * rows {
            return Err("Q4 line fixture size");
        }
        let matrix = cache.probe_matrix(run.line_q8())?;
        let mut ref_sums = Vec::new();
        let mut dots = Vec::new();
        let mut x: Vec<_> = (0..cols)
            .map(|i| ((i * 29 % 157) as f32 - 73.) / (17 + i / 32 % 7) as f32)
            .collect();
        if pairs && cols == 2048 {
            for (i, block) in x.chunks_exact_mut(32).enumerate() {
                let k = i / 4 % 4 * 4;
                block.fill(0.);
                match i % 4 {
                    0 => {
                        for (j, v) in block.iter_mut().enumerate() {
                            *v = (j * 29 % 31) as f32 - 15.;
                        }
                        block[k] = -127.;
                    }
                    1 | 2 => {
                        // Unit scale, exactly 255 or 256 across both halves.
                        block[k] = -127.;
                        block[k + 1] = 1.;
                        block[k + 16] = 127.;
                        block[k + 17] = if i % 4 == 2 { 1. } else { 0. };
                    }
                    _ => block.fill(127.),
                }
            }
        }
        if read_only {
            for slab in matrix.slabs() {
                for tile in slab.bytes().chunks_exact(stride * 8) {
                    let mut y = [0u32; 16];
                    for (n, w) in tile.chunks_exact(4).enumerate() {
                        y[n % 16] ^= u32::from_le_bytes([w[0], w[1], w[2], w[3]]);
                    }
                    ref_sums.push(y);
                }
            }
        } else {
            scalar.prepare(&x, false)?;
            dots.extend(
                src.data
                    .chunks_exact(stride)
                    .map(|w| scalar.dot(w).to_bits()),
            );
        }
        let mut y = vec![f32::NAN; rows + 2];
        let mut sums = vec![[0u32; 16]; rows / 8];
        let begin = run.q8_cost()[1];
        for _ in 0..if small { 1 } else { 4 } {
            y.fill(f32::NAN);
            sums.fill([0; 16]);
            let start = ticks();
            if read_only {
                walk(run, matrix, stride, &mut sums)?;
            } else {
                prepare_q8(Some(run), &mut q, &x)?;
                cache.project(run, t, &q, &x, &mut y[1..=rows])?;
            }
            run.record(1, start);
            run.record_total(start);
            if read_only {
                if sums != ref_sums {
                    return Err("Q4 line walk mismatch");
                }
            } else if !q.same_activation(&scalar)
                || !y[0].is_nan()
                || !y[rows + 1].is_nan()
                || dots.len() != rows
                || y[1..=rows]
                    .iter()
                    .zip(&dots)
                    .any(|(a, &b)| !a.is_finite() || a.to_bits() != b)
            {
                return Err("Q4 line arithmetic mismatch");
            }
            count += rows as u64;
        }
        *time = run.q8_cost()[1].wrapping_sub(begin);
        if pairs && cols == 2048 {
            let n = rows as u64 * if small { 1 } else { 4 };
            let expected = match run.dot() {
                0 => [0; 3],
                1 => [32 * n, 16 * n, 16 * n],
                _ => [0, 0, 64 * n],
            };
            if run.dot_counts() != expected {
                return Err("Q4 dot coverage");
            }
        }
    }
    Ok(count)
}
