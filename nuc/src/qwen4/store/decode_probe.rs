//! Standalone, deterministic post-prefill tests. No access to model pages.
//! Scalar reference work is deliberately outside the timed region.
use super::{parallel::ticks, quant::Input, quant_rows, Result, Run};
use crate::qwen4::math;
use alloc::{vec, vec::Vec};

pub(in crate::qwen4) fn check(run: &Run, small: bool) -> Result<u64> {
    compare(run, small, false)
}

pub(in crate::qwen4) fn compare(run: &Run, small: bool, stream: bool) -> Result<u64> {
    if !run.supports_prefill() || !run.expert_plan.paired {
        return Err("Q4 decode CPU");
    }
    let mut seed = 0x48b7_21adu32;
    let mut count = 0;
    let mut q = Input::new();
    let reps = if small { 1 } else { 8 };
    for cols in [512, 2048] {
        let rows = if small && stream {
            64
        } else if small {
            28
        } else {
            4 * 2048
        };
        let stride = cols / 256 * 144;
        let mut memory = vec![0u8; 1 + rows * stride];
        let data = &mut memory[1..];
        for (i, b) in data.chunks_exact_mut(144).enumerate() {
            for v in b.iter_mut() {
                seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                *v = (seed >> 24) as u8;
            }
            if i % 7 == 0 {
                b[4..].fill(255);
            }
            if i % 7 == 1 {
                b[4..16].fill(0);
            }
            b[1] = (b[1] & 0x87) | 0x24;
            b[3] = (b[3] & 0x87) | 0x18;
        }
        let x: Vec<_> = (0..cols)
            .map(|i| match (i / 256) % 4 {
                0 => 127.,
                2 => -127.,
                _ => ((i * 31 % 251) as f32 - 126.) / 3.,
            })
            .collect();
        q.prepare(&x, true)?;
        let gold: Vec<_> = data
            .chunks_exact(stride)
            .map(|b| q.dot(b).to_bits())
            .collect();
        let packed = if stream {
            if let Some(word) = run.stream_q4() {
                let stride = super::quant::stream::stride(cols)?;
                let mut slab = super::tiles::Slab::new(rows, stride)?;
                super::quant::stream::pack(data, cols, slab.bytes_mut())?;
                Some((slab, stride, word))
            } else {
                None
            }
        } else {
            None
        };
        let mut out = vec![f32::NAN; rows];
        for _ in 0..reps {
            let start = ticks();
            run.split(&mut out, 1, |lane, first, y| {
                if let Some((slab, size, word)) = &packed {
                    let source = &slab.bytes()[first * size..][..y.len() * size];
                    super::stream::expert_rows(lane, &q, source, *size, y, *word)
                } else {
                    let source = &data[first * stride..][..y.len() * stride];
                    quant_rows(lane, true, &q, source, stride, y)
                }
            })?;
            run.record(4, start);
            run.record_total(start);
            check_bits(&out, &gold)?;
            count += rows;
            out.fill(f32::NAN);
        }
    }
    if stream {
        count += super::stream::probe_router(run, small)?;
    } else if run.decode_hc() {
        let n = if small { 32 } else { 2048 };
        let x: Vec<_> = (0..n * 4)
            .map(|i| ((i * 31 % 251) as f32 - 126.) / 47.)
            .collect();
        let g: Vec<_> = (0..n * 4)
            .map(|i| ((i * 53 % 509) as f32 - 254.) / 19.)
            .collect();
        let gold: Vec<_> = (0..n)
            .map(|i| {
                (0..4)
                    .fold(0., |a, c| {
                        math::fma(x[i + c * n], math::sigmoid(g[i + c * n]), a)
                    })
                    .to_bits()
            })
            .collect();
        let mut out = vec![0.; n];
        run.split(&mut out, 8, |lane, k, dst| {
            let streams = core::array::from_fn(|c| {
                let r = c * n + 8 * k..c * n + 8 * k + dst.len();
                (&x[r.clone()], &g[r])
            });
            math::sigmoid_mix(lane, streams, dst)
        })?;
        check_bits(&out, &gold)?;
        count += n;
    }
    run.validate()?;
    Ok(count as u64)
}

pub(super) fn check_bits(out: &[f32], gold: &[u32]) -> Result<()> {
    if !out.iter().all(|v| v.is_finite())
        || !out.iter().map(|v| v.to_bits()).eq(gold.iter().copied())
    {
        return Err("Q4 decode bits");
    }
    Ok(())
}

#[test]
fn short_rows_and_signed_groups() {
    if !super::supported() {
        return;
    }
    for name in ["kp-tvfast", "z-tvfast", "b-tvfast", "h-tvfast", "x-tvfast"] {
        if !Run::decode_supported(name) {
            continue;
        }
        let run = Run::new(name, 4, true).unwrap();
        assert_eq!(check(&run, true), Ok(if run.decode_hc() { 88 } else { 56 }));
    }
}
