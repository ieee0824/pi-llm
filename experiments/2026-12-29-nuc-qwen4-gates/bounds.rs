//! Independent check of every exp correction in the frozen math profile.
#![allow(dead_code)]
#[path = "../../nuc/src/qwen4/portable.rs"]
mod portable;
#[path = "../../nuc/src/qwen4/rounding.rs"]
mod rounding;
use rounding::{BEGIN, GROUPS, HEADER, WIDTH};
fn main() {
    let a = std::fs::read(std::env::args_os().nth(1).expect("input math.bin")).unwrap();
    let index = |i: usize| u32::from_le_bytes(a[4 * i..4 * i + 4].try_into().unwrap()) as usize;
    let mid = 1u64 << 28;
    for sign in 0..2 {
        let mut hist = [0; 30];
        let mut all = 0;
        let mut inside = 0;
        let mut max = 0;
        let mut key = 0;
        let mut by = [0u64; 12];
        for i in 0..GROUPS {
            let g = sign * GROUPS + i;
            for p in index(g)..index(g + 1) {
                let t = u16::from_le_bytes(a[HEADER + 2 * p..][..2].try_into().unwrap());
                let bits = ((sign as u32) << 31) | (BEGIN + i as u32 * WIDTH + u32::from(t >> 1));
                let x = f32::from_bits(bits);
                all += 1;
                if x.abs() > 80. {
                    continue;
                }
                inside += 1;
                let y = portable::exp_intermediate(x);
                assert_eq!(
                    rounding::apply(&a, 0, x, y as f32).to_bits(),
                    x.exp().to_bits()
                );
                let dist = (y.to_bits() & (2 * mid - 1)).abs_diff(mid);
                hist[dist.checked_ilog2().unwrap_or(0) as usize] += 1;
                if dist > max {
                    max = dist;
                    key = bits;
                }
                let bin = (x.abs().log2().floor() as i32 + 5).clamp(0, 11) as usize;
                by[bin] = by[bin].max(dist);
            }
        }
        println!("sign={sign} all={all} inside={inside} max={max} key={key:08x} ulp={}\nhist={hist:?}\nexponents from -5 to +6: {by:?}",max as f64/(mid*2) as f64);
    }
}
