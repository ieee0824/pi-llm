//! Standalone measurements on ARM. The regular fast target
//! contains neither this command nor the reference or development kernels.
use super::{
    fast::{KEY, VALUE},
    probe::{fill, stamp, Trace},
    *,
};
use core::fmt::Write;

fn poll() -> Result<(), &'static str> {
    crate::service();
    if crate::usb::cancelled() {
        Err("cancel")
    } else {
        Ok(())
    }
}

fn seed(cache: &mut DeviceLayer, mut state: u32) -> Result<(), &'static str> {
    let (keys, values) = cache.0.split_at_mut(KEY * GROUPS * CTX);
    let mut x = [0.; HEAD];
    for (bytes, bits) in [(keys, 8), (values, 7)] {
        for (i, row) in bytes.chunks_exact_mut(width(bits)).enumerate() {
            if i % 32 == 0 {
                poll()?;
            }
            fill(&mut x, &mut state);
            put(row, &x, bits);
        }
    }
    Ok(())
}

// 0 is the existing implementation, 1 measures unpacking with a small
// code table, 2 uses the optimized exponent-adjusted table.
#[inline(always)]
fn raw<const W: usize, const M: usize>(src: &[u8; W], out: &mut [f32; HEAD]) {
    if M == 0 {
        get(src, if W == KEY { 8 } else { 7 }, out);
    } else if M == 1 {
        const NUMBERS: [f32; 256] = {
            let mut x = [0.; 256];
            let mut i = 0;
            while i < 256 {
                x[i] = (i as i32 - 127) as f32;
                i += 1;
            }
            x
        };
        let scale = f32::from_le_bytes(src[..4].try_into().unwrap());
        if W == KEY {
            for j in 0..HEAD {
                out[j] = NUMBERS[src[j + 4] as usize] * scale;
            }
        } else {
            for j in 0..HEAD {
                let bit = j * 7;
                let bytes = u16::from_le_bytes([src[4 + bit / 8], src[4 + (bit + 6) / 8]]);
                let code = (bytes >> (bit % 8)) & 127;
                out[j] = NUMBERS[64 + code as usize] * scale;
            }
        }
    } else {
        fast::read::<W>(src, out);
    }
}

#[inline(never)]
fn read_all<const W: usize, const M: usize>(rows: &[[u8; W]], end: usize) -> u32 {
    let mut x = [0.; HEAD];
    let start = stamp();
    for group in rows.chunks_exact(CTX) {
        for src in &group[..end] {
            raw::<W, M>(src, &mut x);
            core::hint::black_box(&x);
        }
    }
    stamp().wrapping_sub(start)
}

fn reads<const W: usize>(rows: &[[u8; W]], out: &mut impl Write) -> Result<(), &'static str> {
    // Compare *all* decoded bytes as floats out of band, independently of
    // both the timer and attention. Includes odd alignment and the last row.
    let (mut a, mut b, mut c) = ([0.; HEAD], [0.; HEAD], [0.; HEAD]);
    for (i, row) in rows.iter().enumerate() {
        if i % 128 == 0 {
            poll()?;
        }
        get(row, if W == KEY { 8 } else { 7 }, &mut a);
        raw::<W, 1>(row, &mut b);
        raw::<W, 2>(row, &mut c);
        for j in 0..HEAD {
            if a[j].to_bits() != b[j].to_bits() || a[j].to_bits() != c[j].to_bits() {
                return Err("unpack");
            }
        }
    }
    let end = CTX - 1;
    for rep in 0..6 {
        for step in 0..3 {
            poll()?;
            let mode = (step + rep) % 3;
            let us = match mode {
                0 => read_all::<W, 0>(rows, end),
                1 => read_all::<W, 1>(rows, end),
                _ => read_all::<W, 2>(rows, end),
            };
            write!(
                out,
                "KVREAD width={W} end={end} rep={rep} mode={mode} us={us}\r\n"
            )
            .map_err(|_| "output")?;
        }
    }
    Ok(())
}

#[derive(Clone, Copy)]
struct Trial {
    end: usize,
    n: usize,
    rep: usize,
    case: usize,
    seed: u32,
    save: bool,
}

fn trial<const TIMED: u8>(
    net: &mut Network,
    out: &mut impl Write,
    p: Trial,
) -> Result<(), &'static str> {
    let Trial {
        n,
        end,
        rep,
        case,
        mut seed,
        save,
    } = p;
    let used = end - n;
    poll()?;
    let q = &mut net.q[..n * D];
    let k = &mut net.k[..n * KV];
    let v = &mut net.v[..n * KV];
    let z = &mut net.z[..n * D];
    fill(q, &mut seed);
    fill(k, &mut seed);
    fill(v, &mut seed);
    z.fill(f32::NAN);
    let cache = &mut net.cache[0];
    let mut trace = Trace::<TIMED>::default();
    let start = stamp();
    match case {
        0 => Layer {
            data: Some(&mut cache.0),
            k: 8,
            v: 7,
        }
        .compute(used, q, k, v, z, &mut trace),
        1 => fast::dispatch(cache, used, q, k, v, z, &mut trace),
        _ => return Err("case"),
    };
    let us = stamp().wrapping_sub(start);
    let expect = &mut net.x[..n * D];
    if save {
        expect.copy_from_slice(z);
    }
    for (&val, &reference) in z.iter().zip(expect.iter()) {
        if !val.is_finite() || val.to_bits() != reference.to_bits() {
            return Err("fast-bits");
        }
    }
    let mut crc = 0;
    for x in z {
        crc = crate::sfm::crc32(crc, &x.to_le_bytes());
    }
    let [put, zero, poll, qk, sm, pv, _, _] = trace.us;
    write!(out,"KVFAST end={end} n={n} rep={rep} case={case} timed={TIMED} us={us} put={put} zero={zero} poll={poll} qk={qk} sm={sm} pv={pv} crc={crc}\r\n").map_err(|_|"output")?;
    Ok(())
}

pub(crate) fn run(
    net: &mut Network,
    which: &[u8],
    out: &mut impl Write,
) -> Result<(), &'static str> {
    let (ends, timed): (&[usize], bool) = match which {
        b"check" => (&[16, 129, 513, 1025, 2047, 2048], false),
        b"stages" => (&[2047], true),
        _ => return Err("benchmark"),
    };
    // Reserved input for the locked pair. Initialize rows before the
    // standalone decoder test and before every independent layer shape.
    let (history, seed_q) = (0x75e4_c3f1, 0x5168_72ab);
    seed(&mut net.cache[0], history)?;
    let (k, v) = net.cache[0].0.split_at(KEY * GROUPS * CTX);
    reads(k.as_chunks::<KEY>().0, out)?;
    reads(v.as_chunks::<VALUE>().0, out)?;
    for &end in ends {
        for n in [1, BATCH] {
            seed(&mut net.cache[0], history)?;
            for rep in 0..6 {
                for step in 0..2 {
                    let case = (step + rep) % 2;
                    let p = Trial {
                        end,
                        n,
                        rep,
                        case,
                        seed: seed_q,
                        save: rep == 0 && step == 0,
                    };
                    if !timed {
                        trial::<0>(net, out, p)?
                    } else {
                        trial::<1>(net, out, p)?
                    }
                }
            }
        }
    }
    Ok(())
}
