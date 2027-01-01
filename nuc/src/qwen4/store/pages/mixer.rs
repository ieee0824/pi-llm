//! Before model upload, exercise the full HC shapes on the NUC or
//! one 8-row tile per shape on the emulator.
use super::super::{bf16, dense_dot, panels::Cache, parallel::ticks, quant::Input};
use super::{fixture_for, lookup, Kind, Result, Run, NAMES};
use alloc::{vec, vec::Vec};

pub(in crate::qwen4) fn check(run: &Run, small: bool) -> Result<usize> {
    if !run.supports_prefill() || run.seeded() {
        return Err("Q4 HC probe configuration");
    }
    let mut count = 0;
    let mut q: [Input; 4] = core::array::from_fn(|_| Input::new());
    let mut scalar = Input::new();
    let mut crossing = vec![0; 4 * 8192 * 2];
    let mut tiles = vec![[[f32::NAN; 8]; 4]; 12288 / 8];
    for name in [NAMES[0], "hc_attn_up.weight", NAMES[1], "hc_ffn_up.weight"] {
        let mut t = lookup(0, name).ok_or("Q4 HC probe name")?;
        if small {
            t.rows = 8;
        }
        let mut src = fixture_for(t)?;
        let stride = t.bytes(t.cols)?;
        if t.rows == 260 {
            src.cut = 257 * stride + 17;
        }
        let cache = Cache::one(t, &src)?;
        #[cfg(target_arch = "x86_64")]
        let cache = if small && run.prompt.exact() && t.kind == Kind::Bf16 {
            let mut fixture = cache;
            fixture.exact_fixture()?;
            fixture
        } else {
            cache
        };
        let x: Vec<f32> = (0..4 * t.cols)
            .map(|i| match i / t.cols {
                0 => ((i * 29 % 157) as f32 - 73.) / 51.,
                1 => {
                    if i % 3 == 0 {
                        0.
                    } else {
                        -0.
                    }
                }
                2 => ((i * 13 % 151) as f32 - 51.) / 256.,
                _ => {
                    f32::from_bits(0x3f008000 + (i as u32 % 123) * 65536)
                        * if i % 2 == 0 { -1. } else { 1. }
                }
            })
            .collect();
        for n in [4, 2] {
            for tile in &mut tiles[..t.rows.div_ceil(8)] {
                tile.fill([f32::NAN; 8]);
            }
            let first = ticks();
            cache.mixer(
                run,
                &src,
                t,
                &x[..n * t.cols],
                &mut q[..n],
                &mut tiles,
                &mut crossing,
            )?;
            run.record(if t.kind == Kind::Q8 { 1 } else { 2 }, first);
            run.record_total(first);
            for (p, values) in x.chunks_exact(t.cols).take(n).enumerate() {
                let bf = if t.kind == Kind::Bf16 {
                    values.iter().copied().map(bf16).collect::<Vec<_>>()
                } else {
                    scalar.prepare(values, false)?;
                    Vec::new()
                };
                for (j, row) in src.data.chunks_exact(stride).enumerate() {
                    let expected = if t.kind == Kind::Q8 {
                        scalar.dot(row)
                    } else {
                        dense_dot(t.kind, &bf, row)
                    };
                    if !expected.is_finite()
                        || tiles[j / 8][p][j % 8].to_bits() != expected.to_bits()
                    {
                        return Err("Q4 HC probe value");
                    }
                    count += 1;
                }
            }
            if tiles[..t.rows.div_ceil(8)]
                .iter()
                .any(|b| b[n..].iter().flatten().any(|v| !v.is_nan()))
                || (t.rows == 260
                    && tiles[32][..n]
                        .iter()
                        .any(|a| a[4..].iter().any(|v| !v.is_nan())))
            {
                return Err("Q4 HC probe padding");
            }
        }
    }
    Ok(count)
}

#[test]
fn both_panel_widths_preserve_all_values_and_injection_tail() {
    if !super::super::supported() {
        return;
    }
    for (small, count) in [(true, 192), (false, 101424)] {
        let run = Run::new("tvfast", 4, true).unwrap();
        assert_eq!(check(&run, small), Ok(count));
        run.validate().unwrap();
        let stats = run.stats();
        if small {
            assert_eq!(stats.jobs, 0);
            assert_eq!(stats.work, [8, 0, 0, 0]);
            assert_eq!(stats.entered, [28, 0, 0, 0]);
        } else {
            assert_eq!(stats.jobs, 20);
            assert_eq!(stats.work, [1068; 4]);
            assert_eq!(stats.entered, [312, 300, 300, 300]);
        }
    }
}

#[test]
fn scratch_and_split_tail_must_be_complete() {
    if !super::super::supported() {
        return;
    }
    let t = lookup(0, NAMES[1]).unwrap();
    let mut src = fixture_for(t).unwrap();
    let mut q: [Input; 2] = core::array::from_fn(|_| Input::new());
    let cache = Cache::one(t, &src).unwrap();
    let run = Run::new("tvfast", 4, true).unwrap();
    let mut tiles = vec![[[0.; 8]; 4]; 12288 / 8];
    let data = vec![1.; 2 * 8192];
    let mut buf = vec![0u8; 65536];
    assert!(cache
        .mixer(&run, &src, t, &data, &mut q, &mut tiles[..32], &mut buf)
        .is_err());
    assert!(cache
        .mixer(&run, &src, t, &data, &mut q, &mut tiles[..33], &mut buf)
        .is_err());
    assert!(cache
        .mixer(&run, &src, t, &data[1..], &mut q, &mut tiles, &mut buf)
        .is_err());
    assert_eq!(run.stats().jobs, 0);
    src.cut = 257 * t.bytes(t.cols).unwrap() + 3;
    assert!(cache
        .mixer(&run, &src, t, &data, &mut q, &mut tiles, &mut buf[..8192])
        .is_err());
    src.data.pop();
    assert!(cache
        .mixer(&run, &src, t, &data, &mut q, &mut tiles, &mut buf)
        .is_err());
    run.validate().unwrap();
}
