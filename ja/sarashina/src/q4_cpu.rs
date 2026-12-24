//! CPU mode F only, over the same verified q4x16 bundles as the QPU.
//! Each row has eight coefficients per 32-bit word. Factor -8 out of
//! the inner loop: sum((c-8)*x) = sum(c*x) - 8*sum(x). Both integer
//! terms fit in i64 (at most 4096 * 15 * 2^29). Round *after* subtraction.
use super::*;

#[cfg(all(target_os = "none", feature = "kv-vfp"))]
core::arch::global_asm!(".set q4_double, 0", include_str!("q4_cpu.S"), options(raw));
#[cfg(all(target_os = "none", not(feature = "kv-vfp")))]
core::arch::global_asm!(".set q4_double, 1", include_str!("q4_cpu.S"), options(raw));

#[repr(C, align(8))]
#[derive(Clone, Copy)]
struct Pair([i32; 2]);

#[cfg(target_os = "none")]
extern "C" {
    fn sara_q4_one(code: *const u8, x: *const i32, n: usize) -> i64;
    fn sara_q4_two(code: *const u8, x: *const Pair, n: usize, sums: *mut i64);
}

const GROUPS: usize = 4096 / 32;
pub(super) fn supported(f: &Frame, k: usize, fixed: &[i32]) -> bool {
    f.k > 0
        && f.k <= 4096
        && f.k % 8 == 0
        && f.m % 16 == 0
        && f.group() >= 32
        && f.group() % 8 == 0
        && f.stride() <= GROUPS
        && f.col % 2 == 0
        && k % 2 == 0
        && fixed.as_ptr() as usize % 8 == 0
}

// Pair adjacent queries so each coefficient is extracted once for both.
// A final unpaired input always uses the original contiguous row.
fn prepare(
    f: &Frame,
    k: usize,
    fixed: &[i32],
    n: usize,
    pairs: &mut [Pair],
    offsets: &mut [[i64; GROUPS]; BATCH],
) {
    for (i, offset) in offsets[..n].iter_mut().enumerate() {
        let start = i * k + f.col;
        let x = &fixed[start..start + f.k];
        for (dest, group) in offset.iter_mut().zip(x.chunks(f.group())) {
            *dest = group.iter().map(|&v| i64::from(v)).sum::<i64>() * 8;
        }
        if i % 2 == 1 {
            let prev = &fixed[start - k..start - k + f.k];
            let pos = i / 2 * f.k;
            for j in 0..f.k {
                pairs[pos + j] = Pair([prev[j], x[j]]);
            }
        }
    }
}

#[cfg(target_os = "none")]
impl Projector {
    // Called only after supported() and packed_frame() have succeeded.
    pub(super) fn q4_frame(
        &mut self,
        file: &[u8],
        f: &Frame,
        k: usize,
        inv: &[f32],
        y: &mut [f32],
    ) {
        use crate::{accel, sfm::pack};
        let tick = accel::tick();
        pack::load_scales(&mut self.dec, file, f);
        let ([here, tail, _], _) = pack::direct_parts(file, f);
        accel::decode_time(tick, false);

        let tick = accel::tick();
        let n = inv.len();
        let m = y.len() / n;
        let mut offsets = [[0i64; GROUPS]; BATCH];
        // Codes are never expanded on this path. Pair has no padding,
        // accepts every bit pattern, and align_to skips any leading bytes.
        let pairs = unsafe { self.dec.codes.align_to_mut::<Pair>().1 };
        prepare(f, k, &self.fixed, n, pairs, &mut offsets);
        let pairs = unsafe { self.dec.codes.align_to::<Pair>().1 };
        let stride = f.stride();
        let group = f.group();
        let mut row = 0;
        for part in [here, tail] {
            // A split between memory banks always falls between bundles.
            assert!(part.len() % (8 * f.k) == 0 && part.as_ptr() as usize % 4 == 0);
            for bundle in part.chunks_exact(8 * f.k) {
                crate::service();
                for lane in 0..16 {
                    let mut accum = [0.; BATCH];
                    for j in 0..stride {
                        let col = j * group;
                        let count = group.min(f.k - col);
                        let code = bundle[8 * col + 4 * lane..].as_ptr();
                        let scale = self.dec.scale(row * stride + j);
                        // SAFETY: every group contains at least eight and
                        // a multiple of eight inputs. For each eight the
                        // asm reads one aligned word at a 64-byte stride
                        // within this bundle. Slices check both inputs and
                        // the 8-byte alignment holds even at the last group.
                        for p in 0..n / 2 {
                            let start = p * f.k + col;
                            let x = &pairs[start..start + count];
                            let mut sums = [0i64; 2];
                            unsafe { sara_q4_two(code, x.as_ptr(), count, sums.as_mut_ptr()) };
                            for (l, sum) in sums.into_iter().enumerate() {
                                let i = 2 * p + l;
                                accum[i] += (sum - offsets[i][j]) as f32 * scale;
                            }
                        }
                        if n % 2 == 1 {
                            let i = n - 1;
                            let start = i * k + f.col + col;
                            let x = &self.fixed[start..start + count];
                            let sum = unsafe { sara_q4_one(code, x.as_ptr(), count) };
                            accum[i] += (sum - offsets[i][j]) as f32 * scale;
                        }
                    }
                    for i in 0..n {
                        y[i * m + f.row + row] += accum[i] * inv[i];
                    }
                    row += 1;
                }
            }
        }
        assert_eq!(row, f.m);
        accel::cpu_time(tick);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{EMB_FRAMES, FRAMES};

    #[test]
    fn reject_shapes_unsupported_by_the_assembly() {
        let storage = [Pair([0; 2]); 2];
        let fixed = &storage[0].0;
        let f = FRAMES[EMB_FRAMES..].iter().find(|f| f.g != 0).unwrap();
        let width = (f.col + f.k).max(D);
        for bad in [
            Frame { k: 0, ..*f },
            Frame { k: 4104, ..*f },
            Frame { k: 31, ..*f },
            Frame { col: 1, ..*f },
            Frame { m: 15, ..*f },
            Frame { g: 0, ..*f },
            Frame { g: 16, ..*f },
            Frame { g: 35, ..*f },
        ] {
            assert!(!supported(&bad, width, fixed));
        }
    }

    #[test]
    fn direct_dot_shapes_and_corrections() {
        let mut inputs = vec![0i32; F * BATCH + 1];
        let skip = usize::from(inputs.as_ptr() as usize % 8 != 0);
        let fixed = &mut inputs[skip..];
        for (j, v) in fixed.iter_mut().enumerate() {
            *v = match j % 7 {
                0 => (1 << 29) - 1,
                1 => 1 - (1 << 29),
                2 => 0,
                _ => (j as i32 * 2947) - (1 << 27),
            }
        }
        let mut pairs = vec![Pair([0; 2]); BATCH / 2 * 4096];
        for f in FRAMES[EMB_FRAMES..].iter().filter(|f| f.g != 0) {
            let width = (f.col + f.k).max(D);
            assert!(supported(f, width, fixed));
            assert!(!supported(f, width, &fixed[1..]));
            assert!(!supported(f, width + 1, fixed));
            for n in [1, 2, 3, BATCH - 1, BATCH] {
                let mut offsets = [[0; GROUPS]; BATCH];
                prepare(f, width, fixed, n, &mut pairs[..n / 2 * f.k], &mut offsets);
                for i in 0..n {
                    let start = i * width + f.col;
                    let row = &fixed[start..start + f.k];
                    for (g, chunk) in row.chunks(f.group()).enumerate() {
                        let mut expected = 0i64;
                        let mut actual = 0i64;
                        for (j, &x) in chunk.iter().enumerate() {
                            let c = ((i + g + j) % 16) as i64;
                            let prepared = if i < n / 2 * 2 {
                                pairs[i / 2 * f.k + g * f.group() + j].0[i % 2]
                            } else {
                                x
                            };
                            assert_eq!(x, prepared);
                            expected += (c - 8) * i64::from(x);
                            actual += c * i64::from(prepared);
                        }
                        assert_eq!(expected, actual - offsets[i][g]);
                    }
                }
            }
        }
    }
}
