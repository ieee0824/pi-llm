//! Integer lookup for the leading pair only. The 64 groups share 16 KiB
//! of immutable tables between all rows and all four logical processors.
use super::Input;
use alloc::vec::Vec;

#[repr(C, align(64))]
pub(super) struct Leading([[i32; 16]; 4]);
const _: () = assert!(core::mem::size_of::<Leading>() == 256);

impl Leading {
    pub fn prepare(dst: &mut Vec<Self>, x: &[Input], groups: usize) {
        dst.clear();
        if groups != 64 || x.len() != 128 {
            return;
        }
        dst.extend((0..groups).map(|g| {
            let mut out = Self([[0; 16]; 4]);
            for (p, input) in [&x[g], &x[groups + g]].into_iter().enumerate() {
                let a = i32::from(input.pairs[0] as i16);
                let b = input.pairs[0] >> 16;
                // Subtract 8*sum(x) exactly once. The largest absolute
                // intermediate is at most 32*(15+8)*32768.
                for j in 0..16 {
                    out.0[2 * p][j] = a * j as i32 - input.correction;
                    out.0[2 * p + 1][j] = b * j as i32;
                }
            }
            out
        }));
    }
}

#[test]
fn leading_pair_keeps_signed_inputs_and_bias_once() {
    let mut x = Vec::new();
    for i in 0..128 {
        let a = [i16::MIN, -1, 1, i16::MAX][i % 4];
        let b = [i16::MAX, -12, 3, i16::MIN][(i / 4) % 4];
        let pair = i32::from(a as u16) | i32::from(b) << 16;
        x.push(Input {
            pairs: [pair; 16],
            correction: 8 * 16 * (i32::from(a) + i32::from(b)),
            factor: 1.0,
        });
    }
    let mut tab = Vec::new();
    Leading::prepare(&mut tab, &x, 64);
    assert_eq!(tab.len(), 64);
    for (i, v) in x.iter().enumerate() {
        let t = &tab[i % 64].0;
        let j = i / 64 * 2;
        for u in 0..=255 {
            let (a, b) = (u & 15, u >> 4);
            let left = i32::from(v.pairs[0] as i16);
            let right = v.pairs[0] >> 16;
            let direct = (a as i32 - 8) * left + (b as i32 - 8) * right;
            assert_eq!(
                t[j][a] + t[j + 1][b] + 15 * (a as i32 * left + b as i32 * right),
                16 * direct
            );
        }
    }
    Leading::prepare(&mut tab, &x[..64], 64);
    assert!(tab.is_empty());
    Leading::prepare(&mut tab, &x, 344);
    assert!(tab.is_empty());
}
