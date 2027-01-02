//! Bound both signed digits of two Q8 sums before packing their products.
//! One decision applies to all weight rows of a 32-element activation.
//! Four independent partial sums per row must survive until FP32 scaling.
use super::Input;

pub(in crate::qwen4) const BLOCKS: usize = 64;
pub(in crate::qwen4) type Words = [[i32; 4]; 9];

#[derive(Default, Copy, Clone)]
pub(in crate::qwen4) struct Masks {
    pub(super) full: u64,
    pub(super) halves: u64,
}

impl Masks {
    pub(in crate::qwen4) fn counts(self) -> [u32; 3] {
        let (a, b) = (self.full.count_ones(), self.halves.count_ones());
        [a, b, BLOCKS as u32 - a - b]
    }
}

impl Input {
    /// Scratch lives in the unused tail of the BSP seed buffer. Each lane
    /// gets (x, 256*x) as two signed words and the first half's bias.
    pub(in crate::qwen4) fn prepare_pairs(&self, words: &mut [Words]) -> Option<Masks> {
        if self.k || self.n != 32 * BLOCKS || self.q.len() < self.n || words.len() != BLOCKS {
            return None;
        }
        let mut masks = Masks::default();
        for (i, (q, w)) in self.q[..self.n].chunks_exact(32).zip(words).enumerate() {
            let mut full = true;
            let mut halves = true;
            for lane in 0..4 {
                let mut bound = [0u32; 2];
                let mut sum = 0;
                for (half, total) in bound.iter_mut().enumerate() {
                    for k in 0..4 {
                        let x = i32::from(q[half * 16 + lane * 4 + k]);
                        *total += x.unsigned_abs();
                        if half == 0 {
                            sum += x;
                        }
                        w[1 + half * 4 + k][lane] = (x & 0xffff) | (x << 24);
                    }
                }
                w[0][lane] = -128 * sum;
                // |weight| <= 128, so both signed digits fit in 16 bits.
                full &= bound[0] + bound[1] <= 255;
                halves &= bound[0] <= 255 && bound[1] <= 255;
            }
            if full {
                masks.full |= 1 << i;
            } else if halves {
                masks.halves |= 1 << i;
            }
        }
        Some(masks)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::vec;

    // Emulate the two signed word multiplies in one VPDPWSSD lane, with
    // modular addition. Compare with two independent mathematical dots.
    fn check(w: &Words, lane: usize, x: &[i8], half: Option<usize>, seed: &mut u32) {
        let mut p = 0i32;
        let mut expected = [0; 2];
        let mut bias = 0;
        for t in 0..8 {
            if half.is_some_and(|h| h != t / 4) {
                continue;
            }
            *seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            let l = (*seed >> 16) as i8;
            let h = (*seed >> 24) as i8;
            let a = i32::from(x[t / 4 * 16 + lane * 4 + t % 4]);
            expected[0] += a * i32::from(l);
            expected[1] += a * i32::from(h);
            bias -= 128 * a;
            let v = w[1 + t][lane];
            p = p
                .wrapping_add((i32::from(l) + 128) * i32::from(v as i16))
                .wrapping_add((i32::from(h) << 8) * (v >> 16));
        }
        if half == Some(0) {
            assert_eq!(bias, w[0][lane]);
        }
        p = p.wrapping_add(bias);
        assert_eq!([i32::from(p as i16), p.wrapping_add(32768) >> 16], expected);
    }

    #[test]
    fn packed_pairs_and_fallback_are_disjoint_at_the_limit() {
        let mut x = Input::new();
        let mut words = vec![[[0; 4]; 9]; BLOCKS];
        assert!(x.prepare_pairs(&mut words).is_none());
        x.n = 2048;
        assert!(x.prepare_pairs(&mut words[..63]).is_none());
        x.q[0..4].copy_from_slice(&[-128, 127, 0, 0]); // 255
        x.q[32 + 15] = -128;
        x.q[32 + 31] = -128; // 256, split between halves
        x.q[64 + 16..64 + 20].copy_from_slice(&[127, 127, 1, -1]); // 256
        x.q[2047] = -127;
        x.q[2046] = 127;
        x.q[2045] = -2;
        let mask = x.prepare_pairs(&mut words).unwrap();
        assert_eq!(mask.counts(), [61, 1, 2]);
        assert_eq!(mask.halves, 2);
        assert_eq!(mask.full, !(6 | (1 << 63)));
        x.q.fill(0);
        assert_eq!(x.prepare_pairs(&mut words).unwrap().counts(), [64, 0, 0]);
        assert!(words.iter().all(|w| *w == [[0; 4]; 9]));
    }

    #[test]
    fn signed_pairs_match_independent_dots() {
        let mut x = Input::new();
        x.n = 2048;
        let mut words = vec![[[0; 4]; 9]; BLOCKS];
        let mut seed = 0x719c_e90bu32;
        let mut seen = [0; 3];
        for _ in 0..256 {
            for (i, v) in x.q[..2048].iter_mut().enumerate() {
                seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                *v = ((seed >> 24) as i8) >> (i / 32 % 3);
            }
            let masks = x.prepare_pairs(&mut words).unwrap();
            for (n, add) in seen.iter_mut().zip(masks.counts()) {
                *n += add;
            }
            for (i, w) in words.iter().enumerate() {
                let q = &x.q[32 * i..][..32];
                for lane in 0..4 {
                    if masks.full >> i & 1 == 1 {
                        check(w, lane, q, None, &mut seed);
                    } else if masks.halves >> i & 1 == 1 {
                        check(w, lane, q, Some(0), &mut seed);
                        check(w, lane, q, Some(1), &mut seed);
                    }
                }
            }
        }
        assert!(seen.iter().all(|&n| n > 0));
    }
}
