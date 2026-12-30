//! Full-size test of split source windows, same IDs at different ranks,
//! distinct per-position gates, final sum order and CPU ownership.
use super::*;
use crate::qwen4::{moe::Selection, parallel::ticks};

fn choices() -> [Selection; 4] {
    let mut ids = [IDS; 4];
    for i in 0..USED {
        ids[1][i].0 = IDS[USED - 1 - i].0;
        ids[2][i].0 = if i < 4 { IDS[i].0 } else { 100 + i };
        ids[3][i].0 = if i < 4 { IDS[3 - i].0 } else { 130 + i };
    }
    ids
}

pub(in crate::qwen4) fn check_group(run: &Run, n: usize) -> Result<usize> {
    if !matches!(n, 2 | 4) {
        return Err("Q4 group probe size");
    }
    let ids = choices();
    let ids = &ids[..n];
    let data = Data::new();
    let mut scratch = Scratch::new();
    let x: Vec<f32> = (0..D * n)
        .map(|i| ((i * 43 % 127) as f32 - 63.) / 37.)
        .collect();
    let expected: Vec<_> = x
        .chunks_exact(D)
        .zip(ids)
        .map(|(v, selection)| reference(&data, v, *selection))
        .collect();
    let mut out = vec![f32::NAN; n * D];
    let order = group::schedule(ids)?;
    let plan = run.expert_plan;
    let check_slot = |p: usize, rank: usize, slot: &Expert| -> Result<()> {
        let gate = &expected[p].1[rank * INNER..][..INNER];
        if !slot
            .gate
            .iter()
            .zip(gate)
            .all(|(a, b)| a.to_bits() == b.to_bits() && a.is_finite())
        {
            return Err("Q4 paired gate mismatch");
        }
        Ok(())
    };
    if plan.group {
        // Allocate on the BSP before this one timed diagnostic.
        scratch.slots.resize_with(n * USED, Expert::new);
        scratch.grouped_inputs.resize_with(n, quant::Input::new);
        let start = ticks();
        grouped(&mut scratch, &data, run, LAYER, ids, &x, &mut out)?;
        run.record(4, start);
        run.record_total(start);
        if run.expert_counts() != [1, n, if n == 2 { 8 } else { 12 }] {
            return Err("Q4 grouped counts");
        }
        for p in 0..n {
            for rank in 0..USED {
                check_slot(p, rank, &scratch.slots[order.inverse[p * USED + rank]])?;
            }
        }
    } else {
        for p in 0..n {
            let start = ticks();
            compute(
                &mut scratch,
                &data,
                run,
                LAYER,
                &ids[p],
                &x[p * D..][..D],
                &mut out[p * D..][..D],
            )?;
            run.record(4, start);
            run.record_total(start);
            for (rank, slot) in scratch.slots.iter().enumerate() {
                check_slot(p, rank, slot)?;
            }
        }
    }
    if !out.chunks_exact(D).zip(&expected).all(|(v, (y, _))| {
        v.iter()
            .zip(y)
            .all(|(a, b)| a.to_bits() == b.to_bits() && a.is_finite())
    }) {
        return Err("Q4 paired output mismatch");
    }
    Ok(n * (D + USED * INNER))
}

#[test]
fn split_projections_preserve_every_rank_on_scalar_and_wide_workers() {
    use crate::qwen4::parallel::ExpertPlan;
    let mut run = Run::new("tvfast", 4, false).unwrap();
    run.expert_plan = ExpertPlan {
        group: true,
        ..Default::default()
    };
    assert_eq!(check_group(&run, 4), Ok(24576));
    assert_eq!(run.stats().work, [8; 4]);
    assert_eq!(run.stats().jobs, 1);
    if super::super::super::supported() {
        for plan in [
            "tvfast",
            "k-tvfast",
            "g-tvfast",
            "p-tvfast",
            "kg-tvfast",
            "kp-tvfast",
        ] {
            let run = Run::new(plan, 4, true).unwrap();
            assert_eq!(check_group(&run, 2), Ok(12288));
            assert_eq!(check_group(&run, 4), Ok(24576));
            run.validate().unwrap();
        }
    }
}

#[test]
fn bind_failure_keeps_output_and_later_single_slot_count() {
    let mut run = Run::new("tvfast", 4, false).unwrap();
    run.expert_plan.group = true;
    let mut s = Scratch::new();
    let mut data = Data::new();
    data.missing = Some((2, 0));
    let ids = choices();
    let x = vec![1.; 4 * D];
    let mut dst = vec![77.; 4 * D];
    assert!(grouped(&mut s, &data, &run, LAYER, &ids, &x, &mut dst).is_err());
    assert_eq!(run.stats().jobs, 0);
    assert!(dst.iter().all(|&v| v == 77.));
    data.missing = None;
    compute(&mut s, &data, &run, LAYER, &ids[0], &x[..D], &mut dst[..D]).unwrap();
    assert_eq!(run.stats().work, [2; 4]);
    assert!(dst[D..].iter().all(|&v| v == 77.));
}
