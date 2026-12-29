//! Fixed-shape Qwen2.5-Coder. The Pi builds one 0.5B network. The NUC
//! compiles this module for each profile, with separate dimensions, RoPE and KV.
#[cfg(not(pillm_nuc))]
#[path = "shape.rs"]
mod shape;
#[cfg(pillm_nuc)]
use super::shape;
use crate::{
    accel::{floats, Matrix},
    sfm::u32at,
    BATCH, CTX,
};
pub use shape::{D, F, KV};
use shape::{HEAD, LAYERS, MODEL_LEN, ROPE};
pub const VOCAB: usize = 151936;
const REPEAT: usize = D / KV;
const QKV: usize = D + 2 * KV;
#[cfg(any(test, not(feature = "qwen-fast")))]
const ATTN_SCALE: f32 = match HEAD {
    64 => 1. / 8.,
    128 => core::f32::consts::FRAC_1_SQRT_2 / 8.,
    _ => panic!("unsupported attention width"),
};
// Six more Q heads can be computed while the last seven attend.
// The extra seventh head of group 0 is ready with the suffix.
const CUT: usize = 6 * HEAD;
const _: () = assert!(
    MODEL_LEN
        == 64
            + 4 * (D + LAYERS * (2 * D + QKV))
            + (VOCAB * D + LAYERS * (D * QKV + D * D + 3 * D * F)) / 8 * 5
);
const _: () = assert!(ROPE.len() == CTX * HEAD * 4);
include!("../activation.rs");
#[cfg(feature = "qwen-guard")]
pub(crate) fn guard_sqrt(v: f64) -> f32 {
    sqrt(v) as f32
}
#[cfg(feature = "qwen-penalty")]
#[path = "penalty.rs"]
pub(crate) mod penalty;
#[path = "sample.rs"]
pub(crate) mod sample;
#[cfg(all(feature = "qwen-penalty", feature = "qwen-depth3"))]
compile_error!("greedy penalties support at most two verified positions");
#[cfg(feature = "qwen-twin")]
#[path = "twin.rs"]
pub(crate) mod twin;

// Pi vector assembly assumes seven queries per 64-wide KV head.
#[cfg(any(feature = "qwen-fast", all(test, not(pillm_nuc))))]
#[path = "vector.rs"]
mod vector;

#[cfg(all(feature = "qwen-online", target_os = "none"))]
#[path = "online.rs"]
pub(crate) mod online;

type History = [[[u16; HEAD]; CTX]; KV / HEAD];
#[repr(C)]
struct Cache {
    k: History,
    v: History,
}
pub(crate) struct Attn {
    pub(crate) scores: [[f32; CTX]; REPEAT],
    #[cfg(pillm_nuc)]
    pub(crate) trial: crate::attention::State,
}
// The optional timer counts only work inside advance(), in microseconds.
// The hardware timer wraps at 2^32; individual intervals are much shorter.
#[derive(Default)]
pub struct Clock {
    #[cfg(all(feature = "qwen-clock", target_os = "none"))]
    start: u32,
    #[cfg(all(feature = "qwen-clock", target_os = "none"))]
    pub sums: [u64; 8],
}
impl Clock {
    #[inline(always)]
    fn mark(&mut self, _section: usize) {
        #[cfg(all(feature = "qwen-clock", target_os = "none"))]
        {
            let t = unsafe { core::ptr::read_volatile(0x2000_3004 as *const u32) };
            if _section < 8 {
                self.sums[_section] += t.wrapping_sub(self.start) as u64;
            }
            self.start = t;
        }
    }
}
pub struct Network {
    pub clock: Clock,
    #[cfg(feature = "qwen-hot")]
    pub(crate) index: crate::accel::hot::Index,
    cache: [Cache; LAYERS],
    attn: Attn,
    x: [f32; D * BATCH],
    a: [f32; D * BATCH],
    #[cfg(any(feature = "qwen-mid", feature = "qwen-mix"))]
    tap: [f32; 2 * D],
    tmp: [f32; D * BATCH],
    qkv: [f32; QKV * BATCH],
    gate: [f32; F * BATCH],
    up: [f32; F * BATCH],
    logits: [f32; VOCAB],
    #[cfg(all(target_os = "none", feature = "qwen-rank"))]
    pub(crate) reduce_head: bool,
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
    #[cfg(all(target_arch = "arm", feature = "qwen-sums"))]
    if src.len() == 2 * D {
        let (a, b) = src.split_at(D);
        let (u, v) = dst.split_at_mut(D);
        let [s, t] = vector::square_pair::<{ cfg!(feature = "qwen-accum") }>(a, b);
        vector::rescale(a, weight, u, (1. / sqrt(s / D as f64 + 1e-6)) as f32);
        vector::rescale(b, weight, v, (1. / sqrt(t / D as f64 + 1e-6)) as f32);
        return;
    }
    for (x, z) in src.chunks_exact(D).zip(dst.chunks_exact_mut(D)) {
        #[cfg(all(target_arch = "arm", feature = "qwen-fast"))]
        let s = vector::squares(x);
        #[cfg(not(all(target_arch = "arm", feature = "qwen-fast")))]
        let s = x.iter().fold(0.0f64, |s, &x| s + (x as f64) * (x as f64));
        let inv = (1. / sqrt(s / D as f64 + 1e-6)) as f32;
        #[cfg(all(target_arch = "arm", feature = "qwen-fast"))]
        vector::rescale(x, weight, z, inv);
        #[cfg(not(all(target_arch = "arm", feature = "qwen-fast")))]
        for j in 0..D {
            z[j] = x[j] * inv * weight[j]
        }
    }
}
#[cfg(all(target_os = "none", feature = "qwen-short"))]
pub(crate) use vector::sum_three;

pub(crate) fn combine<const MUL: bool>(dst: &mut [f32], src: &[f32]) {
    #[cfg(all(target_arch = "arm", feature = "qwen-fast"))]
    vector::combine::<MUL>(dst, src);
    #[cfg(not(all(target_arch = "arm", feature = "qwen-fast")))]
    for (v, &r) in dst.iter_mut().zip(src) {
        if MUL {
            *v *= r
        } else {
            *v += r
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
        Self::prepare(z, bias, pos, D + KV);
        for h in 0..KV / HEAD {
            self.group(cache, pos, z, h, y)
        }
    }

    fn prepare(z: &mut [f32], bias: &[f32], pos: usize, qk: usize) {
        for (v, &b) in z.iter_mut().zip(bias) {
            *v += b
        }
        rotate(&mut z[..qk], pos);
    }

    // z contains the suffix ending in K and V, so absolute head offsets
    // in Q need adjustment when the leading six query heads are in flight.
    fn group(&mut self, cache: &mut Cache, pos: usize, z: &[f32], h: usize, y: &mut [f32]) {
        let cut = QKV - z.len();
        let (q, kv) = z.split_at(D - cut);
        let offset = h * HEAD;
        let keys = &mut cache.k[h];
        let values = &mut cache.v[h];
        for j in 0..HEAD {
            keys[pos][j] = bf(kv[offset + j]);
            values[pos][j] = bf(kv[KV + offset + j]);
        }
        let start = h * HEAD * REPEAT;
        let queries = q[start - cut..start - cut + HEAD * REPEAT]
            .as_chunks::<HEAD>()
            .0;
        let dest = y[start..start + HEAD * REPEAT].as_chunks_mut::<HEAD>().0;
        #[cfg(feature = "qwen-fast")]
        vector::mix(
            &keys[..=pos],
            &values[..=pos],
            queries,
            dest,
            &mut self.scores,
        );
        #[cfg(all(not(feature = "qwen-fast"), not(pillm_nuc)))]
        self.scalar(&keys[..=pos], &values[..=pos], queries, dest);
        #[cfg(pillm_nuc)]
        self.cpu_group(&keys[..=pos], &values[..=pos], queries, dest);
    }

    #[cfg(pillm_nuc)]
    pub(crate) fn cpu_group(
        &mut self,
        keys: &[[u16; HEAD]],
        values: &[[u16; HEAD]],
        queries: &[[f32; HEAD]],
        dest: &mut [[f32; HEAD]],
    ) {
        if !self.trial.enabled() {
            return self.scalar(keys, values, queries, dest);
        }
        self.trial
            .apply(keys, values, queries, dest, &mut self.scores);
        if self.trial.checking() && !self.trial.failed {
            let mut expected = [[0.; HEAD]; REPEAT];
            self.scalar(keys, values, queries, &mut expected);
            self.trial.compare(dest, &expected);
        }
    }
    #[cfg(any(test, not(feature = "qwen-fast")))]
    fn scalar(
        &mut self,
        keys: &[[u16; HEAD]],
        values: &[[u16; HEAD]],
        queries: &[[f32; HEAD]],
        dest: &mut [[f32; HEAD]],
    ) {
        let pos = keys.len() - 1;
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
                let score = ((p[0] + p[1]) + (p[2] + p[3])) * ATTN_SCALE;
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

pub(crate) fn activate(gate: &mut [f32], start: usize, len: usize) {
    assert!(len.is_multiple_of(4) && start + len <= F);
    for row in gate.chunks_exact_mut(F) {
        activate_slice(&mut row[start..start + len]);
        crate::service();
    }
}

#[cfg(all(target_os = "none", feature = "qwen-vgate"))]
pub(crate) fn check_gate() -> bool {
    vector::check_gate()
}

#[cfg(all(
    target_os = "none",
    feature = "qwen-gate-run",
    feature = "qwen-stage-ff"
))]
pub(crate) fn activate_from(src: &[f32], dst: &mut [f32]) -> bool {
    vector::gate_run::process(Some(src), dst)
}

pub(crate) fn activate_slice(slice: &mut [f32]) {
    #[cfg(all(target_arch = "arm", feature = "qwen-gate-run"))]
    if slice.len() % 8 == 0 {
        assert!(vector::gate_run::process(None, slice));
        return;
    }
    #[cfg(all(
        feature = "qwen-fast",
        not(all(target_arch = "arm", feature = "qwen-gate-run"))
    ))]
    if slice.len() % 8 == 0 {
        for p in slice.as_chunks_mut::<8>().0 {
            vector::gate8(p);
        }
        return;
    }
    for p in slice.as_chunks_mut::<4>().0 {
        activate_block(p)
    }
}

pub(crate) fn interrupted() -> bool {
    #[cfg(target_os = "none")]
    {
        crate::accel::failed() || crate::usb::cancelled()
    }
    #[cfg(not(target_os = "none"))]
    {
        false
    }
}

impl Prediction {
    #[cfg(any(test, not(feature = "qwen-fast")))]
    pub(crate) fn reference(scores: &[f32]) -> Self {
        let mut p = Prediction {
            best: 0,
            score: f32::NEG_INFINITY,
            second: 0,
            runner: f32::NEG_INFINITY,
        };
        for (id, &v) in scores.iter().enumerate() {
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

        p
    }

    // The caller visits tiles in vocabulary order and candidates within
    // each tile in decreasing score, breaking ties by increasing token id.
    #[cfg(any(test, feature = "qwen-fast"))]
    pub(crate) fn insert(&mut self, id: usize, v: f32) {
        if v > self.score {
            self.second = self.best;
            self.runner = self.score;
            self.best = id;
            self.score = v;
        } else if v > self.runner {
            self.second = id;
            self.runner = v;
        }
    }
    // Compare normal finite scores as signed integers. Negatives are
    // reversed. Both signs of zero compare equal, ties keep the first id.
    #[cfg(any(test, feature = "qwen-fast"))]
    pub(crate) fn ranked(scores: &[f32]) -> Self {
        let mut best = 0;
        let mut second = 0;
        let mut high = i32::MIN;
        let mut next = i32::MIN;
        for (id, &v) in scores.iter().enumerate() {
            let bits = v.to_bits() as i32;
            let order = if bits < 0 {
                i32::MIN.wrapping_sub(bits)
            } else {
                bits
            };
            if order > next {
                if order > high {
                    second = best;
                    next = high;
                    high = order;
                    best = id;
                } else {
                    next = order;
                    second = id;
                }
            }
        }
        Self {
            best,
            second,
            score: scores[best],
            runner: scores[second],
        }
    }
}

impl Network {
    // Only at boot (no prefix yet) or immediately before handing control
    // to the next kernel. Any previous KV prefix must be invalidated first.
    #[cfg(feature = "qwen-fast")]
    pub(crate) fn reorder_model(&mut self, file: &mut [u8], reverse: bool) {
        use crate::sfm::stripe::Scratch;
        use core::mem::{align_of, size_of};
        type Storage = [Cache; LAYERS];
        const _: () = assert!(size_of::<Storage>() == LAYERS * 2 * KV * CTX * 2);
        const _: () = assert!(
            size_of::<Storage>() >= size_of::<Scratch>()
                && align_of::<Storage>() >= align_of::<Scratch>()
        );
        // SAFETY: Cache consists solely of contiguous initialized u16s,
        // Scratch solely of byte arrays. All bit patterns are valid for
        // both; the exclusive borrow ends before the next cache access.
        let scratch = unsafe { &mut *core::ptr::addr_of_mut!(self.cache).cast::<Scratch>() };
        scratch.convert(file, reverse);
        #[cfg(feature = "qwen-hot")]
        if !reverse {
            self.index.prepare(file);
        }
    }

    #[cfg(all(test, feature = "qwen-fast"))]
    pub(crate) fn poison_cache(&mut self) {
        for layer in &mut self.cache {
            layer.k.as_flattened_mut().as_flattened_mut().fill(0xa5a5);
            layer.v.as_flattened_mut().as_flattened_mut().fill(0xa5a5);
        }
    }

    #[cfg(not(target_os = "uefi"))]
    pub fn advance(
        &mut self,
        file: &[u8],
        past: usize,
        ids: &[usize],
        last: bool,
        progress: impl FnMut(usize),
    ) -> Option<Prediction> {
        self.advance_with(file, past, ids, last, progress, Matrix::read)
    }

    // A different storage layout can share the tokenizer, KV and all
    // network logic. The Pi's normal entry point above uses its own reader.
    pub(crate) fn advance_with<'file>(
        &mut self,
        file: &'file [u8],
        past: usize,
        ids: &[usize],
        last: bool,
        mut progress: impl FnMut(usize),
        matrix: impl Fn(&mut &'file [u8], usize, usize) -> Matrix<'file>,
        #[cfg(target_os = "uefi")] gate_check: &mut crate::GateCheck<'_>,
    ) -> Option<Prediction> {
        self.clock.mark(8);
        let n = ids.len();
        assert!(n > 0 && n <= BATCH && n + past <= CTX);
        let mut b = &file[64..];
        let embed = matrix(&mut b, VOCAB, D);
        let final_norm = vector(&mut b, D);
        let x = &mut self.x[..n * D];
        let a = &mut self.a[..n * D];
        let tmp = &mut self.tmp[..n * D];
        let qkv = &mut self.qkv[..n * QKV];
        let gate = &mut self.gate[..n * F];
        for (&id, row) in ids.iter().zip(x.chunks_exact_mut(D)) {
            embed.extract(id, row)
        }
        #[cfg(all(feature = "qwen-angles", target_os = "none"))]
        let rotations = online::rotations(past, n);
        for l in 0..LAYERS {
            let pre = vector(&mut b, D);
            let post = vector(&mut b, D);
            let bias = vector(&mut b, QKV);
            norm(x, pre, a);
            #[cfg(any(feature = "qwen-mid", feature = "qwen-mix"))]
            if last || n == 2 {
                // On the final prompt chunk only its last state is needed.
                // Both states from a speculative pair are provisional here.
                let begin = if last { (n - 1) * D } else { 0 };
                let rows = &a[begin..];
                #[cfg(feature = "qwen-mid")]
                if l == 12 {
                    self.tap[..rows.len()].copy_from_slice(rows);
                }
                #[cfg(feature = "qwen-mix")]
                if let Some(lane) = [5, 12, 20].iter().position(|&idx| idx == l) {
                    for (i, src) in rows.chunks_exact(D).enumerate() {
                        for j in (lane..D).step_by(3) {
                            self.tap[i * D + j] = src[j];
                        }
                    }
                }
            }
            self.clock.mark(0);
            let project = matrix(&mut b, QKV, D);
            #[cfg(all(target_os = "none", feature = "qwen-fast"))]
            let overlap = !(cfg!(feature = "qwen-online") && (n <= 2 || crate::accel::three(n)))
                && project.split_qkv(a, qkv, CUT, |suffix| {
                    Attn::prepare(suffix, &bias[CUT..], past, D + KV - CUT);
                    self.attn.group(&mut self.cache[l], past, suffix, 1, tmp);
                });
            #[cfg(not(all(target_os = "none", feature = "qwen-fast")))]
            let overlap = false;
            if !overlap {
                project.apply(a, qkv);
                #[cfg(all(pillm_nuc, target_os = "uefi"))]
                if project.aux_failed() {
                    return None;
                }
            }
            self.clock.mark(1);
            if interrupted() {
                return None;
            }
            #[cfg(all(feature = "qwen-online", target_os = "none"))]
            let gpu_attn = if n <= 2 && crate::accel::active() {
                #[cfg(feature = "qwen-direct-o")]
                let pack_pair = n == 2;
                online::run(
                    &mut self.cache[l],
                    past,
                    qkv,
                    bias,
                    tmp,
                    #[cfg(feature = "qwen-angles")]
                    &rotations[..n],
                    #[cfg(feature = "qwen-direct-o")]
                    pack_pair,
                )?;
                true
            } else if crate::accel::three(n) {
                // Prefix pair cannot see the extra row. Append it only
                // after the pair has completed causal attention.
                online::run(
                    &mut self.cache[l],
                    past,
                    &mut qkv[..2 * QKV],
                    bias,
                    &mut tmp[..2 * D],
                    #[cfg(feature = "qwen-angles")]
                    &rotations[..2],
                    #[cfg(feature = "qwen-direct-o")]
                    false,
                )?;
                online::run(
                    &mut self.cache[l],
                    past + 2,
                    &mut qkv[2 * QKV..],
                    bias,
                    &mut tmp[2 * D..],
                    #[cfg(feature = "qwen-angles")]
                    &rotations[2..],
                    #[cfg(feature = "qwen-direct-o")]
                    false,
                )?;
                true
            } else {
                false
            };
            #[cfg(not(all(feature = "qwen-online", target_os = "none")))]
            let gpu_attn = false;
            #[cfg(all(pillm_nuc, target_os = "uefi"))]
            let workers = project.attention_workers();
            #[cfg(all(pillm_nuc, target_os = "uefi"))]
            let gqa_start = workers.and_then(|w| w.aux_start());
            #[cfg(all(pillm_nuc, target_os = "uefi"))]
            let handled = if let Some(w) = workers.filter(|w| w.aux.gqa().is_some()) {
                let cache = &mut self.cache[l];
                for (i, row) in qkv.chunks_exact_mut(QKV).enumerate() {
                    Attn::prepare(row, bias, past + i, D + KV);
                }
                if !self.attn.trial.pair(
                    w,
                    past,
                    qkv,
                    &mut cache.k,
                    &mut cache.v,
                    tmp,
                    &mut self.attn.scores,
                    &mut self.up,
                    bf,
                ) {
                    return None;
                }
                // Check only after both groups have joined. Reuse the
                // scalar implementation without writing speculative KV.
                if self.attn.trial.checking() {
                    for (i, row) in qkv.chunks_exact(QKV).enumerate() {
                        for h in 0..KV / HEAD {
                            let a = h * HEAD * REPEAT;
                            let queries = row[a..a + HEAD * REPEAT].as_chunks::<HEAD>().0;
                            let mut expected = [[0.; HEAD]; REPEAT];
                            self.attn.scalar(
                                &cache.k[h][..=past + i],
                                &cache.v[h][..=past + i],
                                queries,
                                &mut expected,
                            );
                            let dest = &tmp[i * D + a..][..HEAD * REPEAT];
                            self.attn.trial.compare(dest.as_chunks::<HEAD>().0, &expected);
                            if self.attn.trial.failed {
                                return None;
                            }
                        }
                    }
                }
                true
            } else {
                gpu_attn
            };
            #[cfg(not(all(pillm_nuc, target_os = "uefi")))]
            let handled = gpu_attn;
            if overlap {
                Attn::prepare(&mut qkv[..CUT], &bias[..CUT], past, CUT);
                self.attn.group(&mut self.cache[l], past, qkv, 0, tmp);
            } else if !handled {
                for i in 0..n {
                    self.attn.run(
                        &mut self.cache[l],
                        past + i,
                        &mut qkv[i * QKV..(i + 1) * QKV],
                        bias,
                        &mut tmp[i * D..(i + 1) * D],
                    );
                }
            }
            #[cfg(pillm_nuc)]
            if self.attn.trial.failed {
                return None;
            }
            #[cfg(all(pillm_nuc, target_os = "uefi"))]
            if let Some(w) = workers {
                w.gqa_end(gqa_start);
            }
            self.clock.mark(2);
            let output = matrix(&mut b, D, D);
            #[cfg(all(target_os = "none", feature = "qwen-direct-o"))]
            let direct = gpu_attn && n == 2;
            #[cfg(not(all(target_os = "none", feature = "qwen-direct-o")))]
            let direct = false;
            #[cfg(all(target_os = "none", feature = "qwen-add-o"))]
            let added = direct || output.add_projection(tmp, x, false);
            #[cfg(not(all(target_os = "none", feature = "qwen-add-o")))]
            let added = false;
            #[cfg(all(target_os = "none", feature = "qwen-direct-o"))]
            if direct {
                output.direct_o(tmp, if added { x } else { a });
                if interrupted() {
                    return None;
                }
            }
            if !added && !direct {
                output.apply(tmp, a);
                #[cfg(all(pillm_nuc, target_os = "uefi"))]
                if output.aux_failed() {
                    return None;
                }
            }
            self.clock.mark(3);
            if !added {
                combine::<false>(x, a);
            }
            norm(x, post, a);
            let gate_matrix = matrix(&mut b, F, D);
            let up_matrix = matrix(&mut b, F, D);
            self.clock.mark(0);
            let up = &mut self.up[..n * F];
            let fused = gate_matrix.gate_up(
                up_matrix,
                a,
                gate,
                up,
                #[cfg(target_os = "uefi")]
                gate_check,
            );
            #[cfg(target_os = "uefi")]
            if gate_check.result.is_err() {
                return None;
            }
            self.clock.mark(4);
            if interrupted() {
                return None;
            }
            if !fused {
                for (block, row) in gate.chunks_exact_mut(F).zip(up.chunks_exact(F)) {
                    combine::<true>(block, row);
                    crate::service();
                }
            }
            self.clock.mark(0);
            let down = matrix(&mut b, D, F);
            #[cfg(all(target_os = "none", feature = "qwen-add-down"))]
            let added = down.add_projection(gate, x, fused);
            #[cfg(not(all(target_os = "none", feature = "qwen-add-down")))]
            let added = false;
            if !added {
                #[cfg(all(target_os = "none", feature = "qwen-feed"))]
                down.after_gate(gate, tmp, fused);
                #[cfg(not(all(target_os = "none", feature = "qwen-feed")))]
                down.apply(gate, tmp);
                #[cfg(all(pillm_nuc, target_os = "uefi"))]
                if down.aux_failed() {
                    return None;
                }
            }
            self.clock.mark(5);
            if interrupted() {
                return None;
            }
            if !added {
                combine::<false>(x, tmp);
            }
            if (l + 1) % 6 == 0 {
                progress(l + 1)
            }
        }
        assert!(b.is_empty());
        if !last {
            return None;
        }
        self.predict(embed, final_norm, n - 1)
    }

    #[cfg(pillm_nuc)]
    pub(crate) fn attention(&mut self) -> &mut crate::attention::State {
        &mut self.attn.trial
    }

    // CPU inference can share one visit to the complete vocabulary between
    // two positions. A rejected second row must never become the next input.
    #[cfg(pillm_nuc)]
    pub(crate) fn head_row(&self, row: usize) -> &[f32] {
        &self.a[row * D..][..D]
    }

    #[cfg(pillm_nuc)]
    pub(crate) fn score_rows(&mut self, embed: Matrix<'_>, final_norm: &[f32], scores: &mut [f32]) {
        let n = scores.len() / VOCAB;
        assert!(n > 0 && n <= BATCH && scores.len() == n * VOCAB);
        norm(&self.x[..n * D], final_norm, &mut self.a[..n * D]);
        embed.apply(&self.a[..n * D], scores);
    }

    #[cfg(not(target_os = "none"))]
    pub(crate) fn head_input(&self) -> &[f32] {
        &self.a[..D]
    }

    #[cfg(not(target_os = "none"))]
    pub(crate) fn accept_second(&mut self) {
        self.a.copy_within(D..2 * D, 0);
    }

    #[cfg(not(target_os = "none"))]
    pub(crate) fn score_pair(&mut self, embed: Matrix<'_>, final_norm: &[f32], scores: &mut [f32]) {
        norm(&self.x[..2 * D], final_norm, &mut self.a[..2 * D]);
        embed.apply(&self.a[..2 * D], scores);
    }

    pub(crate) fn predict(
        &mut self,
        embed: Matrix<'_>,
        final_norm: &[f32],
        row: usize,
    ) -> Option<Prediction> {
        let a = &mut self.a[..D];
        norm(&self.x[row * D..][..D], final_norm, a);
        self.clock.mark(0);
        #[cfg(all(target_os = "none", feature = "qwen-fast"))]
        let merged = {
            #[cfg(feature = "qwen-hot")]
            let early = self.index.query(embed, a, &mut self.logits);
            #[cfg(not(feature = "qwen-hot"))]
            let early = None;
            early.or_else(|| {
                if interrupted() {
                    return None;
                }
                #[cfg(feature = "qwen-rank")]
                if self.reduce_head {
                    return embed.greedy_head(a, &mut self.logits);
                }
                embed.head(a, &mut self.logits)
            })
        };
        #[cfg(not(all(target_os = "none", feature = "qwen-fast")))]
        let merged: Option<Prediction> = None;
        if merged.is_none() && !interrupted() {
            embed.apply(&a[..D], &mut self.logits);
            #[cfg(all(pillm_nuc, target_os = "uefi"))]
            if embed.aux_failed() {
                return None;
            }
            #[cfg(feature = "qwen-penalty")]
            self.index.penalty[0].dense(0, &mut self.logits[..crate::text::PIECES]);
        }
        self.clock.mark(6);
        if interrupted() {
            return None;
        }
        // The final padded vocabulary rows have no token bytes.
        let scores = &self.logits[..crate::text::PIECES];
        #[cfg(not(feature = "qwen-fast"))]
        let p = Prediction::reference(scores);
        #[cfg(feature = "qwen-fast")]
        let p = merged.unwrap_or_else(|| Prediction::ranked(scores));
        assert!(p.score.is_finite() && p.runner.is_finite());
        self.clock.mark(7);
        Some(p)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn top_two_keeps_strict_order() {
        let mut v = vec![-f32::MAX, -1., -0., 0., -0., 1.2, 1.2, f32::MAX, f32::MAX];
        v.extend(
            (0u32..2048)
                .map(|i| f32::from_bits(i.wrapping_mul(0x9e3779b9)))
                .filter(|x| x.is_finite()),
        );
        for s in v.windows(5) {
            let a = Prediction::reference(s);
            let b = Prediction::ranked(s);
            assert_eq!((a.best, a.second), (b.best, b.second));
            let mut tiles = Prediction::ranked(&s[..2]);
            let last = Prediction::ranked(&s[2..]);
            tiles.insert(last.best + 2, last.score);
            tiles.insert(last.second + 2, last.runner);
            assert_eq!((a.best, a.second), (tiles.best, tiles.second));
        }
    }

    #[test]
    fn split_attention_matches_full_rows() {
        fn empty_cache() -> Box<Cache> {
            let mut c = Box::<Cache>::new_uninit();
            // Zero bits are valid for all BF16 cells.
            unsafe {
                c.as_mut_ptr().write_bytes(0, 1);
                c.assume_init()
            }
        }
        let mut a = empty_cache();
        let mut b = empty_cache();
        let mut attn = Attn {
            scores: [[0.; CTX]; REPEAT],
            #[cfg(pillm_nuc)]
            trial: Default::default(),
        };
        let bias: [f32; QKV] = core::array::from_fn(|i| (i % 101) as f32 / 32. - 1.);
        for t in 0..19 {
            let mut z: [f32; QKV] =
                core::array::from_fn(|i| ((i * 73 + t * 257) % 641) as f32 / 128. - 2.);
            let mut parts = z;
            let mut y = [0f32; D];
            let mut out = y;
            attn.run(&mut a, t, &mut z, &bias, &mut y);
            Attn::prepare(&mut parts[CUT..], &bias[CUT..], t, D + KV - CUT);
            attn.group(&mut b, t, &parts[CUT..], 1, &mut out);
            Attn::prepare(&mut parts[..CUT], &bias[..CUT], t, CUT);
            attn.group(&mut b, t, &parts, 0, &mut out);
            assert_eq!(z, parts);
            assert_eq!(y.map(f32::to_bits), out.map(f32::to_bits));
            for h in 0..2 {
                assert_eq!(a.k[h][t], b.k[h][t]);
                assert_eq!(a.v[h][t], b.v[h][t]);
            }
        }
    }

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
            #[cfg(pillm_nuc)]
            trial: Default::default(),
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
            z[..HEAD / 2].fill(1.);
            rotate(&mut z, t);
            for j in 0..HEAD / 2 {
                let angle = t as f64 * 1e6f64.powf(-(j as f64) / (HEAD / 2) as f64);
                assert!((z[j] - angle.cos() as f32).abs() < 1e-6);
                assert!((z[j + HEAD / 2] - angle.sin() as f32).abs() < 1e-6);
            }
        }
    }
}
