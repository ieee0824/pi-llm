//! One batch of causal prefill or a single incremental token.
//! The KV arrays are indexed by absolute position and are never shifted.
use crate::{
    matmul::Projector,
    sfm::{from_bf, to_bf, u32at, Frame},
    BATCH, CTX, D, EMB_FRAMES, F, FRAMES, VOCAB,
};

const HEAD: usize = 80;
const KV: usize = 8 * HEAD;
const LAYERS: usize = 24;
const PER_LAYER: usize = 12;
const END: usize = EMB_FRAMES + LAYERS * PER_LAYER;
const ROPE: &[u8] = include_bytes!(concat!(env!("SARA_ASSETS"), "/rope.bin"));

struct Cache {
    keys: [[u16; KV]; CTX],
    values: [[u16; KV]; CTX],
}

pub struct Network {
    pub proj: Projector,
    cache: [Cache; LAYERS],
    x: [f32; BATCH * D],
    z: [f32; BATCH * D],
    q: [f32; BATCH * D],
    k: [f32; BATCH * KV],
    v: [f32; BATCH * KV],
    gate: [f32; BATCH * F],
    up: [f32; BATCH * F],
    logits: [f32; VOCAB],
}

fn sqrt(x: f64) -> f64 {
    #[cfg(target_arch = "arm")]
    unsafe {
        let y: f64;
        core::arch::asm!("vsqrt.f64 {y}, {x}",y=out(dreg_low16)y,x=in(dreg_low16)x,
                         options(pure,nomem,nostack));
        y
    }
    #[cfg(not(target_arch = "arm"))]
    {
        x.sqrt()
    }
}

// Range reduction and a short series on |r| <= ln(2)/2. Split ln(2)
// prevents cancellation when the exponent is large.
fn exp(x: f32) -> f32 {
    if x < -80.0 {
        return 0.0;
    }
    let x = x.min(80.0);
    let n = (x * core::f32::consts::LOG2_E + if x < 0.0 { -0.5 } else { 0.5 }) as i32;
    let r = (x - n as f32 * 0.6933594) + n as f32 * 0.00021219444;
    let p = 1.0
        + r * (1.0
            + r * (0.5
                + r * (1.0 / 6.0
                    + r * (1.0 / 24.0 + r * (1.0 / 120.0 + r * (1.0 / 720.0 + r / 5040.0))))));
    f32::from_bits(((127 + n) as u32) << 23) * p
}

fn norm(file: &[u8], f: &Frame, x: &[f32], y: &mut [f32]) {
    let w = f.bytes(file);
    assert!(f.g == 0 && w.len() == D * 2 && x.len() == y.len());
    for (src, dst) in x.as_chunks::<D>().0.iter().zip(y.as_chunks_mut::<D>().0) {
        let sum = src
            .iter()
            .fold(0.0f64, |s, &a| s + f64::from(a) * f64::from(a));
        let inv = (1.0 / sqrt(sum / (D as f64) + 0.00001)) as f32;
        for j in 0..D {
            dst[j] = src[j] * inv * from_bf(u16::from_le_bytes([w[2 * j], w[2 * j + 1]]));
        }
    }
}

fn rotate(x: &mut [f32], pos: usize) {
    let half = HEAD / 2;
    for j in 0..half {
        let off = (pos * half + j) * 8;
        let sin = f32::from_bits(u32at(ROPE, off));
        let cos = f32::from_bits(u32at(ROPE, off + 4));
        for head in x.as_chunks_mut::<HEAD>().0 {
            let (a, b) = (head[j], head[j + half]);
            head[j] = a * cos - b * sin;
            head[j + half] = a * sin + b * cos;
        }
    }
}

impl Cache {
    fn attend(&mut self, pos: usize, q: &mut [f32], k: &mut [f32], v: &[f32], out: &mut [f32]) {
        rotate(q, pos);
        rotate(k, pos);
        for j in 0..KV {
            self.keys[pos][j] = to_bf(k[j]);
            self.values[pos][j] = to_bf(v[j]);
        }
        let mut scores = [0.0; CTX];
        let row = &mut scores[..=pos];
        for (h, query) in q.as_chunks::<HEAD>().0.iter().enumerate() {
            crate::service();
            let off = h / 2 * HEAD;
            let mut peak = f32::NEG_INFINITY;
            for (t, score) in row.iter_mut().enumerate() {
                let keys = &self.keys[t][off..off + HEAD];
                let mut dot = 0.0f32;
                for j in 0..HEAD {
                    dot += query[j] * from_bf(keys[j]);
                }
                *score = dot * 0.1118034; // 1 / sqrt(80)
                peak = peak.max(*score);
            }
            let mut den = 0.0f64;
            for score in row.iter_mut() {
                *score = exp(*score - peak);
                den += f64::from(*score);
            }
            let dest = &mut out[h * HEAD..(h + 1) * HEAD];
            dest.fill(0.0);
            for (t, &score) in row.iter().enumerate() {
                let coeff = score / (den as f32);
                let value = &self.values[t][off..off + HEAD];
                for j in 0..HEAD {
                    dest[j] += coeff * from_bf(value[j]);
                }
            }
        }
    }
}

fn add(dst: &mut [f32], src: &[f32]) {
    for (a, &b) in dst.iter_mut().zip(src) {
        *a += b;
    }
}

pub struct Prediction {
    pub best: usize,
    pub score: f32,
    pub second: usize,
    pub runner: f32,
}

impl Network {
    fn block(&mut self, layer: usize, used: usize, n: usize, file: &[u8]) {
        let start = EMB_FRAMES + layer * PER_LAYER;
        let f = &FRAMES[start..start + PER_LAYER];
        let x = &mut self.x[..n * D];
        let z = &mut self.z[..n * D];
        let q = &mut self.q[..n * D];
        let k = &mut self.k[..n * KV];
        let v = &mut self.v[..n * KV];
        let gate = &mut self.gate[..n * F];
        let up = &mut self.up[..n * F];
        let p = &mut self.proj;
        norm(file, &f[0], x, z);
        p.linear(file, &f[1..2], n, z, q);
        p.linear(file, &f[2..3], n, z, k);
        p.linear(file, &f[3..4], n, z, v);
        for i in 0..n {
            let r = i * D..(i + 1) * D;
            let s = i * KV..(i + 1) * KV;
            self.cache[layer].attend(
                used + i,
                &mut q[r.clone()],
                &mut k[s.clone()],
                &v[s],
                &mut z[r],
            );
        }
        p.linear(file, &f[4..5], n, z, q);
        add(x, q);
        norm(file, &f[5], x, z);
        p.linear(file, &f[6..8], n, z, gate);
        p.linear(file, &f[8..10], n, z, up);
        for (a, &b) in gate.iter_mut().zip(up.iter()) {
            *a = (*a / (1.0 + exp(-*a))) * b;
        }
        p.linear(file, &f[10..12], n, gate, z);
        add(x, z);
    }

    pub fn advance(
        &mut self,
        file: &[u8],
        used: usize,
        ids: &[usize],
        last: bool,
        mut progress: impl FnMut(usize),
    ) -> Option<Prediction> {
        let n = ids.len();
        assert!(n > 0 && n <= BATCH && used + n <= CTX);
        #[cfg(all(target_os = "none", feature = "qpu"))]
        self.proj.pipe.reset(last);
        self.proj.embed(file, ids, &mut self.x[..n * D]);
        for l in 0..LAYERS {
            #[cfg(all(target_os = "none", feature = "usb"))]
            if crate::usb::cancelled() {
                return None;
            }
            self.block(l, used, n, file);
            #[cfg(all(target_os = "none", feature = "qpu"))]
            if crate::accel::failed() {
                return None;
            }
            if (l + 1) % 6 == 0 {
                progress(l + 1);
            }
        }
        if !last {
            return None;
        }
        norm(
            file,
            &FRAMES[END],
            &self.x[(n - 1) * D..n * D],
            &mut self.z[..D],
        );
        self.proj
            .linear(file, &FRAMES[END + 1..], 1, &self.z[..D], &mut self.logits);
        let mut p = Prediction {
            best: 0,
            score: f32::NEG_INFINITY,
            second: 0,
            runner: f32::NEG_INFINITY,
        };
        for (id, &v) in self.logits.iter().enumerate() {
            if v > p.score {
                p.runner = p.score;
                p.second = p.best;
                p.score = v;
                p.best = id;
            } else if v > p.runner {
                p.runner = v;
                p.second = id;
            }
        }
        Some(p)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn exp_relative_error() {
        for i in -8000..=8000 {
            let x = i as f32 * 0.01;
            assert!((exp(x) / x.exp() - 1.0).abs() < 4e-7);
        }
    }
    #[test]
    fn last_position_and_restart() {
        // BSS on the board, heap in the host-side unit test.
        let mut cache = unsafe { Box::<Cache>::new_zeroed().assume_init() };
        let mut q = [0.0; D];
        let mut k = [0.0; KV];
        let mut v = [0.0; KV];
        for (h, row) in v.as_chunks_mut::<HEAD>().0.iter_mut().enumerate() {
            row.fill((h + 1) as f32);
        }
        let mut out = [0.0; D];
        cache.attend(CTX - 1, &mut q, &mut k, &v, &mut out);
        for (h, row) in out.as_chunks::<HEAD>().0.iter().enumerate() {
            assert!(row.iter().all(|&a| a == (h / 2 + 1) as f32 / CTX as f32));
        }
        v.fill(-2.0);
        cache.attend(0, &mut q, &mut k, &v, &mut out);
        assert_eq!(out, [-2.0; D]);
    }
    #[test]
    fn layout_is_complete() {
        assert_eq!(END + 1 + VOCAB / 4096, FRAMES.len());
        for l in 0..LAYERS {
            let b = EMB_FRAMES + l * PER_LAYER;
            let f = &FRAMES[b..b + PER_LAYER];
            assert_eq!(f[0].g, 0);
            assert_eq!(f[5].g, 0);
            assert_eq!(f[7].row + f[7].m, F);
            assert_eq!(f[9].row + f[9].m, F);
            assert_eq!(f[11].col + f[11].k, F);
            assert_eq!(f[10].k, f[11].col);
        }
    }
}
