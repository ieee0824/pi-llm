//! Synthetic HC matrices with one real boundary inside a row. No model
//! pages, network values or firmware calls are needed by the workers.
use super::{lookup, routed, Kind, Result, Run, Scratch, Source, Weights};
use alloc::{vec, vec::Vec};

struct Pages {
    start: usize,
    cut: usize,
    data: Vec<u8>,
}

impl Source for Pages {
    fn span(&self, off: usize) -> Option<&[u8]> {
        let at = off.checked_sub(self.start)?;
        let end = if at < self.cut {
            self.cut
        } else {
            self.data.len()
        };
        self.data.get(at..end)
    }
}

mod mixer;
pub(in crate::qwen4) use mixer::check as check_mixer;

const NAMES: [&str; 2] = ["hc_attn_down_inject.weight", "hc_ffn_down_inject.weight"];

fn fixture(name: &str) -> Result<Pages> {
    fixture_for(lookup(0, name).ok_or("Q4 probe HC")?)
}

fn fixture_for(t: super::Tensor) -> Result<Pages> {
    let stride = t.bytes(t.cols)?;
    let mut data = vec![0u8; t.rows * stride];
    let mut seed = 123u32;
    for a in &mut data {
        seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
        *a = (seed >> 24) as u8;
    }
    match t.kind {
        Kind::Q8 => {
            for b in data.chunks_exact_mut(34) {
                b[1] = 0x28 | (b[1] & 7);
            }
        }
        Kind::Bf16 => {
            for b in data.chunks_exact_mut(2) {
                b[1] = 0x3c | (b[1] & 0x83);
            }
        }
        _ => return Err("Q4 probe HC kind"),
    }
    Ok(Pages {
        start: t.start,
        cut: 127.min(t.rows - 1) * stride + 17,
        data,
    })
}

pub(in crate::qwen4) fn check(run: &Run) -> Result<usize> {
    let x: Vec<_> = (0..8192)
        .map(|i| ((i * 29 % 157) as f32 - 73.) / 51.)
        .collect();
    let mut scratch = Scratch::new(false)?;
    let mut count = 0;
    for name in NAMES {
        let mut src = fixture(name)?;
        let mut expected = vec![0.; 260];
        let mut got = vec![f32::NAN; 260];
        let cut = src.cut;
        src.cut = src.data.len();
        scratch.bind(&src).mv(0, name, 0, &x, &mut expected)?;
        src.cut = cut;
        let t = lookup(0, name).ok_or("Q4 probe HC")?;
        if super::panels::enabled(run, t.kind) {
            scratch.panels = Some(super::panels::Cache::one(t, &src)?);
        }
        let mut bound = scratch.bind(&src);
        bound.run = Some(run);
        bound.mv(0, name, 0, &x, &mut got)?;
        if expected
            .iter()
            .zip(&got)
            .any(|(&a, &b)| !a.is_finite() || a.to_bits() != b.to_bits())
        {
            return Err("Q4 page values");
        }
        count += got.len();
    }
    Ok(count + routed::fixture::check(run)?)
}

#[test]
fn hc_and_experts_match_with_fixed_page_splits() {
    let wide = super::supported();
    let run = Run::new("experts", 4, wide).unwrap();
    assert_eq!(check(&run), Ok(2568));
    run.validate().unwrap();
    let s = run.stats();
    assert_eq!(s.jobs, 5);
    assert_eq!(s.work, [134, 132, 132, 130]);
    assert_eq!(s.entered, s.restored);
    if wide {
        assert!(s.entered.iter().all(|&n| n > 2));
    }
}

#[test]
fn hc_rejects_a_missing_final_byte_in_both_paths() {
    let run = Run::new("experts", 4, super::supported()).unwrap();
    let mut scratch = Scratch::new(false).unwrap();
    for name in NAMES {
        let mut src = fixture(name).unwrap();
        src.data.pop();
        for conf in [None, Some(&run)] {
            let mut w = scratch.bind(&src);
            w.run = conf;
            assert!(w.mv(0, name, 0, &vec![1.; 8192], &mut [0.; 260]).is_err());
        }
    }
    run.validate().unwrap();
}

/// Exercise all four lanes on 2/4 distinct positions, with a split row.
/// Check tail guards as well as every projected value against scalar Q8.
pub(in crate::qwen4) fn prefill(run: &Run) -> Result<usize> {
    use crate::qwen4::{decoder::prefill::Batch, quant::Input, D};
    if !run.supports_prefill() {
        return Err("Q4 prefill probe mode");
    }
    const ROWS: usize = 128;
    let mut t = lookup(0, "attn_qkv_gate.weight").ok_or("Q4 QKVZ")?;
    t.rows = ROWS;
    let stride = t.bytes(D)?;
    let mut src = Pages {
        start: t.start,
        cut: stride * 17 + 3,
        data: vec![0; stride * ROWS],
    };
    let mut seed = 0x59e1u32;
    for b in src.data.chunks_exact_mut(34) {
        for c in b.iter_mut() {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            *c = (seed >> 24) as u8;
        }
        b[1] = (b[1] & 0x87) | 0x28;
    }
    let cache = super::panels::Cache::one(t, &src)?;
    let xs: Vec<_> = (0..4 * D)
        .map(|i| {
            let p = i / D;
            match p {
                2 => 0.0,
                3 => {
                    if i % 2 == 0 {
                        1.
                    } else {
                        -1.
                    }
                }
                _ => ((i * (p + 15) % 257) as f32 - 128.) / (13 + p * 7) as f32,
            }
        })
        .collect();
    let mut correct = vec![0.; ROWS * 4];
    let mut scalar = Input::new();
    for (x, dst) in xs.chunks_exact(D).zip(correct.chunks_exact_mut(ROWS)) {
        scalar.prepare(x, false)?;
        super::rows(&scalar, false, Kind::Q8, x, &src.data, stride, dst)?;
    }
    let mut qs: [Input; 4] = core::array::from_fn(|_| Input::new());
    let mut got = vec![[[f32::NAN; 8]; 4]; ROWS / 8];
    let mut checked = 0;
    for n in [4, 2] {
        for op in [Batch::Separate, Batch::Pair] {
            got.fill([[f32::NAN; 8]; 4]);
            cache.project_batch(run, t, &xs[..n * D], &mut qs[..n], &mut got, op)?;
            for i in 0..4 {
                for r in 0..ROWS {
                    let v = got[r / 8][i][r % 8];
                    if i < n {
                        if !v.is_finite() || v.to_bits() != correct[i * ROWS + r].to_bits() {
                            return Err("Q4 prefill values");
                        }
                        checked += 1;
                    } else if v.to_bits() != f32::NAN.to_bits() {
                        return Err("Q4 prefill overrun");
                    }
                }
            }
        }
    }
    Ok(checked)
}

#[test]
fn batched_guards_cover_each_tile_and_restore_every_lane() {
    if !super::supported() {
        return;
    }
    for name in ["pfast", "sfast"] {
        let run = Run::new(name, 4, true).unwrap();
        assert_eq!(prefill(&run), Ok(1536));
        run.validate().unwrap();
        let s = run.stats();
        assert_eq!(s.jobs, 4);
        assert_eq!(s.work, [16; 4]);
        assert_eq!(
            s.entered,
            if name == "pfast" {
                [12; 4]
            } else {
                [16, 12, 12, 12]
            }
        );
        assert_eq!(s.entered, s.restored);
    }
}
