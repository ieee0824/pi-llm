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
pub(crate) const ROPE: &[u8] = include_bytes!(concat!(env!("SARA_ASSETS"), "/rope.bin"));

const GROUPS: usize = KV / HEAD;
#[cfg(feature = "attn-2")]
const TIMES: usize = if cfg!(feature = "attn-4") { 4 } else { 2 };
#[cfg(feature = "value-2")]
const COLS: usize = if cfg!(feature = "value-4") { 4 } else { 2 };
#[cfg(feature = "value-2")]
const _: () = assert!(HEAD.is_multiple_of(COLS));
const _: () = assert!(D == 2 * KV);

// Each layout holds CTX * KV BF16s. Keep the time-major and head-major
// paths simple: each row of 80 components is contiguous in both cases.
#[cfg(not(any(feature = "kv-heads", feature = "kv-stripe")))]
type History = [[[u16; HEAD]; GROUPS]; CTX];
#[cfg(all(feature = "kv-heads", not(feature = "kv-stripe")))]
type History = [[[u16; HEAD]; CTX]; GROUPS];

#[cfg(not(feature = "kv-stripe"))]
#[inline]
fn history(data: &History, t: usize, h: usize) -> &[u16; HEAD] {
    #[cfg(not(feature = "kv-heads"))]
    {
        &data[t][h]
    }
    #[cfg(feature = "kv-heads")]
    {
        &data[h][t]
    }
}

#[cfg(not(feature = "kv-stripe"))]
#[inline]
fn append_at(data: &mut History, pos: usize, src: &[f32]) {
    for (h, row) in src.as_chunks::<HEAD>().0.iter().enumerate() {
        #[cfg(not(feature = "kv-heads"))]
        let dest = &mut data[pos][h];
        #[cfg(feature = "kv-heads")]
        let dest = &mut data[h][pos];
        for j in 0..HEAD {
            dest[j] = to_bf(row[j]);
        }
    }
}

// The four dot products consume the same column in consecutive rows.
// A partial group is always indexed by the absolute position. Never
// consult a stale lane beyond the last token of an edited prefix.
#[cfg(feature = "kv-stripe")]
type History = [[[[u16; TIMES]; HEAD]; GROUPS]; CTX / TIMES];
#[cfg(feature = "kv-stripe")]
struct Lane<'a>(&'a [[u16; TIMES]; HEAD], usize);
#[cfg(feature = "kv-stripe")]
impl core::ops::Index<usize> for Lane<'_> {
    type Output = u16;
    #[inline]
    fn index(&self, j: usize) -> &u16 {
        &self.0[j][self.1]
    }
}

#[cfg(feature = "kv-stripe")]
#[inline]
fn history(data: &History, t: usize, h: usize) -> Lane<'_> {
    Lane(&data[t / TIMES][h], t % TIMES)
}

#[cfg(feature = "kv-stripe")]
#[inline]
fn append_at(data: &mut History, pos: usize, src: &[f32]) {
    let tile = &mut data[pos / TIMES];
    for (dest, row) in tile.iter_mut().zip(src.as_chunks::<HEAD>().0) {
        for j in 0..HEAD {
            dest[j][pos % TIMES] = to_bf(row[j]);
        }
    }
}

struct Cache {
    keys: History,
    values: History,
}

#[cfg(any(feature = "kv-k8v7", all(feature = "kv-eval", not(feature = "usb"))))]
#[path = "kv_eval.rs"]
pub(crate) mod kv_eval;

#[cfg(feature = "kv-k8v7")]
type ActiveCache = kv_eval::DeviceLayer;
#[cfg(all(feature = "kv-eval", not(feature = "usb")))]
type ActiveCache = kv_eval::Layer<'static>;
#[cfg(all(
    not(feature = "kv-k8v7"),
    any(not(feature = "kv-eval"), feature = "usb")
))]
type ActiveCache = Cache;

pub struct Network {
    pub proj: Projector,
    cache: [ActiveCache; LAYERS],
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
#[inline(always)]
fn exp_parts(x: f32) -> (f32, f32) {
    let x = x.min(80.0);
    let n = (x * core::f32::consts::LOG2_E + if x < 0.0 { -0.5 } else { 0.5 }) as i32;
    let r = (x - n as f32 * 0.6933594) + n as f32 * 0.00021219444;
    (f32::from_bits(((127 + n) as u32) << 23), r)
}

fn exp(x: f32) -> f32 {
    if x < -80.0 {
        return 0.0;
    }
    let (scale, r) = exp_parts(x);
    let p = 1.0
        + r * (1.0
            + r * (0.5
                + r * (1.0 / 6.0
                    + r * (1.0 / 24.0 + r * (1.0 / 120.0 + r * (1.0 / 720.0 + r / 5040.0))))));
    scale * p
}

// Independent Horner chains. Keep the innermost division and all the
// rounding points of exp; multiplying by a reciprocal changes some bits.
#[cfg(any(feature = "gate-2", test))]
#[inline(always)]
fn activate_block<const W: usize>(dest: &mut [f32; W]) {
    let mut scales = [0.0f32; W];
    let mut r = [0.0f32; W];
    for j in 0..W {
        let x = -dest[j];
        if x < -80.0 {
            continue;
        }
        (scales[j], r[j]) = exp_parts(x);
    }
    let mut poly = r.map(|v| 1.0 / 720.0 + v / 5040.0);
    for c in [1.0 / 120.0, 1.0 / 24.0, 1.0 / 6.0, 0.5, 1.0, 1.0] {
        for j in 0..W {
            poly[j] = c + r[j] * poly[j];
        }
    }
    for j in 0..W {
        dest[j] /= 1.0 + scales[j] * poly[j];
    }
}

#[cfg(any(feature = "gate-split", test))]
fn activate(gate: &mut [f32]) {
    assert!(gate.len().is_multiple_of(4));
    for row in gate.chunks_mut(F) {
        for block in row.as_chunks_mut::<4>().0 {
            activate_block(block);
        }
        // Poll at least once per input position, even for a full batch.
        crate::service();
    }
}

#[cfg(any(feature = "gate-overlap", test))]
pub(crate) fn activate_once(work: &mut Option<&mut [f32]>) -> bool {
    if let Some(gate) = work.take() {
        activate(gate);
        true
    } else {
        false
    }
}

#[cfg(any(feature = "gate-split", test))]
fn multiply(gate: &mut [f32], up: &[f32]) {
    assert_eq!(gate.len(), up.len());
    for (a, b) in gate.iter_mut().zip(up) {
        *a *= *b;
    }
}

#[cfg(any(feature = "gate-2", test))]
fn gated<const W: usize>(gate: &mut [f32], up: &[f32]) {
    assert!(gate.len() == up.len() && gate.len().is_multiple_of(W));
    for (dest, src) in gate
        .as_chunks_mut::<W>()
        .0
        .iter_mut()
        .zip(up.as_chunks::<W>().0)
    {
        activate_block(dest);
        for j in 0..W {
            dest[j] *= src[j];
        }
    }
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
    fn attention(&mut self, used: usize, q: &mut [f32], k: &mut [f32], v: &[f32], z: &mut [f32]) {
        for i in 0..q.len() / D {
            let r = i * D..(i + 1) * D;
            let s = i * KV..(i + 1) * KV;
            self.attend(
                used + i,
                &mut q[r.clone()],
                &mut k[s.clone()],
                &v[s],
                &mut z[r],
            );
        }
    }

    fn attend(&mut self, pos: usize, q: &mut [f32], k: &mut [f32], v: &[f32], out: &mut [f32]) {
        rotate(q, pos);
        rotate(k, pos);
        append_at(&mut self.keys, pos, k);
        append_at(&mut self.values, pos, v);
        #[cfg(not(feature = "gqa"))]
        self.attend_one(pos, q, out);
        #[cfg(feature = "gqa")]
        self.attend_pair(pos, q, out);
    }

    // Keep the independent implementation as a reference in host tests.
    #[cfg(any(not(feature = "gqa"), test))]
    fn attend_one(&self, pos: usize, q: &[f32], out: &mut [f32]) {
        let mut scores = [0.0; CTX];
        let row = &mut scores[..=pos];
        for (h, query) in q.as_chunks::<HEAD>().0.iter().enumerate() {
            crate::service();
            let mut peak = f32::NEG_INFINITY;
            for (t, score) in row.iter_mut().enumerate() {
                let keys = history(&self.keys, t, h / 2);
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
                let value = history(&self.values, t, h / 2);
                for j in 0..HEAD {
                    dest[j] += coeff * from_bf(value[j]);
                }
            }
        }
    }
    // Two adjacent queries share a KV head. Keep both FP32 dot products in
    // their original order and normalize each row with its own f64 sum.
    #[cfg(feature = "gqa")]
    fn attend_pair(&self, pos: usize, q: &[f32], out: &mut [f32]) {
        const PAIR: usize = 2 * HEAD;
        let mut scores = [[0.0; CTX]; 2];
        let [a, b] = &mut scores;
        let (a, b) = (&mut a[..=pos], &mut b[..=pos]);
        for (h, queries) in q.as_chunks::<PAIR>().0.iter().enumerate() {
            crate::service();
            let (qa, qb) = queries.split_at(HEAD);
            let mut peak_a = f32::NEG_INFINITY;
            let mut peak_b = f32::NEG_INFINITY;
            #[cfg(feature = "attn-2")]
            let full = (pos + 1) / TIMES * TIMES;
            #[cfg(not(feature = "attn-2"))]
            let full = 0;
            // Interleave independent dot products, without reducing
            // columns out of order or changing the f32 round points.
            #[cfg(feature = "attn-2")]
            for t in (0..full).step_by(TIMES) {
                let keys: [_; TIMES] = core::array::from_fn(|i| history(&self.keys, t + i, h));
                let (mut da, mut db) = ([0.0f32; TIMES], [0.0f32; TIMES]);
                for j in 0..HEAD {
                    let (left, right) = (qa[j], qb[j]);
                    for i in 0..TIMES {
                        let k = from_bf(keys[i][j]);
                        da[i] += left * k;
                        db[i] += right * k;
                    }
                }
                for i in 0..TIMES {
                    a[t + i] = da[i] * 0.1118034;
                    b[t + i] = db[i] * 0.1118034;
                    peak_a = peak_a.max(a[t + i]);
                    peak_b = peak_b.max(b[t + i]);
                }
            }
            for t in full..=pos {
                let key = history(&self.keys, t, h);
                let (mut da, mut db) = (0.0f32, 0.0f32);
                for j in 0..HEAD {
                    let k = from_bf(key[j]);
                    da += qa[j] * k;
                    db += qb[j] * k;
                }
                a[t] = da * 0.1118034;
                b[t] = db * 0.1118034;
                peak_a = peak_a.max(a[t]);
                peak_b = peak_b.max(b[t]);
            }
            crate::service();
            let mut den_a = 0.0f64;
            let mut den_b = 0.0f64;
            for t in 0..=pos {
                a[t] = exp(a[t] - peak_a);
                b[t] = exp(b[t] - peak_b);
                den_a += f64::from(a[t]);
                den_b += f64::from(b[t]);
            }
            let dest = &mut out[h * PAIR..(h + 1) * PAIR];
            dest.fill(0.0);
            let (ya, yb) = dest.split_at_mut(HEAD);
            // Keep the output pair live while visiting adjacent times in
            // chronological order. Neither normalization nor KV storage changes.
            #[cfg(feature = "attn-2")]
            for t in (0..full).step_by(TIMES) {
                let values: [_; TIMES] = core::array::from_fn(|i| history(&self.values, t + i, h));
                let ca: [_; TIMES] = core::array::from_fn(|i| a[t + i] / den_a as f32);
                let cb: [_; TIMES] = core::array::from_fn(|i| b[t + i] / den_b as f32);
                #[cfg(feature = "value-2")]
                for (block, (xa, xb)) in ya
                    .as_chunks_mut::<COLS>()
                    .0
                    .iter_mut()
                    .zip(yb.as_chunks_mut::<COLS>().0)
                    .enumerate()
                {
                    // Independent output columns. Each individual sum visits
                    // the same values, in the same order, as the scalar path.
                    let (mut x, mut y) = (*xa, *xb);
                    for i in 0..TIMES {
                        for j in 0..COLS {
                            let v = from_bf(values[i][block * COLS + j]);
                            x[j] += ca[i] * v;
                            y[j] += cb[i] * v;
                        }
                    }
                    *xa = x;
                    *xb = y;
                }
                #[cfg(not(feature = "value-2"))]
                for j in 0..HEAD {
                    let (mut x, mut y) = (ya[j], yb[j]);
                    for i in 0..TIMES {
                        let v = from_bf(values[i][j]);
                        x += ca[i] * v;
                        y += cb[i] * v;
                    }
                    ya[j] = x;
                    yb[j] = y;
                }
            }
            for t in full..=pos {
                let ca = a[t] / den_a as f32;
                let cb = b[t] / den_b as f32;
                let value = history(&self.values, t, h);
                for j in 0..HEAD {
                    let v = from_bf(value[j]);
                    ya[j] += ca * v;
                    yb[j] += cb * v;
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
    #[inline]
    fn apply_up(
        p: &mut Projector,
        file: &[u8],
        frames: &[Frame],
        n: usize,
        z: &[f32],
        gate: &mut [f32],
        up: &mut [f32],
    ) {
        let (gate_frames, frames) = frames.split_at(2);
        #[cfg(any(not(feature = "input-groups"), feature = "gate-split"))]
        p.linear(file, gate_frames, n, z, gate);
        // During up_proj the QPU reads z, not the completed gate_proj.
        // The final multiply must wait for every output row of up_proj.
        #[cfg(all(target_os = "none", feature = "gate-split"))]
        if crate::accel::is_direct() {
            #[cfg(feature = "gate-overlap")]
            p.pipe.project(
                &mut p.dec,
                file,
                frames,
                n,
                z,
                up,
                Some(gate),
                #[cfg(feature = "input-reuse")]
                &mut crate::matmul::InputTiles::default(),
            );
            #[cfg(not(feature = "gate-overlap"))]
            p.linear(file, frames, n, z, up);
            if crate::accel::failed() || crate::usb::cancelled() {
                return;
            }
            let start = crate::accel::tick();
            #[cfg(not(feature = "gate-overlap"))]
            activate(gate);
            multiply(gate, up);
            crate::accel::gate_time(start);
            return;
        }
        #[cfg(any(not(feature = "input-groups"), feature = "gate-split"))]
        p.linear(file, frames, n, z, up);
        #[cfg(all(feature = "input-groups", not(feature = "gate-split")))]
        p.same_input(file, n, z, [(gate_frames, gate), (frames, up)]);
        #[cfg(all(target_os = "none", feature = "gate-clock"))]
        let start = crate::accel::tick();
        #[cfg(feature = "gate-4")]
        gated::<4>(gate, up);
        #[cfg(all(feature = "gate-2", not(feature = "gate-4")))]
        gated::<2>(gate, up);
        #[cfg(not(feature = "gate-2"))]
        for (a, &b) in gate.iter_mut().zip(up.iter()) {
            *a = (*a / (1.0 + exp(-*a))) * b;
        }
        #[cfg(all(target_os = "none", feature = "gate-clock"))]
        crate::accel::gate_time(start);
    }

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
        #[cfg(feature = "input-groups")]
        p.same_input(file, n, z, [(&f[1..2], q), (&f[2..3], k), (&f[3..4], v)]);
        #[cfg(not(feature = "input-groups"))]
        {
            p.linear(file, &f[1..2], n, z, q);
            p.linear(file, &f[2..3], n, z, k);
            p.linear(file, &f[3..4], n, z, v);
        }
        #[cfg(all(target_os = "none", feature = "attn-clock"))]
        let start = crate::accel::tick();
        self.cache[layer].attention(used, q, k, v, z);
        #[cfg(all(target_os = "none", feature = "attn-clock"))]
        crate::accel::attention_time(start);
        p.linear(file, &f[4..5], n, z, q);
        add(x, q);
        norm(file, &f[5], x, z);
        Self::apply_up(p, file, &f[6..10], n, z, gate, up);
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
    // Independent mirror of the per-layer dimensions in the ARM replay.
    // Use the actual SFM2 index (including the two different down columns).
    #[cfg(feature = "input-reuse")]
    #[test]
    fn input_tile_plan() {
        use crate::matmul::InputTiles;
        let grouped = cfg!(feature = "input-groups");
        let share_gate = grouped && !cfg!(feature = "gate-split");
        let (mut calls, mut hits) = (0, 0);
        for layer in 0..LAYERS {
            let first = EMB_FRAMES + layer * PER_LAYER;
            let f = &FRAMES[first..first + PER_LAYER];
            let mut stage = InputTiles::default();
            for i in [1, 2, 3, 4, 6, 7, 8, 9, 10, 11] {
                let frame = &f[i];
                let expected = match i {
                    10 => (0, 4096, D),
                    11 => (4096, 384, D),
                    1 | 4 => (0, D, D),
                    2 | 3 => (0, D, KV),
                    6 | 8 => (0, D, 4096),
                    _ => (0, D, 384),
                };
                assert_eq!((frame.col, frame.k, frame.m), expected);
                if matches!(i, 1 | 4 | 6 | 10)
                    || (!grouped && matches!(i, 2 | 3))
                    || (!share_gate && i == 8)
                {
                    stage = InputTiles::default();
                }
                let reused = stage.reuse(frame);
                let want =
                    matches!(i, 7 | 9) || (grouped && matches!(i, 2 | 3)) || (share_gate && i == 8);
                assert_eq!(reused, want, "layer {layer} tile {i}");
                hits += usize::from(reused);
                calls += 1;
            }
        }
        let mut stage = InputTiles::default();
        for (i, frame) in FRAMES[END + 1..].iter().enumerate() {
            assert_eq!(
                (frame.col, frame.k, frame.row, frame.m),
                (0, D, i * 4096, 4096)
            );
            let reused = stage.reuse(frame);
            assert_eq!(reused, i > 0);
            hits += usize::from(reused);
            calls += 1;
        }
        assert_eq!(calls, 265);
        assert_eq!(
            hits,
            72 + 48 * usize::from(grouped) + 24 * usize::from(share_gate)
        );
        println!("INPUT PLAN calls={calls} skipped={hits}");
    }

    #[test]
    fn exp_relative_error() {
        for i in -8000..=8000 {
            let x = i as f32 * 0.01;
            assert!((exp(x) / x.exp() - 1.0).abs() < 4e-7);
        }
    }
    #[test]
    fn parallel_gate_preserves_rounding() {
        let mut seed = 0x1832_1223_u32;
        let mut random = || {
            seed ^= seed << 13;
            seed ^= seed >> 17;
            seed ^= seed << 5;
            seed
        };
        let mut input = vec![
            0.0,
            -0.0,
            f32::MIN_POSITIVE,
            -f32::MIN_POSITIVE,
            80.0,
            -80.0,
            80.0f32.next_up(),
            80.0f32.next_down(),
            -80.0f32.next_up(),
            -80.0f32.next_down(),
            f32::MAX,
            f32::MIN,
            f32::from_bits(1),
            -f32::from_bits(1),
            0.5,
            -0.5,
        ];
        for _ in 0..65536 {
            let x = f32::from_bits(random());
            input.push(if x.is_finite() { x } else { 0.0 });
            input.push((random() as i32) as f32 * (15.0 / 2147483648.0));
        }
        let up: Vec<f32> = input
            .iter()
            .map(|_| (random() as i32) as f32 * (1.0 / 2147483648.0))
            .collect();
        let mut two = input.clone();
        let mut four = input.clone();
        gated::<2>(&mut two, &up);
        gated::<4>(&mut four, &up);
        let mut split = input.clone();
        let mut pending = Some(split.as_mut_slice());
        assert!(activate_once(&mut pending));
        assert!(!activate_once(&mut pending));
        multiply(&mut split, &up);
        for (i, &x) in input.iter().enumerate() {
            let want = ((x / (1.0 + exp(-x))) * up[i]).to_bits();
            assert_eq!(two[i].to_bits(), want, "pair at {i}, {x:?}");
            assert_eq!(four[i].to_bits(), want, "quad at {i}, {x:?}");
            assert_eq!(split[i].to_bits(), want, "split at {i}, {x:?}");
        }
    }
    #[test]
    fn every_history_element_round_trips() {
        let mut data = unsafe { Box::<History>::new_zeroed().assume_init() };
        let sample = |t: usize, i: usize| ((t * 179 + i * 127) % 8191) as f32 - 4095.0;
        for t in 0..CTX {
            let row: [f32; KV] = core::array::from_fn(|i| sample(t, i));
            append_at(&mut data, t, &row);
        }
        assert_eq!(core::mem::size_of::<History>(), 2 * CTX * KV);
        for t in 0..CTX {
            for h in 0..GROUPS {
                let row = history(&data, t, h);
                for j in 0..HEAD {
                    assert_eq!(row[j], to_bf(sample(t, h * HEAD + j)));
                }
            }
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
    #[cfg(feature = "gqa")]
    #[test]
    fn grouped_attention_preserves_both_queries() {
        let mut cache = unsafe { Box::<Cache>::new_zeroed().assume_init() };
        assert_eq!(core::mem::size_of::<Cache>(), 4 * CTX * KV);
        let mut seed = 0x5a17_311au32;
        let mut next = || {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            ((seed >> 16) as i16) as f32 / 8192.0
        };
        for t in 0..CTX {
            let k: [f32; KV] = core::array::from_fn(|_| next());
            let v: [f32; KV] = core::array::from_fn(|_| next());
            append_at(&mut cache.keys, t, &k);
            append_at(&mut cache.values, t, &v);
        }
        for pos in [
            0,
            1,
            2,
            3,
            4,
            5,
            6,
            7,
            15,
            16,
            31,
            63,
            64,
            127,
            255,
            513,
            CTX - 1,
            0,
        ] {
            let mut q: [f32; D] = core::array::from_fn(|_| next());
            let mut k: [f32; KV] = core::array::from_fn(|_| next());
            let v: [f32; KV] = core::array::from_fn(|_| next());
            let mut got = [f32::NAN; D];
            cache.attend(pos, &mut q, &mut k, &v, &mut got);
            let mut reference = [0.0; D];
            cache.attend_one(pos, &q, &mut reference);
            for j in 0..D {
                assert!(got[j].is_finite());
                assert_eq!(got[j].to_bits(), reference[j].to_bits(), "pos={pos} j={j}");
            }
        }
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
