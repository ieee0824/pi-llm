//! Fixed-shape Qwen2.5-Coder-0.5B-Instruct. The two KV heads serve
//! seven adjacent query heads each. KV is BF16, indexed by absolute time.
use crate::{
    accel::{floats, Matrix},
    sfm::u32at,
    BATCH, CTX, MODEL_LEN,
};
pub const D: usize = 896;
pub const F: usize = 4864;
pub const KV: usize = 128;
pub const VOCAB: usize = 151936;
const HEAD: usize = 64;
const REPEAT: usize = D / KV;
const LAYERS: usize = 24;
const QKV: usize = D + 2 * KV;
const _: () = assert!(
    MODEL_LEN
        == 64
            + 4 * (D + LAYERS * (2 * D + QKV))
            + (VOCAB * D + LAYERS * (D * QKV + D * D + 3 * D * F)) / 8 * 5
);
const ROPE: &[u8] = include_bytes!(concat!(env!("SARA_ASSETS"), "/rope.bin"));
const _: () = assert!(ROPE.len() == CTX * HEAD * 4);
include!("../activation.rs");
#[path = "sample.rs"]
pub(crate) mod sample;

type History = [[[u16; HEAD]; CTX]; KV / HEAD];
struct Cache {
    k: History,
    v: History,
}
struct Attn {
    scores: [[f32; CTX]; REPEAT],
}
pub struct Network {
    cache: [Cache; LAYERS],
    attn: Attn,
    x: [f32; D * BATCH],
    a: [f32; D * BATCH],
    tmp: [f32; D * BATCH],
    qkv: [f32; QKV * BATCH],
    gate: [f32; F * BATCH],
    up: [f32; F * BATCH],
    logits: [f32; VOCAB],
}
pub struct Prediction {
    pub best: usize,
    pub score: f32,
    pub second: usize,
    pub runner: f32,
}

fn vector<'a>(bytes: &mut &'a [u8], n: usize) -> &'a [f32] {
    let (v, tail) = bytes.split_at(n * 4);
    *bytes = tail;
    floats(v)
}
fn norm(src: &[f32], weight: &[f32], dst: &mut [f32]) {
    for (x, z) in src.chunks_exact(D).zip(dst.chunks_exact_mut(D)) {
        let s = x.iter().fold(0.0f64, |s, &x| s + (x as f64) * (x as f64));
        let inv = (1. / sqrt(s / D as f64 + 1e-6)) as f32;
        for j in 0..D {
            z[j] = x[j] * inv * weight[j]
        }
    }
}
fn rotate(qk: &mut [f32], pos: usize) {
    for i in 0..HEAD / 2 {
        let p = (pos * (HEAD / 2) + i) * 8;
        let c = f32::from_bits(u32at(ROPE, p));
        let s = f32::from_bits(u32at(ROPE, p + 4));
        for head in qk.as_chunks_mut::<HEAD>().0 {
            let (a, b) = (head[i], head[i + HEAD / 2]);
            head[i] = a * c - b * s;
            head[i + HEAD / 2] = a * s + b * c;
        }
    }
}

#[inline(always)]
fn bf(x: f32) -> u16 {
    let bits = x.to_bits();
    ((bits + 0x7fff + ((bits >> 16) & 1)) >> 16) as u16
}
#[inline(always)]
fn expand(x: u16) -> f32 {
    f32::from_bits((x as u32) << 16)
}
impl Attn {
    fn run(&mut self, cache: &mut Cache, pos: usize, z: &mut [f32], bias: &[f32], y: &mut [f32]) {
        for (v, &b) in z.iter_mut().zip(bias) {
            *v += b
        }
        rotate(&mut z[..D + KV], pos);
        let (q, kv) = z.split_at(D);
        for h in 0..KV / HEAD {
            let offset = h * HEAD;
            let keys = &mut cache.k[h];
            let values = &mut cache.v[h];
            for j in 0..HEAD {
                keys[pos][j] = bf(kv[offset + j]);
                values[pos][j] = bf(kv[KV + offset + j]);
            }
            let start = h * HEAD * REPEAT;
            let queries = q[start..start + HEAD * REPEAT].as_chunks::<HEAD>().0;
            let dest = y[start..start + HEAD * REPEAT].as_chunks_mut::<HEAD>().0;
            let mut peaks = [f32::NEG_INFINITY; REPEAT];
            for (t, k) in keys[..=pos].iter().enumerate() {
                if t % 128 == 0 {
                    crate::service()
                }
                let k = k.map(expand);
                for a in 0..REPEAT {
                    let src = &queries[a];
                    let mut p = [0f32; 4];
                    for j in (0..HEAD).step_by(4) {
                        for l in 0..4 {
                            p[l] += k[j + l] * src[j + l]
                        }
                    }
                    let score = ((p[0] + p[1]) + (p[2] + p[3])) * (1. / 8.);
                    self.scores[a][t] = score;
                    peaks[a] = peaks[a].max(score);
                }
            }
            for a in 0..REPEAT {
                let mut sum = 0.;
                for v in &mut self.scores[a][..=pos] {
                    *v = exp(*v - peaks[a]);
                    sum += *v
                }
                let inv = 1. / sum;
                for v in &mut self.scores[a][..=pos] {
                    *v *= inv
                }
                dest[a].fill(0.);
            }
            for (t, v) in values[..=pos].iter().enumerate() {
                if t % 128 == 0 {
                    crate::service()
                }
                let v = v.map(expand);
                for a in 0..REPEAT {
                    let p = self.scores[a][t];
                    for (r, &z) in dest[a].iter_mut().zip(&v) {
                        *r += p * z
                    }
                }
            }
        }
    }
}

pub(crate) fn activate(gate: &mut [f32], start: usize, len: usize) {
    assert!(len.is_multiple_of(4) && start + len <= F);
    for row in gate.chunks_exact_mut(F) {
        for p in row[start..start + len].as_chunks_mut::<4>().0 {
            activate_block(p)
        }
        crate::service();
    }
}

fn interrupted() -> bool {
    #[cfg(target_os = "none")]
    {
        crate::accel::failed() || crate::usb::cancelled()
    }
    #[cfg(not(target_os = "none"))]
    {
        false
    }
}

impl Network {
    pub fn advance(
        &mut self,
        file: &[u8],
        past: usize,
        ids: &[usize],
        last: bool,
        mut progress: impl FnMut(usize),
    ) -> Option<Prediction> {
        let n = ids.len();
        assert!(n > 0 && n <= BATCH && n + past <= CTX);
        let mut b = &file[64..];
        let embed = Matrix::read(&mut b, VOCAB, D);
        let final_norm = vector(&mut b, D);
        let x = &mut self.x[..n * D];
        let a = &mut self.a[..n * D];
        let tmp = &mut self.tmp[..n * D];
        let qkv = &mut self.qkv[..n * QKV];
        let gate = &mut self.gate[..n * F];
        let up = &mut self.up[..n * F];
        for (&id, row) in ids.iter().zip(x.chunks_exact_mut(D)) {
            embed.extract(id, row)
        }
        for l in 0..LAYERS {
            let pre = vector(&mut b, D);
            let post = vector(&mut b, D);
            let bias = vector(&mut b, QKV);
            norm(x, pre, a);
            Matrix::read(&mut b, QKV, D).apply(a, qkv);
            if interrupted() {
                return None;
            }
            for i in 0..n {
                self.attn.run(
                    &mut self.cache[l],
                    past + i,
                    &mut qkv[i * QKV..(i + 1) * QKV],
                    bias,
                    &mut a[i * D..(i + 1) * D],
                );
            }
            Matrix::read(&mut b, D, D).apply(a, tmp);
            for (v, &r) in x.iter_mut().zip(tmp.iter()) {
                *v += r
            }
            norm(x, post, a);
            let gate_matrix = Matrix::read(&mut b, F, D);
            let up_matrix = Matrix::read(&mut b, F, D);
            gate_matrix.gate_up(up_matrix, a, gate, up);
            if interrupted() {
                return None;
            }
            for (block, row) in gate.chunks_exact_mut(F).zip(up.chunks_exact(F)) {
                for (v, &r) in block.iter_mut().zip(row) {
                    *v *= r
                }
                crate::service();
            }
            Matrix::read(&mut b, D, F).apply(gate, tmp);
            if interrupted() {
                return None;
            }
            for (v, &r) in x.iter_mut().zip(tmp.iter()) {
                *v += r
            }
            if (l + 1) % 6 == 0 {
                progress(l + 1)
            }
        }
        assert!(b.is_empty());
        if !last {
            return None;
        }
        norm(&x[(n - 1) * D..], final_norm, &mut a[..D]);
        embed.apply(&a[..D], &mut self.logits);
        if interrupted() {
            return None;
        }
        // The final padded vocabulary rows have no token bytes.
        let mut p = Prediction {
            best: 0,
            score: f32::NEG_INFINITY,
            second: 0,
            runner: f32::NEG_INFINITY,
        };
        for (id, &v) in self.logits[..crate::text::PIECES].iter().enumerate() {
            if v > p.score {
                p.second = p.best;
                p.runner = p.score;
                p.best = id;
                p.score = v
            } else if v > p.runner {
                p.second = id;
                p.runner = v
            }
        }
        assert!(p.score.is_finite() && p.runner.is_finite());
        Some(p)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn split_activation() {
        let mut v = (0..F * BATCH)
            .map(|n| ((n % 293) as f32 - 140.) / 8.)
            .collect::<Vec<_>>();
        let mut split = v.clone();
        activate(&mut v, 0, F);
        activate(&mut split, 0, F / 2);
        activate(&mut split, F / 2, F / 2);
        assert_eq!(split, v);
    }

    #[test]
    fn last_position_and_restart() {
        // Make every score zero. The result at 4095 must average *all*
        // values for the correct KV head, including the newly written one.
        let mut cache = Box::<Cache>::new_uninit();
        let mut cache = unsafe {
            cache.as_mut_ptr().write_bytes(0, 1);
            cache.assume_init()
        };
        let mut attn = Attn {
            scores: [[0.; CTX]; REPEAT],
        };
        let mut z = [0f32; QKV];
        let mut dst = [0f32; D];
        let mut bias = [0f32; QKV];
        for h in 0..2 {
            let sign = if h == 0 { 1. } else { -1. };
            for i in 0..CTX - 1 {
                cache.v[h][i].fill(bf(sign));
            }
            bias[D + KV + h * HEAD..D + KV + (h + 1) * HEAD].fill(5. * sign);
        }
        attn.run(&mut cache, CTX - 1, &mut z, &bias, &mut dst);
        for (i, &v) in dst.iter().enumerate() {
            let sign = if i < D / 2 { 1. } else { -1. };
            assert_eq!(v, sign * (1. + 4. / CTX as f32));
        }
        z.fill(0.);
        attn.run(&mut cache, 0, &mut z, &bias, &mut dst);
        assert!(dst[..D / 2].iter().all(|&v| v == 5.));
        assert!(dst[D / 2..].iter().all(|&v| v == -5.));
    }
    #[test]
    fn rope_halves() {
        for t in [0, 1, 2048, 4095] {
            let mut z = [0.; HEAD];
            z[..32].fill(1.);
            rotate(&mut z, t);
            for j in 0..32 {
                let angle = t as f64 * 1e6f64.powf(-(j as f64) / 32.);
                assert!((z[j] - angle.cos() as f32).abs() < 1e-6);
                assert!((z[j + 32] - angle.sin() as f32).abs() < 1e-6);
            }
        }
    }
}
