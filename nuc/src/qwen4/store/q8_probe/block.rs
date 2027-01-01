//! Paired and four-position Q8 probes on identical inputs, before upload.
use super::{fixture, ticks, Batch, Cache, Input, Result, Run};
use alloc::vec;

pub(in crate::qwen4) fn check(
    run: &Run,
    reverse: Option<bool>,
    shape: &mut [u64; 5],
) -> Result<u64> {
    if !run.supports_prefill() || run.seeded() {
        return Err("Q4 block mode");
    }
    shape.fill(0);
    let mut count = 0;
    let mut rng = 0x50c9a6d5;
    let mut q = core::array::from_fn::<_, 4, _>(|_| Input::new());
    let mut scalar = Input::new();
    // (columns, rows, index for pair, optional index for quad).
    let shapes = if reverse.is_some() {
        [
            (512, 2048, 0, None),
            (2048, 512, 1, Some(2)),
            (2048, 12288, 3, Some(4)),
        ]
    } else {
        [
            (512, 96, 0, None),
            (2048, 96, 1, Some(2)),
            (4096, 96, 3, None),
        ]
    };
    for (cols, rows, pair, quad) in shapes {
        let (t, data) = fixture(cols, rows, &mut rng)?;
        let stride = t.bytes(cols)?;
        let cache = Cache::one(t, &data)?;
        let mut x = vec![0.0; 4 * cols];
        let mut reference = vec![0; 4 * rows];
        for (p, input) in x.chunks_exact_mut(cols).enumerate() {
            for (i, v) in input.iter_mut().enumerate() {
                *v = match p {
                    0 => ((i * 31 % 233) as f32 - 100.) / 13.,
                    1 => 0.,
                    2 => {
                        if i % 2 == 0 {
                            -1.
                        } else {
                            1.
                        }
                    }
                    _ => ((i * 53 % 271) as f32 - 134.) / 4096.,
                };
            }
            scalar.prepare(input, false)?;
            for (r, raw) in data.data.chunks_exact(stride).enumerate() {
                reference[p * rows + r] = scalar.dot(raw).to_bits();
            }
        }
        let mut dst = vec![[[f32::NAN; 8]; 4]; rows / 8];
        let mut trial = |op: Batch, n: usize, slot: usize| -> Result<()> {
            dst.fill([[f32::NAN; 8]; 4]);
            let begin = run.q8_cost()[1];
            let start = ticks();
            cache.project_batch(run, t, &x[..n * cols], &mut q[..n], &mut dst, op)?;
            run.record(1, start);
            run.record_total(start);
            shape[slot] += run.q8_cost()[1].wrapping_sub(begin);
            for p in 0..4 {
                for r in 0..rows {
                    let v = dst[r / 8][p][r % 8];
                    if p < n {
                        if !v.is_finite() || v.to_bits() != reference[p * rows + r] {
                            return Err("Q4 block mismatch");
                        }
                        count += 1;
                    } else if v.to_bits() != f32::NAN.to_bits() {
                        return Err("Q4 block tail");
                    }
                }
            }
            Ok(())
        };
        if let Some(reverse) = reverse {
            for _ in 0..8 {
                if let Some(slot) = quad.filter(|_| reverse) {
                    trial(Batch::Quad, 4, slot)?;
                }
                trial(Batch::Pair, 4, pair)?;
                if let Some(slot) = quad.filter(|_| !reverse) {
                    trial(Batch::Quad, 4, slot)?;
                }
            }
        } else {
            trial(Batch::Pair, 2, pair)?;
            trial(Batch::Pair, 4, pair)?;
            if let Some(slot) = quad {
                trial(Batch::Quad, 4, slot)?;
            }
        }
    }
    Ok(count)
}

#[test]
fn separate_widths_and_quads_require_wide_support() {
    let wide = super::super::supported();
    let run = Run::new("tvfast", 4, wide).unwrap();
    let result = check(&run, None, &mut [0; 5]);
    if wide {
        assert_eq!(result, Ok(2112));
        assert_eq!(run.stats().jobs, 7);
        assert_eq!(run.stats().work, [21; 4]);
    } else {
        assert_eq!(result, Err("Q4 block mode"));
    }
    run.validate().unwrap();
}

/// Synthetic input IDs are unnecessary. Check all output rows against
/// scalar GGUF, with different inputs on either side of each quartet.
pub(in crate::qwen4) fn input_groups(run: &Run) -> Result<usize> {
    let mut seed = 0xbc75a531;
    let mut inputs: [Input; 16] = core::array::from_fn(|_| Input::new());
    let mut scalar = Input::new();
    let mut count = 0;
    for (cols, op) in [(512, Batch::Pair), (2048, Batch::Quad), (4096, Batch::Pair)] {
        const ROWS: usize = 32;
        let (t, data) = fixture(cols, ROWS, &mut seed)?;
        let stride = t.bytes(cols)?;
        let cache = Cache::one(t, &data)?;
        let mut x = vec![0.; 16 * cols];
        let mut expected = [[0u32; ROWS]; 16];
        for (p, values) in x.chunks_exact_mut(cols).enumerate() {
            for (i, v) in values.iter_mut().enumerate() {
                if p != 10 {
                    *v = (((i * 29 + p * 19) % 239) as f32 - 121.) / (p + 1) as f32;
                }
            }
            scalar.prepare(values, false)?;
            for (y, row) in expected[p].iter_mut().zip(data.data.chunks_exact(stride)) {
                *y = scalar.dot(row).to_bits();
            }
        }
        for n in [8, 16] {
            let mut y = [[[f32::NAN; 8]; 16]; ROWS / 8];
            cache.project_batch(run, t, &x[..n * cols], &mut inputs[..n], &mut y, op)?;
            for (r, tile) in y.iter().enumerate() {
                for (p, row) in tile.iter().enumerate() {
                    for (k, &v) in row.iter().enumerate() {
                        if p < n {
                            if !v.is_finite() || v.to_bits() != expected[p][r * 8 + k] {
                                return Err("Q4 prompt probe mismatch");
                            }
                            count += 1;
                        } else if !v.is_nan() {
                            return Err("Q4 prompt probe overwrite");
                        }
                    }
                }
            }
        }
    }
    Ok(count)
}
