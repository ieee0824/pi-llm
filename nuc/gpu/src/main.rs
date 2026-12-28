//! Small hardware lab. No device selection by OpenCL default and no CPU
//! fallback on a failed dispatch. Only the fixed Coder 3B model is accepted.
mod bench;
#[cfg(any(test, target_os = "linux"))]
mod link;
mod opencl;
mod planes;
mod prefill;
mod split;
use opencl::Compute;
use pillm_nuc::panel::projection::{self, Inputs, COLS, GROUPS, INPUT_BYTES, ROWS};
use std::{fs, rc::Rc, time::Instant};

type Result<T> = std::result::Result<T, String>;

fn compare(reference: &[f32], actual: &[f32]) -> Result<()> {
    if reference.len() != actual.len() || reference.is_empty() {
        return Err("shape mismatch".into());
    }
    let mut errors = 0;
    for (i, (a, b)) in reference.iter().zip(actual).enumerate() {
        if a.to_bits() != b.to_bits() || !a.is_finite() {
            if errors == 0 {
                println!(
                    "FIRST_MISMATCH at={i} expected={:08x} actual={:08x}",
                    a.to_bits(),
                    b.to_bits()
                );
            }
            errors += 1;
        }
    }
    if errors == 0 {
        Ok(())
    } else {
        Err(format!("{errors} of {} results differ", reference.len()))
    }
}

fn probe(gpu: &Rc<Compute>) -> Result<()> {
    // Independent constant-weight rows. Cases include signed extremes,
    // alternating signs, zero inputs, all 16 nibbles, and partial panels.
    let rows = 160;
    let mut w = vec![0u8; rows * GROUPS * 20];
    let mut x = Vec::new();
    let mut totals = Vec::new();
    for mode in 0..4 {
        let mut total = 0i32;
        for g in 0..GROUPS {
            let mut sum = 0;
            for c in 0..32 {
                let v: i16 = match mode {
                    0 => {
                        if g % 2 == 0 {
                            i16::MIN
                        } else {
                            i16::MAX
                        }
                    }
                    1 => 0,
                    2 => {
                        if c % 2 == 0 {
                            i16::MAX
                        } else {
                            i16::MIN
                        }
                    }
                    _ => (g * 32 + c).wrapping_mul(257) as i16,
                };
                x.extend_from_slice(&v.to_le_bytes());
                sum += i32::from(v);
            }
            x.extend_from_slice(&(8 * sum).to_le_bytes());
            x.extend_from_slice(&(1f32 / 32768.).to_le_bytes());
            total += sum;
        }
        totals.push(total);
    }
    for block in w.chunks_exact_mut(320) {
        for lane in 0..16 {
            for part in 0..4 {
                let at = 64 * part + 4 * lane;
                block[at..at + 4].fill(lane as u8 * 17);
            }
            block[256 + 4 * lane..260 + 4 * lane].copy_from_slice(&1f32.to_le_bytes());
        }
    }
    let mut device = gpu.upload(&w)?;
    let mut checked = 0;
    for width in 1..=4 {
        for (first, count) in [(0, rows), (7, 141), (rows - 1, 1)] {
            let mut expected = Vec::new();
            for &sum in &totals[..width] {
                // Accumulate in group order even when the exact integer sum
                // over all groups would no longer fit in 24 significand bits.
                let k = expected.len() / count;
                for r in first..first + count {
                    let mut value = 0f32;
                    let mut audit = 0;
                    for group in x[k * INPUT_BYTES..][..INPUT_BYTES].chunks_exact(72) {
                        let s = i32::from_le_bytes(group[64..68].try_into().unwrap()) / 8;
                        value += ((r as i32 % 16 - 8) * s) as f32 / 32768.;
                        audit += s;
                    }
                    assert_eq!(audit, sum);
                    expected.push(value);
                }
            }
            let mut actual = vec![0.; width * count];
            let ns = device
                .start(&x[..width * INPUT_BYTES], first, count)?
                .finish(&mut actual)?;
            compare(&expected, &actual)?;
            checked += actual.len();
            println!(
                "PROBE width={width} first={first} rows={count} checked={} gpu_ns={ns}",
                actual.len()
            );
        }
    }
    for (at, count) in [(rows, 1), (usize::MAX, 1), (1, usize::MAX), (1, 0)] {
        if device.start(&x, at, count).is_ok() {
            return Err("accepted out-of-bounds rows".into());
        }
    }
    if device.start(&x[..1], 0, 1).is_ok() {
        return Err("accepted short input".into());
    }
    println!("PROBE_OK launches=12 checked={checked} rejected=5");
    Ok(())
}

struct Fixture {
    task: u32,
    tokens: [[u32; 4]; 4],
    values: Vec<f32>,
}
impl Fixture {
    fn read(data: &[u8]) -> Result<Self> {
        if data.len() != 8 + 4 * (16 + COLS * 4) || &data[..4] != b"IGP1" {
            return Err("invalid fixture".into());
        }
        let mut words = data[4..]
            .chunks_exact(4)
            .map(|s| u32::from_le_bytes(s.try_into().unwrap()));
        let task = words.next().unwrap();
        if ![1, 8].contains(&task) {
            return Err("unexpected task".into());
        }
        let mut values = Vec::with_capacity(4 * COLS);
        let mut tokens = [[0; 4]; 4];
        for expected in &mut tokens {
            for field in expected.iter_mut() {
                *field = words.next().unwrap();
            }
            if expected[0] == expected[1]
                || expected[..2]
                    .iter()
                    .any(|&i| i as usize >= projection::PIECES)
                || expected[2..]
                    .iter()
                    .any(|&bits| !f32::from_bits(bits).is_finite())
            {
                return Err("invalid prediction".into());
            }
            values.extend(words.by_ref().take(COLS).map(f32::from_bits));
        }
        if !values.iter().all(|x| x.is_finite()) {
            return Err("nonfinite input".into());
        }
        Ok(Self {
            task,
            values,
            tokens,
        })
    }
}

fn real(gpu: &Rc<Compute>, w: &[u8], sample: &Fixture) -> Result<()> {
    let x = Inputs::quantize(&sample.values).ok_or("quantize")?;
    let mut scores = vec![0.; 4 * ROWS];
    x.reference(w, &mut scores);
    for (i, row) in scores.chunks_exact(ROWS).enumerate() {
        let actual = projection::prediction(row);
        if sample.tokens[i] != actual {
            return Err(format!("CPU prediction mismatch at {i}: {actual:?}"));
        }
    }
    let before = Instant::now();
    let mut d = gpu.upload(w)?;
    println!(
        "RESIDENT bytes={} upload_us={}",
        w.len(),
        before.elapsed().as_micros()
    );
    let mut checked = 0;
    for width in 1..=4 {
        let mut out = vec![0f32; width * ROWS];
        let start = Instant::now();
        let ns = d
            .start(&x.bytes()[..width * INPUT_BYTES], 0, ROWS)?
            .finish(&mut out)?;
        let total = start.elapsed().as_nanos();
        compare(&scores[..out.len()], &out)?;
        for (i, row) in out.chunks_exact(ROWS).enumerate() {
            if projection::prediction(row) != sample.tokens[i] {
                return Err("top two mismatch".into());
            }
        }
        checked += out.len();
        println!(
            "HEAD task={} width={width} rows={ROWS} checked={} gpu_ns={ns} wall_ns={total}",
            sample.task,
            out.len()
        );
    }
    println!(
        "HEAD_OK task={} launches=4 checked={checked} top2_bits=10",
        sample.task
    );
    Ok(())
}

fn split_check(gpu: &Rc<Compute>, w: &[u8], sample: &Fixture) -> Result<()> {
    let mut d = split::Split::new(gpu.upload(w)?);
    let mut checked = 0usize;
    for width in 1..=4 {
        let x = Inputs::quantize(&sample.values[..width * COLS]).ok_or("bad input")?;
        let mut out = vec![0.; width * ROWS];
        for q in 1..=4 {
            out.fill(f32::NAN);
            let ns = d.run(
                q,
                x.bytes(),
                &mut out,
                &mut |dst| {
                    let rows = dst.len() / width;
                    x.reference(&w[..rows * GROUPS * 20], dst);
                    Ok(())
                },
                true,
            )?;
            for (i, row) in out.chunks_exact(ROWS).enumerate() {
                if projection::prediction(row) != sample.tokens[i] {
                    return Err("split top two differ".into());
                }
            }
            checked += out.len();
            println!(
                "SPLIT width={width} q={q} first={} checked={} gpu_ns={ns}",
                split::first(q),
                out.len()
            );
        }
    }
    println!(
        "SPLIT_OK task={} launches=16 checked={checked} top2_bits=40",
        sample.task
    );
    Ok(())
}

fn run(args: &[String]) -> Result<()> {
    match args {
        #[cfg(target_os = "linux")]
        [cmd] if cmd == "ram" => link::run(),
        #[cfg(target_os = "macos")]
        [cmd, model] if cmd == "prefill" => {
            prefill::mac(fs::read(model).map_err(|e| e.to_string())?)
        }
        #[cfg(target_os = "macos")]
        [cmd, model] if cmd == "joint" => bench::joint::mac(fs::read(model).map_err(|e| e.to_string())?),
        #[cfg(target_os = "macos")]
        [cmd, model] if cmd == "replay" => bench::replay(
            &Compute::new()?,
            fs::read(model).map_err(|e| e.to_string())?,
        ),
        [cmd] if cmd == "check" => probe(&Compute::new()?),
        [cmd] if cmd == "check-bytes" => probe(&Compute::bytes()?),
        [cmd, model, fixture] if cmd == "head" || cmd == "split" || cmd == "head-bytes" => {
            let sample = Fixture::read(&fs::read(fixture).map_err(|e| e.to_string())?)?;
            let gpu = if cmd == "head-bytes" {
                Compute::bytes()?
            } else {
                Compute::new()?
            };
            let w = projection::weights(&fs::read(model).map_err(|e| e.to_string())?)?;
            if cmd != "split" {
                real(&gpu, &w, &sample)
            } else {
                split_check(&gpu, &w, &sample)
            }
        }
        _ => Err(
            "usage: nuc-gpu check[-bytes] | head[-bytes] MODEL FIXTURE | split MODEL FIXTURE | replay|prefill|joint MODEL (Mac) | ram (Linux)"
                .into(),
        ),
    }
}
fn main() {
    if let Err(e) = run(&std::env::args().skip(1).collect::<Vec<_>>()) {
        eprintln!("STOP {e}");
        std::process::exit(1);
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn bitwise_comparison_rejects_signed_zero_and_nan() {
        assert!(compare(&[1.], &[1.]).is_ok());
        assert!(compare(&[0.], &[-0.]).is_err());
        assert!(compare(&[f32::NAN], &[f32::NAN]).is_err());
        assert!(compare(&[0.], &[]).is_err());
    }
    #[test]
    fn rejects_invalid_fixtures() {
        assert!(Fixture::read(b"IGP1").is_err());
        let mut f = vec![0; 8 + 4 * (16 + COLS * 4)];
        f[..5].copy_from_slice(b"IGP1\x01");
        assert!(Fixture::read(&f).is_err());
        for i in 0..4 {
            f[12 + i * (16 + COLS * 4)] = 1;
        }
        assert!(Fixture::read(&f).is_ok());
        let n = f.len();
        f[n - 4..].copy_from_slice(&f32::NAN.to_le_bytes());
        assert!(Fixture::read(&f).is_err());
    }
}
