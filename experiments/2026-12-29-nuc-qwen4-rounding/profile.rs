//! Generate an optional ULP profile using only arithmetic and the local
//! standard library. No model, tokens, prompts or evaluation files are read.
#[path = "../../nuc/src/qwen4/portable.rs"]
mod portable;
#[path = "../../nuc/src/qwen4/rounding.rs"]
mod rounding;
use rounding::{BEGIN, END, GROUPS, HEADER, WIDTH};

fn main() {
    let path = std::env::args_os().nth(1).expect("output file");
    let mut data = vec![0u8; HEADER];
    let mut start = 0;
    for function in 0..2 {
        let before = (data.len() - HEADER) / 2;
        for sign in [0u32, 1 << 31] {
            for base in (BEGIN..END).step_by(WIDTH as usize) {
                let cursor = u32::try_from((data.len() - HEADER) / 2).unwrap();
                data[start..start + 4].copy_from_slice(&cursor.to_le_bytes());
                start += 4;
                for i in 0..WIDTH {
                    let x = f32::from_bits(sign | (base + i));
                    if function == 1 && x > 20. {
                        continue;
                    }
                    let e = x.exp();
                    let (actual, want) = if function == 0 {
                        (portable::exp(x), e)
                    } else {
                        (portable::log1p(e), e.ln_1p())
                    };
                    if actual.to_bits() != want.to_bits() {
                        let delta = want.to_bits() as i64 - actual.to_bits() as i64;
                        assert!(delta.abs() == 1, "{x} {actual} {want} {delta}");
                        let word = (i as u16) << 1 | u16::from(delta > 0);
                        data.extend_from_slice(&word.to_le_bytes());
                    }
                }
            }
        }
        println!(
            "function {function} corrections {}",
            (data.len() - HEADER) / 2 - before
        );
    }
    assert_eq!(start, 4 * 4 * GROUPS);
    let last = u32::try_from((data.len() - HEADER) / 2).unwrap();
    data[start..start + 4].copy_from_slice(&last.to_le_bytes());
    // Check the packed index, including edge keys of every group, all
    // corrections and a subset of unmodified inputs.
    for g in 0..4 * GROUPS {
        let at =
            |ix: usize| u32::from_le_bytes(data[ix * 4..ix * 4 + 4].try_into().unwrap()) as usize;
        let base = BEGIN + (g % GROUPS) as u32 * WIDTH;
        let sign = ((g / GROUPS) as u32 & 1) << 31;
        let mut test = vec![0, 1, WIDTH - 2, WIDTH - 1];
        test.extend((0..WIDTH).step_by(199));
        for i in at(g)..at(g + 1) {
            let p = HEADER + 2 * i;
            test.push((u16::from_le_bytes([data[p], data[p + 1]]) >> 1) as u32);
        }
        for i in test {
            let x = f32::from_bits(sign | (base + i));
            let e = rounding::apply(&data, 0, x, portable::exp(x));
            assert_eq!(e.to_bits(), x.exp().to_bits());
            if x <= 20. {
                let y = rounding::apply(&data, 1, x, portable::log1p(e));
                assert_eq!(y.to_bits(), x.exp().ln_1p().to_bits());
            }
        }
    }
    println!(
        "profile bytes {} groups {} domain {}",
        data.len(),
        4 * GROUPS,
        2 * (END - BEGIN)
    );
    std::fs::write(path, data).unwrap();
}
