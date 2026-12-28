//! Same entry point and arithmetic as decoding, with data preparation,
//! the link and the two full comparisons outside the measured interval.
use super::{kernels::Row, Mode, State};
use crate::{coder3::net::Attn, panel::timestamp, zeroed_box, CTX};
use alloc::{format, string::String, vec::Vec};
use core::hint::black_box;

fn same(left: &[f32], right: &[f32]) -> bool {
    left.len() == right.len()
        && left
            .iter()
            .zip(right)
            .all(|(x, y)| x.is_finite() && x.to_bits() == y.to_bits())
}

fn compare(n: usize, oracle: &Attn, candidate: &Attn, wanted: &[Row; 8], got: &[Row; 8]) -> bool {
    !candidate.trial.failed
        && same(wanted.as_flattened(), got.as_flattened())
        && (0..8).all(|a| same(&oracle.scores[a][..n], &candidate.scores[a][..n]))
}

pub fn bench(args: &str) -> Result<String, &'static str> {
    let bad = "ERROR attention micro";
    let (name, size) = args.split_once(' ').ok_or(bad)?;
    let n = size.parse::<usize>().map_err(|_| bad)?;
    if !(1..=CTX).contains(&n) || size.starts_with('0') || !size.bytes().all(|b| b.is_ascii_digit())
    {
        return Err(bad);
    }
    let mode = State::select(name).filter(|m| !m.shadow).ok_or(bad)?;
    let memory = "ERROR attention memory";
    let mut keys = Vec::<[u16; 128]>::new();
    let mut values = Vec::<[u16; 128]>::new();
    keys.try_reserve_exact(n).map_err(|_| memory)?;
    values.try_reserve_exact(n).map_err(|_| memory)?;
    // SAFETY: Attn holds only a numeric buffer and a zero-valid State.
    let mut reference = unsafe { zeroed_box::<Attn>() }.ok_or(memory)?;
    let mut test = unsafe { zeroed_box::<Attn>() }.ok_or(memory)?;
    test.trial = mode;
    let mut seed = 0x2468ace1u32;
    let mut sample = || {
        seed ^= seed << 13;
        seed ^= seed >> 17;
        seed ^= seed << 5;
        (seed as i32 as f32) * (1. / 1073741824.)
    };
    let query: [Row; 8] = core::array::from_fn(|_| core::array::from_fn(|_| sample()));
    for _ in 0..n {
        let mut k = [0; 128];
        let mut v = [0; 128];
        for j in 0..128 {
            k[j] = (sample().to_bits() >> 16) as u16;
            v[j] = (sample().to_bits() >> 16) as u16;
        }
        keys.push(k);
        values.push(v);
    }
    let mut expected = [[0.; 128]; 8];
    let mut output = [[0.; 128]; 8];
    reference.cpu_group(&keys, &values, &query, &mut expected);
    test.cpu_group(&keys, &values, &query, &mut output);
    if !compare(n, &reference, &test, &expected, &output) {
        return Err("ERROR attention warmup");
    }
    let reps = 8192usize.div_ceil(n);
    // SAFETY: the BSP reads the same ordered TSC on both sides of the loop.
    let begin = unsafe { timestamp() };
    for _ in 0..reps {
        test.cpu_group(
            black_box(&keys),
            black_box(&values),
            black_box(&query),
            &mut output,
        );
        if test.trial.failed {
            return Err("ERROR attention state");
        }
        black_box((&output, &test.scores));
    }
    let ticks = unsafe { timestamp() }.wrapping_sub(begin);
    let groups = if mode.mode == Mode::Reference {
        0
    } else {
        reps + 1
    };
    let restored = if mode.mode.wide() { reps + 1 } else { 0 };
    if ticks == 0
        || test.trial.groups != groups
        || test.trial.keys != groups * n
        || test.trial.restored != restored
        || !compare(n, &reference, &test, &expected, &output)
    {
        return Err("ERROR attention result");
    }
    let checked = 2 * (8 * 128 + n * 8);
    Ok(format!(
        "ATTNMICRO {name} {n} {reps} {ticks} {checked} {restored}"
    ))
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn micro_checks_all_output_bits_and_declines_invalid_shapes() {
        for name in ["ref", "sse", "zmm", "soft"] {
            for n in [17, 192, 4096] {
                let result = bench(&format!("{name} {n}"));
                if State::select(name).is_none() {
                    assert!(result.is_err());
                    continue;
                }
                let row = result.unwrap();
                let reps = 8192usize.div_ceil(n);
                assert!(row.starts_with(&format!("ATTNMICRO {name} {n} {reps} ")));
                let restores = if matches!(name, "zmm" | "soft") {
                    reps + 1
                } else {
                    0
                };
                assert!(row.ends_with(&format!(" {} {restores}", 2 * (1024 + 8 * n))));
            }
        }
        for name in [
            "ref 0",
            "ref 4097",
            "check-sse 16",
            "ref +1",
            "sse 01",
            "ref 192 ",
            "ref 12 3",
            "z 128",
        ] {
            assert_eq!(bench(name), Err("ERROR attention micro"));
        }
        assert!(!same(&[0.], &[-0.]));
        assert!(!same(&[f32::NAN], &[f32::NAN]));
    }
}
