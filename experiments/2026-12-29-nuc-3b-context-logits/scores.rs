//! Score a short list from an archived normalized 2048-D vector.
//! Original QW41 C on-disk nibbles. One integer sum per 32 columns,
//! then two multiplies and a left-to-right FP32 accumulation.
use std::io::{self, BufRead, Read};

const D: usize = 2048;
const VOCAB: usize = 151936;

fn word(bytes: &[u8], at: usize) -> u32 {
    u32::from_le_bytes(bytes[at..at + 4].try_into().unwrap())
}

fn main() {
    let mut file = std::fs::File::open(std::env::var_os("NUC_CODER3").unwrap()).unwrap();
    let mut weights = vec![0; 64 + D * VOCAB * 5 / 8];
    file.read_exact(&mut weights).unwrap();
    let (codes, scales) = weights[64..].split_at(D * VOCAB / 2);
    let raw = std::fs::read(std::env::args_os().nth(1).unwrap()).unwrap();
    let mut rows = raw.chunks_exact(D * 4 + 8);
    assert!(rows.remainder().is_empty());
    for line in io::stdin().lock().lines() {
        let line = line.unwrap();
        let mut fields = line.split_whitespace().map(|s| s.parse::<usize>().unwrap());
        let r = rows.next().unwrap();
        for idx in [0, 4] {
            assert_eq!(fields.next().unwrap(), word(r, idx) as usize);
        }
        let mut q = [0i32; D];
        let mut scales_x = [0f32; D / 32];
        for (g, factor) in scales_x.iter_mut().enumerate() {
            let x: [f32; 32] =
                std::array::from_fn(|j| f32::from_bits(word(r, 8 + (g * 32 + j) * 4)));
            assert!(x.iter().all(|z| z.is_finite()));
            let peak = x.iter().fold(0f32, |v, t| v.max(t.abs()));
            *factor = peak / 32767.;
            if peak == 0. {
                continue;
            }
            let inv = 32767. / peak;
            for (j, t) in x.into_iter().enumerate() {
                let y = if inv.is_finite() {
                    t * inv
                } else {
                    t / peak * 32767.
                };
                q[g * 32 + j] = i32::from((y + 0.5f32.copysign(y)) as i16);
            }
        }
        let mut line = String::new();
        for id in fields {
            assert!(id < VOCAB);
            let start = id / 16 * (D * 8) + id % 16 * 4;
            let mut acc = 0f32;
            for (g, &factor) in scales_x.iter().enumerate() {
                let mut sum = 0i32;
                for c in 0..32 {
                    let byte = codes[start + (g * 4 + c / 8) * 64 + c % 4];
                    let w = i32::from(byte >> ((c % 8) / 4 * 4) & 15) - 8;
                    sum += w * q[g * 32 + c];
                }
                let scale = f32::from_bits(word(scales, 4 * (id * (D / 32) + g)));
                acc += (sum as f32 * factor) * scale;
            }
            assert!(acc.is_finite());
            use std::fmt::Write;
            write!(line, " {:08x}", acc.to_bits()).unwrap();
        }
        println!("{}", line.trim_start());
    }
    assert!(rows.next().is_none());
}
