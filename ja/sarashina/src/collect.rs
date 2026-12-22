//! Recover the output a frame at a time. The GPU always retains a
//! separate NaN-initialized DMA target. Never skip its finite check.
use crate::Frame;

// Each row interval must be written at column 0 first, then covered by
// consecutive column slices of the same height. Check before skipping
// initialization, so even a new partition can use the old accumulation.
pub fn covered(frames: &[Frame], rows: usize, cols: usize) -> bool {
    let (mut r, mut c, mut height) = (0, 0, 0);
    for f in frames {
        if f.row != r || f.col != c || f.m == 0 || f.k == 0 || f.m > rows - r || f.k > cols - c {
            return false;
        }
        if c == 0 {
            height = f.m;
        } else if height != f.m {
            return false;
        }
        c += f.k;
        if c == cols {
            r += height;
            c = 0;
        }
    }
    r == rows && c == 0
}

#[inline(always)]
fn initial(value: f32) -> f32 {
    // Equivalent to +0 + value. On this board start.S enables VFP
    // flush-to-zero. Match its treatment of signed zero and subnormals.
    #[cfg(target_arch = "arm")]
    if value.to_bits() << 1 < 0x0100_0000 {
        return 0.;
    }
    #[cfg(not(target_arch = "arm"))]
    if value == 0.0 {
        return 0.;
    }
    value
}

pub fn store(dst: &mut [f32], src: &[f32], first: bool) -> bool {
    assert_eq!(dst.len(), src.len());
    if first {
        #[cfg(all(target_arch = "arm", feature = "collect-words"))]
        if !src.is_empty() && src.len() % 8 == 0 {
            extern "C" {
                fn sara_collect(dst: *mut f32, src: *const f32, count: usize) -> u32;
            }
            // Both slices contain exactly count words and are disjoint
            // and naturally aligned. Only whole groups reach the loop.
            return unsafe { sara_collect(dst.as_mut_ptr(), src.as_ptr(), src.len()) == 0 };
        }
        for (d, &v) in dst.iter_mut().zip(src) {
            if !v.is_finite() {
                return false;
            }
            *d = initial(v);
        }
    } else {
        for (d, &v) in dst.iter_mut().zip(src) {
            *d += v;
            if !d.is_finite() {
                return false;
            }
        }
    }
    true
}

// Executed by the read-only audit so QEMU can exercise the ARM code
// even on a virtual machine with no VC4. The destination is poisoned.
pub fn check() -> bool {
    let mut src = [0.0; 32];
    let mut dst = [-33.0; 34];
    for (i, x) in src.iter_mut().enumerate() {
        *x = f32::from_bits(
            [
                0, 0x80000000, 1, 0x807fffff, 0x00800000, 0x80800000, 0x7f7fffff, 0xff7fffff,
                0x3e123456, 0xbc123456,
            ][i % 10],
        );
    }
    if !store(&mut dst[1..33], &src, true) || dst[0] != -33.0 || dst[33] != -33.0 {
        return false;
    }
    for (v, &z) in dst[1..33].iter().zip(&src) {
        let zero = core::hint::black_box(0.0f32);
        if v.to_bits() != (zero + z).to_bits() {
            return false;
        }
    }
    for i in 0..32 {
        let x = src[i];
        for bad in [
            f32::INFINITY,
            f32::NEG_INFINITY,
            f32::NAN,
            f32::from_bits(0xff800001),
        ] {
            src[i] = bad;
            if store(&mut dst[1..33], &src, true) {
                return false;
            }
        }
        src[i] = x;
    }
    !store(&mut [f32::MAX], &[f32::MAX], false)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn finite_and_ordered() {
        assert!(check());
        let mut dst = [f32::NAN; 17];
        let src = [-2.0; 17];
        assert!(store(&mut dst, &src, true));
        assert_eq!(dst, src);
        assert!(store(&mut dst, &[4.0; 17], false));
        assert_eq!(dst, [2.0; 17]);
        assert!(!store(&mut dst, &[f32::NAN; 17], false));
    }
    #[test]
    fn require_full_row_stripes() {
        let f = |row, col, m, k| Frame {
            row,
            col,
            m,
            k,
            g: 32,
            size: 0,
            pos: 0,
            decoded: 0,
        };
        assert!(covered(
            &[f(0, 0, 2, 6), f(2, 0, 3, 4), f(2, 4, 3, 2)],
            5,
            6
        ));
        for bad in [
            f(2, 5, 3, 1),
            f(2, 3, 3, 3),
            f(2, 4, 2, 2),
            f(1, 4, 3, 2),
            f(2, 4, 3, 3),
            f(2, 4, 3, 0),
        ] {
            assert!(!covered(&[f(0, 0, 2, 6), f(2, 0, 3, 4), bad], 5, 6));
        }
        assert!(!covered(&[f(0, 0, 2, 6)], 3, 6));
        assert!(!covered(&[f(0, 0, 2, 4)], 2, 6));
    }
    #[test]
    fn all_model_projections() {
        use crate::{D, EMB_FRAMES, F, FRAMES, VOCAB};
        for layer in 0..24 {
            let i = EMB_FRAMES + layer * 12;
            let f = &FRAMES[i..i + 12];
            for (j, m) in [(1, D), (2, D / 2), (3, D / 2), (4, D)] {
                assert!(covered(&f[j..j + 1], m, D));
            }
            for j in [6, 8] {
                assert!(covered(&f[j..j + 2], F, D));
            }
            assert!(covered(&f[10..12], D, F));
        }
        assert!(covered(&FRAMES[EMB_FRAMES + 24 * 12 + 1..], VOCAB, D));
    }
}
