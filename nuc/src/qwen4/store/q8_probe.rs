//! Deterministic comparisons before the first page is uploaded. Only the
//! projection itself (including its input conversion) enters the timers.
use super::{
    panels::Cache, parallel::ticks, prepare_q8, quant::Input, Kind, Result, Run, Source, Tensor,
};
use crate::qwen4::decoder::prefill::Batch;
use alloc::{vec, vec::Vec};

mod block;
mod line;
pub(in crate::qwen4) use block::{check as check_blocks, input_groups};
pub(in crate::qwen4) use line::check as check_line;

struct Split {
    cut: usize,
    data: Vec<u8>,
}

impl Source for Split {
    fn span(&self, at: usize) -> Option<&[u8]> {
        let end = if at < self.cut {
            self.cut
        } else {
            self.data.len()
        };
        self.data.get(at..end)
    }
}

fn activations(run: &Run) -> Result<()> {
    let mut base = Input::new();
    let mut candidate = Input::new();
    let mut src = [0.; 129];
    let x = &mut src[1..];
    let mut compare = |v: &[f32]| -> Result<()> {
        let a = base.prepare(v, false);
        let b = prepare_q8(Some(run), &mut candidate, v);
        if a != b || !base.same_activation(&candidate) {
            return Err("Q4 activation mismatch");
        }
        Ok(())
    };
    compare(x)?;
    // Exercise all quarter and lane permutations, ties, signed zero, and
    // the binary16 normal/subnormal boundary with four distinct maxima.
    for p in 0..32 {
        for (g, row) in x.chunks_exact_mut(32).enumerate() {
            let scale = [1., 1. / 32768., 1. / 16777216., 0.0137][g];
            for (j, v) in row.iter_mut().enumerate() {
                *v = match j % 8 {
                    0 => -0.,
                    1 => 0.5,
                    2 => -1.5,
                    3 => 126.5,
                    4 => -126.5,
                    _ => j as f32 * 0.7 - 11.25,
                } * scale;
            }
            row[(p + 7 * g) % 32] = if p % 2 == 0 {
                -127. * scale
            } else {
                127. * scale
            };
        }
        compare(x)?;
    }
    for peak in [
        f32::from_bits(1),
        f32::MIN_POSITIVE,
        1e-20,
        127. / 33554432.,
        127. * 65504.,
        127. * 65520.,
        f32::MAX,
        f32::NEG_INFINITY,
        f32::INFINITY,
        f32::from_bits(0xff80_0001),
        f32::NAN,
    ] {
        for pos in [0, 31, 48, 79, 96, 127] {
            x.fill(-0.);
            x[pos] = peak;
            compare(x)?;
        }
    }
    Ok(())
}

fn fixture(cols: usize, rows: usize, random: &mut u32) -> Result<(Tensor, Split)> {
    let t = Tensor {
        kind: Kind::Q8,
        start: 0,
        cols,
        rows,
        experts: 1,
    };
    let stride = t.bytes(cols)?;
    let mut src = Split {
        cut: stride * 17 + 3,
        data: vec![0; stride * rows],
    };
    for (j, b) in src.data.chunks_exact_mut(34).enumerate() {
        for c in b.iter_mut() {
            *random = random.wrapping_mul(1664525).wrapping_add(1013904223);
            *c = (*random >> 24) as u8;
        }
        b[1] = (b[1] & 0x87) | 0x28;
        if j % 13 == 0 {
            let d = [0x8001u16, 0x3c01, 0xba79, 1, 0][j % 5];
            b[..2].copy_from_slice(&d.to_le_bytes());
            b[2] = 0x80;
            b[33] = 0x7f;
        }
    }
    Ok((t, src))
}

fn compare_batch(run: &Run, cache: &Cache, t: Tensor, src: &Split) -> Result<usize> {
    let rows = t.rows;
    let stride = t.bytes(t.cols)?;
    let x: Vec<_> = (0..t.cols * 4)
        .map(|i| match i / t.cols {
            0 => 0.,
            1 => ((i * 17 % 251) as f32 - 125.) * 0.3,
            2 => {
                if i % 3 == 0 {
                    -1.
                } else {
                    1.
                }
            }
            _ => ((i * 29 % 257) as f32 - 77.) / 51.,
        })
        .collect();
    let mut inputs: [Input; 4] = core::array::from_fn(|_| Input::new());
    let mut scalar = Input::new();
    let mut checked = 0;
    let mut tiles = vec![[[f32::NAN; 8]; 4]; rows / 8];
    for n in [4, 2] {
        tiles.fill([[f32::NAN; 8]; 4]);
        cache.project_batch(
            run,
            t,
            &x[..t.cols * n],
            &mut inputs[..n],
            &mut tiles,
            Batch::Pair,
        )?;
        for (p, v) in x.chunks_exact(t.cols).enumerate() {
            scalar.prepare(v, false)?;
            for (i, raw) in src.data.chunks_exact(stride).enumerate() {
                let got = tiles[i / 8][p][i % 8];
                if p >= n {
                    if got.to_bits() != f32::NAN.to_bits() {
                        return Err("Q4 Q8 pair tail");
                    }
                } else if !got.is_finite() || got.to_bits() != scalar.dot(raw).to_bits() {
                    return Err("Q4 Q8 pair values");
                } else {
                    checked += 1;
                }
            }
        }
    }
    Ok(checked)
}

pub(in crate::qwen4) fn check(run: &Run, bench: bool, shape: &mut [u64; 5]) -> Result<u64> {
    if !run.supports_prefill() || run.seeded() {
        return Err("Q4 Q8 mode");
    }
    if !bench {
        activations(run)?;
    }
    let mut count = 0;
    let mut scalar = Input::new();
    let mut q = Input::new();
    let mut random = 0x83c27be1u32;
    for (elapsed, (cols, full)) in shape.iter_mut().zip([
        (256, 2048),
        (512, 2048),
        (2048, 12288),
        (4096, 2048),
        (8192, 256),
    ]) {
        // 24 rows per lane in the small check so both 16+8 and 8+8+8
        // occur. The large QKVZ matrix also crosses a 16 MiB packed slab.
        let rows = if bench { full } else { 96 };
        let (t, src) = fixture(cols, rows, &mut random)?;
        let stride = t.bytes(cols)?;
        let cache = Cache::one(t, &src)?;
        let x: Vec<_> = (0..cols)
            .map(|i| ((i * 29 % 157) as f32 - 73.) / (17 + i / 32 % 7) as f32)
            .collect();
        scalar.prepare(&x, false)?;
        let reference: Vec<_> = src
            .data
            .chunks_exact(stride)
            .map(|row| scalar.dot(row).to_bits())
            .collect();
        let mut y = vec![f32::NAN; rows + 2];
        let begin = run.q8_cost()[1];
        for _ in 0..if bench { 8 } else { 1 } {
            y.fill(f32::NAN);
            let start = ticks();
            prepare_q8(Some(run), &mut q, &x)?;
            cache.project(run, t, &q, &x, &mut y[1..=rows])?;
            run.record(1, start);
            run.record_total(start);
            if !q.same_activation(&scalar)
                || !y[0].is_nan()
                || !y[rows + 1].is_nan()
                || y[1..=rows]
                    .iter()
                    .zip(&reference)
                    .any(|(g, &r)| !g.is_finite() || g.to_bits() != r)
            {
                return Err("Q4 Q8 projection mismatch");
            }
            count += rows;
        }
        *elapsed = run.q8_cost()[1].wrapping_sub(begin);
        if !bench && matches!(cols, 2048 | 4096) {
            count += compare_batch(run, &cache, t, &src)?;
        }
    }
    Ok(count as u64)
}

#[test]
fn all_q8_kernels_require_wide_state_and_agree_when_supported() {
    for name in ["pfast", "vfast", "tfast", "ffast", "tvfast", "fvfast"] {
        assert!(Run::q8_name(name) && Run::packed_name(name));
        let run = Run::new(name, 4, super::supported()).unwrap();
        let result = check(&run, false, &mut [0; 5]);
        if super::supported() {
            assert_eq!(result, Ok(1632));
        } else {
            assert_eq!(result, Err("Q4 Q8 mode"));
        }
        run.validate().unwrap();
    }
    assert!(!Run::q8_name("sfast"));
    assert!(!Run::q8_name("other"));
}
