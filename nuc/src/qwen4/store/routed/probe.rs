//! Short scalar-vs-wide test for the emulator and for the empty NUC.
use super::{prepare, quant, Result, Run, View, D, INNER};
use alloc::vec;

pub(in crate::qwen4) fn check_k(run: &Run) -> Result<usize> {
    let lane = run.local();
    if !lane.wide() || !run.expert_plan.paired || !run.expert_plan.vector {
        return Err("Q4 expert probe CPU");
    }
    let mut base = quant::Input::new();
    let mut candidate = quant::Input::new();
    let mut check = |src: &[f32]| -> Result<()> {
        let a = base.prepare(src, true);
        let b = prepare(lane, true, &mut candidate, src);
        if a != b || !base.same_k(&candidate) {
            return Err("Q4 signed activation mismatch");
        }
        Ok(())
    };
    let mut v = vec![0.; INNER + 1];
    let v = &mut v[1..];
    check(v)?;
    for pos in 0..256 {
        for (j, y) in v.iter_mut().enumerate() {
            *y = ((j * 47 + pos) % 223) as f32 - 111.5;
        }
        // Two independent signed ties. Positions in all SIMD lanes
        // and every quarter of a 256-element superblock are exercised.
        for (block, values) in v.chunks_exact_mut(256).enumerate() {
            let first = if (pos + block) % 2 == 0 { 127. } else { -127. };
            values[pos] = first;
            if pos < 255 {
                values[255] = -first;
            }
        }
        check(v)?;
    }
    for x in [
        f32::NEG_INFINITY,
        f32::INFINITY,
        f32::NAN,
        f32::from_bits(1),
        f32::from_bits(0xff80_0001),
        f32::MAX,
        f32::MIN_POSITIVE,
        1e-20,
    ] {
        for pos in [0, 31, 256, 511] {
            v.fill(-0.);
            v[pos] = x;
            check(v)?;
        }
    }

    const ROWS: usize = 13;
    let mut state: u32 = 231;
    let mut count = 0;
    for cols in [INNER, D] {
        let stride = cols / 256 * 144;
        let mut data = vec![0_u8; ROWS * stride];
        for block in data.chunks_exact_mut(144) {
            for byte in block.iter_mut() {
                state = state.wrapping_mul(1664525).wrapping_add(1013904223);
                *byte = (state >> 24) as u8;
            }
            block[1] = 0x24;
            block[3] = 0x18;
        }
        let mut inputs = [quant::Input::new(), quant::Input::new()];
        let mut gold = [[0; ROWS]; 2];
        for (p, q) in inputs.iter_mut().enumerate() {
            let mut x = vec![0.; cols];
            for (i, a) in x.iter_mut().enumerate() {
                *a = ((i * (p + 3) + p * 17) % 257) as f32 * 0.125 - 16.;
            }
            prepare(lane, true, q, &x)?;
            base.prepare(&x, true)?;
            if !base.same_k(q) {
                return Err("Q4 expert input");
            }
            for (r, row) in data.chunks_exact(stride).enumerate() {
                gold[p][r] = base.dot(row).to_bits();
            }
        }
        let mut out = [[f32::NAN; ROWS]; 2];
        let [a, b] = &mut out;
        // Force a split 6:1:6. Each outer segment has a full tile
        // and a tail. The middle row uses the private split-row copy.
        let view = View {
            first: &data[..6 * stride],
            last: &data[7 * stride..],
            stride,
            crossed: true,
            packed: None,
        };
        view.pair(
            lane,
            [&inputs[0], &inputs[1]],
            &data[6 * stride..7 * stride],
            [a, b],
        )?;
        if out.map(|r| r.map(f32::to_bits)) != gold {
            return Err("Q4 expert tile");
        }
        count += 2 * ROWS;
    }
    Ok(count)
}
