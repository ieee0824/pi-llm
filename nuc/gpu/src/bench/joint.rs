//! End-to-end factorial comparison, after both isolated runs. Reuse the
//! resident integer-dot weights and the split locked before confirmation.
use super::{execute, Engine, Offload, Request, Result, Session};
use crate::prefill::Gates;
use pillm_nuc::panel::projection::Prefill;
use std::rc::Rc;

fn measure(
    engine: &mut Engine,
    image: &[u8],
    head: &Rc<Session>,
    gate: &Rc<Gates>,
    case: &str,
    trial: usize,
    arm: usize,
) -> Result<String> {
    let h = arm & 1 != 0;
    let g = arm & 2 != 0;
    head.begin(trial);
    gate.begin(trial);
    let mode = Request {
        head: h.then(|| head.clone() as Rc<dyn Offload>),
        gates: g.then(|| gate.clone() as Rc<dyn Prefill>),
    };
    let r = execute(engine, image, case, 16, mode)?;
    let inputs = r.inputs()?;
    let (calls, outputs, checked) = head.counts(h)?;
    let (gate_calls, gate_checked) = gate.counts(inputs, g)?;
    let q = if h { head.selected } else { 0 };
    let s = engine.stats;
    println!(
        concat!(
            "JOINT task={} trial={} arm={} q={} inputs={} tokens=16 ttft_ns={} next_ns={} ",
            "calls={} outputs={} checked={} gate_calls={} gate_checked={} ",
            "proposed={} accepted={} overlap={} entries={} restored={} sha256={}"
        ),
        r.task,
        trial,
        arm,
        q,
        inputs,
        r.ttft,
        r.next,
        calls,
        outputs,
        checked,
        gate_calls,
        gate_checked,
        s.proposed,
        s.accepted,
        s.pool.overlap,
        s.avx.entered,
        s.avx.restored,
        r.signature
    );
    Ok(r.transcript)
}

#[cfg(target_os = "linux")]
pub(super) fn hardware(
    engine: &mut Engine,
    image: &[u8],
    head: &Rc<Session>,
    gate: &Rc<Gates>,
) -> Result<()> {
    let cases = include_str!("../joint.tsv");
    if cases.lines().count() != 2 {
        return Err("joint case count".into());
    }
    for case in cases.lines() {
        let mut expected = None;
        for trial in 0usize..=4 {
            for offset in 0..4 {
                let arm = (trial.saturating_sub(1) + offset) % 4;
                let actual = measure(engine, image, head, gate, case, trial, arm)?;
                if expected.get_or_insert_with(|| actual.clone()) != &actual {
                    return Err("joint inference mismatch".into());
                }
            }
        }
    }
    engine.lab = None;
    println!("JOINT_OK");
    Ok(())
}

#[cfg(target_os = "macos")]
pub(crate) fn mac(model: Vec<u8>) -> Result<()> {
    use super::{prepare_layout, projection, Compute, Format, Split};
    let offsets = projection::gate_offsets(&model)?;
    let packed = projection::weights(&model)?;
    let split = Split::new(Compute::bytes()?.upload(&packed)?);
    drop(packed);
    let mut image = vec![0; model.len()];
    prepare_layout(Format::QW41Coder3, &model, &mut image, 4)?;
    let head = Session::new(split, 4, &image[64..]);
    let gate = Gates::new(&Compute::gates()?, &image, &offsets, &model)?;
    drop(model);
    let mut engine = Engine::new().ok_or("memory")?;
    let case = include_str!("../cases.tsv")
        .lines()
        .next()
        .ok_or("joint case")?;
    measure(&mut engine, &image, &head, &gate, case, 0, 3)?;
    println!("JOINT_OK");
    Ok(())
}
