//! Same arithmetic and state transitions as one token of Coder 3B.
use super::{matches_reference, original, Mode, Report, Trial, F};
use crate::panel::timestamp;
use alloc::{format, string::String, vec::Vec};

const LAYERS: usize = crate::coder3::shape::LAYERS;

pub fn bench(name: &str) -> Result<String, &'static str> {
    let report = Report::select(name)
        .filter(|m| !m.check)
        .ok_or("ERROR glu micro")?;
    let memory = "ERROR glu memory";
    let mut trial = Trial::start(report).ok_or(memory)?;
    let mut seed = 0x51a0173du32;
    let mut draw = || {
        seed ^= seed << 13;
        seed ^= seed >> 17;
        seed ^= seed << 5;
        (seed as i32 as f32) * (1. / 2147483648.)
    };
    let mut gate = Vec::new();
    let mut up = Vec::new();
    let mut reference = Vec::new();
    let count = (LAYERS + 1) * F;
    for v in [&mut gate, &mut up, &mut reference] {
        v.try_reserve_exact(count).map_err(|_| memory)?;
    }
    for _ in 0..count {
        let x = draw() * 10.;
        gate.push(x);
        up.push(draw() * 7.);
        reference.push(x);
    }
    let gate = gate.as_chunks_mut::<F>().0;
    let up = up.as_chunks::<F>().0;
    let expected = reference.as_chunks_mut::<F>().0;
    for (dst, src) in expected.iter_mut().zip(up) {
        original(dst, src);
    }
    if !trial.fused(&mut gate[0], &up[0]) || !matches_reference(&gate[0], &expected[0]) {
        return Err("ERROR glu warmup");
    }
    // SAFETY: the ordered reads run on this BSP, outside any extended state.
    let start = unsafe { timestamp() };
    for (g, u) in gate[1..].iter_mut().zip(&up[1..]) {
        if !trial.fused(g, u) {
            return Err("ERROR glu state");
        }
    }
    let ticks = unsafe { timestamp() }.wrapping_sub(start);
    let restored = if report.mode == Mode::Wide {
        LAYERS + 1
    } else {
        0
    };
    if ticks == 0
        || trial.report.rows != LAYERS + 1
        || trial.report.restores != restored
        || !gate
            .iter()
            .zip(expected)
            .all(|(x, y)| matches_reference(x, y))
    {
        return Err("ERROR glu result");
    }
    Ok(format!(
        "GLUMICRO {name} {LAYERS} {ticks} {count} {restored}"
    ))
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn real_row_size_and_warmup_are_checked() {
        for name in ["sse", "ref", "wide"] {
            let result = bench(name);
            if Report::select(name).is_none() {
                assert!(result.is_err());
                continue;
            }
            let row = result.unwrap();
            assert!(row.starts_with(&format!("GLUMICRO {name} 36 ")));
            let saved = if name == "wide" { 37 } else { 0 };
            assert!(row.ends_with(&format!(" 407296 {saved}")));
        }
        for bad in ["", "ref 1", "check-sse", "wide\nQUIT"] {
            assert_eq!(bench(bad), Err("ERROR glu micro"));
        }
    }
}
