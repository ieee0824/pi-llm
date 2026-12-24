//! Integer inner products directly over one decoded tile. No FP32 weight
//! matrix and no second copy of the compressed file are needed.
use crate::{
    sfm::{Decoder, Frame},
    BATCH, D, F, VOCAB,
};

#[cfg(not(feature = "row-index"))]
use crate::{EMB_FRAMES, FRAMES};

#[cfg(all(feature = "kv-fast", any(test, target_os = "none")))]
#[path = "q4_cpu.rs"]
mod q4_cpu;

pub struct Projector {
    pub dec: Decoder,
    fixed: [i32; BATCH * F],
    #[cfg(all(target_os = "none", feature = "qpu"))]
    pub pipe: crate::accel::Pipeline,
}

// A cache key is valid only inside one uninterrupted call with immutable
// input. It never survives a normalization, attention pass or token change.
// Different column ranges of down_proj must never share packed inputs.
#[cfg(feature = "input-reuse")]
#[derive(Default)]
pub(crate) struct InputTiles(Option<(usize, usize)>);

#[cfg(feature = "input-reuse")]
impl InputTiles {
    pub(crate) fn reuse(&mut self, frame: &Frame) -> bool {
        let columns = (frame.col, frame.k);
        self.0.replace(columns) == Some(columns)
    }
}

pub(crate) fn fixed_row(x: &[f32], fixed: &mut [i32]) -> f32 {
    let mut peak = 0u32;
    for &v in x {
        peak = peak.max(v.to_bits() & 0x7fff_ffff);
    }
    assert!(peak < 0x7f80_0000, "nonfinite input");
    // Scale the largest magnitude to [2^28, 2^29). Tiny inputs are
    // capped so neither this power of two nor its reciprocal overflows.
    let shift = (28 + 127 - (peak >> 23) as i32).min(120);
    let mult = f32::from_bits(((127 + shift) as u32) << 23);
    for (dest, &v) in fixed.iter_mut().zip(x) {
        *dest = (v * mult) as i32;
    }
    f32::from_bits(((127 - shift) as u32) << 23)
}

#[inline(always)]
pub(crate) fn dot(codes: &[u8], x: &[i32]) -> i64 {
    // <=4096 * 8 * 2^29 fits in 45 signed bits. ARMv6 has SMLAL.
    let mut sum = 0i64;
    for (&b, &a) in codes.iter().zip(x) {
        sum += i64::from(i32::from(b) - 8) * i64::from(a);
    }
    sum
}

impl Projector {
    pub fn embed(&mut self, file: &[u8], ids: &[usize], x: &mut [f32]) {
        assert_eq!(x.len(), ids.len() * D);
        assert!(ids.iter().all(|&id| id < VOCAB));
        #[cfg(feature = "row-index")]
        for (&id, out) in ids.iter().zip(x.chunks_exact_mut(D)) {
            #[cfg(target_os = "none")]
            let begin = crate::accel::tick();
            let f = self.dec.embedding_row(file, id);
            #[cfg(target_os = "none")]
            crate::accel::embed_time(begin);
            self.write_embedding(f, 0, out);
        }
        #[cfg(not(feature = "row-index"))]
        for f in &FRAMES[..EMB_FRAMES] {
            if !ids.iter().any(|&id| id >= f.row && id < f.row + f.m) {
                continue;
            }
            #[cfg(all(target_os = "none", feature = "qpu"))]
            crate::accel::decode(&mut self.dec, file, f, true);
            #[cfg(not(all(target_os = "none", feature = "qpu")))]
            self.dec.load(file, f);
            for (i, &id) in ids.iter().enumerate() {
                if !(f.row..f.row + f.m).contains(&id) {
                    continue;
                }
                let row = id - f.row;
                self.write_embedding(f, row, &mut x[i * D..(i + 1) * D]);
            }
        }
    }

    fn write_embedding(&self, f: &Frame, row: usize, mut dest: &mut [f32]) {
        let stride = f.stride();
        let w = &self.dec.codes[row * D..(row + 1) * D];
        for (j, chunk) in w.chunks(f.group()).enumerate() {
            let scale = self.dec.scale(row * stride + j);
            let (vals, rest) = dest.split_at_mut(chunk.len());
            for (v, &code) in vals.iter_mut().zip(chunk) {
                *v = (i32::from(code) - 8) as f32 * scale;
            }
            dest = rest;
        }
    }

    #[cfg(feature = "input-groups")]
    pub fn same_input<const N: usize>(
        &mut self,
        file: &[u8],
        n: usize,
        x: &[f32],
        outputs: [(&[Frame], &mut [f32]); N],
    ) {
        let mut staged = InputTiles::default();
        for (frames, y) in outputs {
            self.linear_one(file, frames, n, x, y, &mut staged);
        }
    }

    // Both projections borrow the same immutable, normalized input. The
    // QPU may reuse only that input, never an activation or an output row.
    #[cfg(all(target_os = "none", feature = "gate-overlap"))]
    pub fn gate_and_up(
        &mut self,
        file: &[u8],
        n: usize,
        x: &[f32],
        (gate_frames, gate): (&[Frame], &mut [f32]),
        (up_frames, up): (&[Frame], &mut [f32]),
    ) {
        #[cfg(feature = "input-reuse")]
        let mut staged = InputTiles::default();
        #[cfg(feature = "kv-probe")]
        let start = crate::accel::tick();
        self.linear_one(
            file,
            gate_frames,
            n,
            x,
            gate,
            #[cfg(feature = "input-reuse")]
            &mut staged,
        );
        #[cfg(feature = "kv-probe")]
        crate::accel::linear_time(start, &gate_frames[0]);
        if crate::accel::failed() || crate::usb::cancelled() {
            return;
        }
        // The basic reuse mode is scoped to one projection.
        #[cfg(all(feature = "input-reuse", not(feature = "input-groups")))]
        let mut staged = InputTiles::default();
        self.pipe.project(
            &mut self.dec,
            file,
            up_frames,
            n,
            x,
            up,
            Some(gate),
            #[cfg(feature = "input-reuse")]
            &mut staged,
        );
    }

    #[inline(always)]
    pub fn linear(&mut self, file: &[u8], frames: &[Frame], n: usize, x: &[f32], y: &mut [f32]) {
        #[cfg(all(target_os = "none", feature = "kv-probe"))]
        let start = crate::accel::tick();
        self.linear_one(
            file,
            frames,
            n,
            x,
            y,
            #[cfg(feature = "input-reuse")]
            &mut InputTiles::default(),
        );
        #[cfg(all(target_os = "none", feature = "kv-probe"))]
        crate::accel::linear_time(start, &frames[0]);
    }

    fn linear_one(
        &mut self,
        file: &[u8],
        frames: &[Frame],
        n: usize,
        x: &[f32],
        y: &mut [f32],
        #[cfg(feature = "input-reuse")] _staged: &mut InputTiles,
    ) {
        assert!((1..=BATCH).contains(&n));
        let k = x.len() / n;
        let m = y.len() / n;
        assert_eq!(x.len(), k * n);
        assert_eq!(y.len(), m * n);
        #[cfg(all(target_os = "none", feature = "qpu"))]
        if crate::accel::gpu() {
            self.pipe.project(
                &mut self.dec,
                file,
                frames,
                n,
                x,
                y,
                #[cfg(feature = "gate-overlap")]
                None,
                #[cfg(feature = "input-reuse")]
                _staged,
            );
            return;
        }
        #[cfg(all(target_os = "none", feature = "qpu"))]
        if crate::accel::wide() {
            return self.cpu::<true>(file, frames, n, x, y);
        }
        self.cpu::<false>(file, frames, n, x, y);
    }

    fn cpu<const WIDE: bool>(
        &mut self,
        file: &[u8],
        frames: &[Frame],
        n: usize,
        x: &[f32],
        y: &mut [f32],
    ) {
        let k = x.len() / n;
        let m = y.len() / n;
        let mut inv = [0.0; BATCH];
        for (i, scale) in inv[..n].iter_mut().enumerate() {
            let r = i * k..(i + 1) * k;
            *scale = fixed_row(&x[r.clone()], &mut self.fixed[r]);
        }
        y.fill(0.0);
        for f in frames {
            assert!(f.row + f.m <= m && f.col + f.k <= k);
            #[cfg(all(target_os = "none", feature = "kv-fast"))]
            if WIDE
                && q4_cpu::supported(f, k, &self.fixed)
                && crate::sfm::pack::packed_frame(file, f)
            {
                self.q4_frame(file, f, k, &inv[..n], y);
                continue;
            }
            #[cfg(all(target_os = "none", feature = "qpu"))]
            crate::accel::decode(&mut self.dec, file, f, false);
            #[cfg(not(all(target_os = "none", feature = "qpu")))]
            self.dec.load(file, f);
            #[cfg(all(target_os = "none", feature = "qpu"))]
            let tick = crate::accel::tick();
            let stride = f.stride();
            let group = f.group();
            if WIDE {
                assert!(
                    f.k % 8 == 0 && group % 8 == 0 && (self.dec.codes.as_ptr() as usize) % 4 == 0
                );
            }
            for row in 0..f.m {
                if row % 16 == 0 {
                    crate::service();
                }
                let mut accum = [0.0; BATCH];
                let codes = &self.dec.codes[row * f.k..(row + 1) * f.k];
                for (j, block) in codes.chunks(group).enumerate() {
                    let scale = self.dec.scale(row * stride + j);
                    let offset = f.col + j * group;
                    for (i, z) in accum[..n].iter_mut().enumerate() {
                        let pos = i * k + offset;
                        let input = &self.fixed[pos..pos + block.len()];
                        let sum = if WIDE {
                            extern "C" {
                                fn sara_dot8(codes: *const u8, input: *const i32, n: usize) -> i64;
                            }
                            // Each nonempty block starts on a word boundary and has
                            // a multiple of eight elements (checked once per tile).
                            unsafe { sara_dot8(block.as_ptr(), input.as_ptr(), block.len()) }
                        } else {
                            dot(block, input)
                        };
                        *z += sum as f32 * scale;
                    }
                }
                // down_proj has two horizontal tiles. The second one must
                // add to the first even when its group width is different.
                for i in 0..n {
                    y[i * m + f.row + row] += accum[i] * inv[i];
                }
            }
            #[cfg(all(target_os = "none", feature = "qpu"))]
            crate::accel::cpu_time(tick);
        }
        assert!(y.iter().all(|v| v.is_finite()), "nonfinite projection");
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn exact_product_and_tail() {
        let x = [1.0, -0.5, 0.25, 0.125, 4.0];
        let mut fixed = [0; 5];
        let inv = fixed_row(&x, &mut fixed);
        let codes = [15, 1, 8, 10, 6];
        let sum = dot(&codes[..3], &fixed[..3]) as f32 * 0.5
            + dot(&codes[3..], &fixed[3..]) as f32 * 0.25;
        assert_eq!(sum * inv, 3.3125);
        assert_eq!(dot(&[1; 4096], &[1 << 28; 4096]), -7i64 * 4096 * (1 << 28));
    }
}
