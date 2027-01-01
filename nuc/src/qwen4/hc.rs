//! Single-sequence Qwen4-35B-A3B residual mixer and lexical embedding.
//! The four streams are consecutive in memory, each with D features.

use super::{math, parallel::Lane, Result, Weights, D, LAYERS, MAX_CTX, VOCAB};
use alloc::{vec, vec::Vec};

const C: usize = 4;
const WIDE: usize = C * D;
const RANK: usize = 256;
const SCALE: f32 = 1.0 / C as f32;

// ggml-org/Qwen4-35B-A3B-GGUF @ 3491e7cd686ae33d406931faf76db98fc6cb9c06,
// Q4_K_M part 1 (SHA256 3541f3a49fa532033534566924d059f408365636fb0bb7e43743e3a1868e972c).
// qwen4exp.ple.* values are already zero-based. The head pairs below are
// (head_offsets[h], head_vocab_sizes[h]), excluding the final alignment padding.
const PLE: usize = 1;
const EOS: u32 = 248_044;
const ROW: usize = 128;
const HEADS: usize = 16;
const DILATION: usize = 3;
const TAPS: usize = 4;
const HISTORY: usize = (TAPS - 1) * DILATION;
const MULT: [u64; 3] = [23_703_573_157_769, 20_109_073_645_365, 8_052_911_324_071];
const TABLE: [(u64, u64); HEADS] = [
    (0, 10_000_019),
    (10_000_019, 10_000_079),
    (20_000_098, 10_000_103),
    (30_000_201, 10_000_121),
    (40_000_322, 10_000_139),
    (50_000_461, 10_000_141),
    (60_000_602, 10_000_169),
    (70_000_771, 10_000_189),
    (80_000_960, 10_000_223),
    (90_001_183, 10_000_229),
    (100_001_412, 10_000_247),
    (110_001_659, 10_000_253),
    (120_001_912, 10_000_261),
    (130_002_173, 10_000_271),
    (140_002_444, 10_000_303),
    (150_002_747, 10_000_339),
];
const _: () = assert!(HEADS * ROW == D && LAYERS == 40);

fn rows(piece: u32, prev: [u32; 2]) -> [usize; HEADS] {
    let pair = u64::from(piece).wrapping_mul(MULT[0]) ^ u64::from(prev[0]).wrapping_mul(MULT[1]);
    let triple = pair ^ u64::from(prev[1]).wrapping_mul(MULT[2]);
    core::array::from_fn(|h| {
        let (base, size) = TABLE[h];
        let id = if h < HEADS / 2 { pair } else { triple };
        (base + id % size) as usize
    })
}

fn grouped_rms(
    w: &impl Weights,
    layer: usize,
    name: &str,
    z: &mut [f32],
    gamma: &mut [f32],
) -> Result<()> {
    // The GGUF already includes the +1 in the normalization weights.
    w.read(layer, name, 0, gamma)?;
    for (stream, scale) in z.chunks_exact_mut(D).zip(gamma.chunks_exact(D)) {
        math::rms(stream, scale);
    }
    Ok(())
}

fn ple_gate(s: f32) -> f32 {
    // ggml_sgn(±0) is 0. Rust signum() would turn it into ±1.
    if s == 0.0 {
        return 0.5;
    }
    let mag = s.abs();
    math::sigmoid(math::sqrt(if mag < 1e-6 { 1e-6 } else { mag }).copysign(s))
}

// Split only the feature dimension. Each output has its original four
// successive FMAs, even when the sigmoid inputs are processed in batches.
fn mix_columns(
    norm: &[f32],
    proj: &[f32],
    first: usize,
    out: &mut [f32],
    vector: Option<&Lane>,
) -> Result<()> {
    const BATCH: usize = 256;
    let end = first + out.len();
    out.fill(0.0);
    for (z, logits) in norm.chunks_exact(D).zip(proj.chunks_exact(D)) {
        let z = &z[first..end];
        let logits = &logits[first..end];
        if let Some(lane) = vector {
            let mut buf = [0.0; BATCH];
            for ((dst, values), gates) in out
                .chunks_mut(BATCH)
                .zip(z.chunks(BATCH))
                .zip(logits.chunks(BATCH))
            {
                let tmp = &mut buf[..gates.len()];
                tmp.copy_from_slice(gates);
                math::sigmoid_batch(lane, tmp)?;
                for ((v, &x), &g) in dst.iter_mut().zip(values).zip(tmp.iter()) {
                    *v = math::fma(x, g, *v);
                }
            }
        } else {
            for ((dst, &v), &g) in out.iter_mut().zip(z).zip(logits) {
                *dst = math::fma(v, math::sigmoid(g), *dst);
            }
        }
    }
    for v in out {
        *v *= SCALE;
    }
    Ok(())
}

pub(super) struct Hc {
    next_pos: usize,
    prev: [u32; 2], // nearest first, padded with EOS
    history: Vec<f32>,
    // Heap scratch is allocated once. The same two wide vectors hold
    // HC inputs/logits, PLE queries/keys, then normalized/raw gated values.
    norm: Vec<f32>,
    proj: Vec<f32>,
    scratch: Vec<f32>,
    low: Vec<f32>,
    emb: Vec<f32>,
    value: Vec<f32>,
    kernel: Vec<f32>,
}

/// Undo exactly one PLE step, including an EOS in the rejected suffix.
/// Only the oldest of the nine dilated-convolution rows was overwritten.
pub(super) struct Rewind {
    pos: usize,
    prev: [u32; 2],
    row: Vec<f32>,
}

impl Rewind {
    pub(super) fn new() -> Result<Self> {
        let mut row = Vec::new();
        row.try_reserve_exact(WIDE)
            .map_err(|_| "PLE rewind allocation")?;
        row.resize(WIDE, 0.);
        Ok(Self {
            pos: 0,
            prev: [EOS; 2],
            row,
        })
    }

    pub(super) fn before(&mut self, mixer: &Hc) {
        self.pos = mixer.next_pos;
        self.prev = mixer.prev;
        let start = self.pos % HISTORY * WIDE;
        self.row.copy_from_slice(&mixer.history[start..][..WIDE]);
    }

    pub(super) fn restore(&self, mixer: &mut Hc, pos: usize) -> Result<()> {
        if self.pos != pos || mixer.next_pos != pos + 1 {
            return Err("PLE rewind position");
        }
        let start = pos % HISTORY * WIDE;
        mixer.history[start..][..WIDE].copy_from_slice(&self.row);
        mixer.prev = self.prev;
        mixer.next_pos = pos;
        Ok(())
    }
}

fn names(layer: usize, ffn: bool) -> Result<(&'static str, &'static str, &'static str)> {
    let (norm, down, up) = match (layer, ffn) {
        (LAYERS, false) => (
            "output_hc_norm.weight",
            "output_hc_down.weight",
            "output_hc_up.weight",
        ),
        (l, false) if l < LAYERS => (
            "hc_attn_norm.weight",
            "hc_attn_down_inject.weight",
            "hc_attn_up.weight",
        ),
        (l, true) if l < LAYERS => (
            "hc_ffn_norm.weight",
            "hc_ffn_down_inject.weight",
            "hc_ffn_up.weight",
        ),
        _ => return Err("invalid HC layer"),
    };

    Ok((norm, down, up))
}

fn activate(
    w: &impl Weights,
    layer: usize,
    lo: &mut [f32],
    inject: &mut [f32],
) -> Result<[f32; C]> {
    if let Some(run) = w.work().filter(|r| r.silu()) {
        for v in lo.iter_mut() {
            *v *= SCALE;
        }
        math::silu_batch(run.local(), lo)?;
    } else {
        for v in lo.iter_mut() {
            *v = math::silu(*v * SCALE);
        }
    }
    let mut gate = [0.0; C];
    if !inject.is_empty() {
        for (g, v) in gate.iter_mut().zip(inject.iter_mut()) {
            *v *= SCALE;
            *g = 2.0 * math::sigmoid(*v);
        }
        w.trace(layer, "hc_inject", inject);
    }

    Ok(gate)
}

fn finish_mix(
    w: &impl Weights,
    layer: usize,
    norm: &[f32],
    proj: &[f32],
    out: &mut [f32],
    single: bool,
) -> Result<()> {
    if layer == LAYERS {
        // The reference crops to output rows before the final HC reduction.
        // Its four weighted streams are rounded before addition (no FMA).
        out.fill(0.);
        for (values, gates) in norm.chunks_exact(D).zip(proj.chunks_exact(D)) {
            for ((y, &x), &g) in out.iter_mut().zip(values).zip(gates) {
                *y += x * math::sigmoid(g);
            }
        }
        for y in out.iter_mut() {
            *y *= SCALE;
        }
    } else if let Some(run) = w.work().filter(|r| r.gates()) {
        let vector = run.vector_gate();
        let fused = single && run.decode_hc();
        run.split(out, 16, |lane, start, dst| {
            let first = 16 * start;
            if !fused {
                return mix_columns(norm, proj, first, dst, vector.then_some(lane));
            }
            // Each worker owns the same columns of all four streams. Keep
            // projections read-only, including the gate trace above.
            let streams = core::array::from_fn(|c| {
                let at = c * D + first;
                (&norm[at..at + dst.len()], &proj[at..at + dst.len()])
            });
            dst.fill(0.);
            math::sigmoid_mix(lane, streams, dst)?;
            for v in dst {
                *v *= SCALE;
            }
            Ok(())
        })?;
    } else {
        mix_columns(norm, proj, 0, out, None)?;
    }
    w.trace(layer, "hc_mixed", out);

    Ok(())
}

impl Hc {
    pub(super) fn new() -> Self {
        Self {
            next_pos: 0,
            prev: [EOS; 2],
            history: vec![0.0; HISTORY * WIDE],
            norm: vec![0.0; WIDE],
            proj: vec![0.0; WIDE],
            scratch: vec![0.0; WIDE],
            low: vec![0.0; RANK + C],
            emb: vec![0.0; D],
            value: vec![0.0; D],
            kernel: vec![0.0; TAPS * WIDE],
        }
    }

    pub(super) fn checkpoint(
        &mut self,
        copy: &mut super::decoder::prefix::History,
        end: usize,
        mut prev: [u32; 2],
    ) -> Result<()> {
        // PLE treats the two newest IDs as EOS when EOS was just consumed.
        if prev[0] == EOS {
            prev[1] = EOS;
        }
        if copy.restoring {
            self.next_pos = end;
            self.prev = prev;
        } else if self.next_pos != end || self.prev != prev {
            return Err("Q4 template PLE");
        }
        copy.block(&mut self.history)
    }

    pub(super) fn reset(&mut self) {
        self.next_pos = 0;
        self.prev = [EOS; 2];
        self.history.fill(0.0);
    }

    /// Run once per token at the start of blk.1. Failed reads and projections
    /// leave the caller's residual and both sequence histories unchanged.
    pub(super) fn ple(
        &mut self,
        w: &mut impl Weights,
        pos: usize,
        token: u32,
        x: &mut [f32],
    ) -> Result<()> {
        if x.len() != WIDE || token as usize >= VOCAB {
            return Err("invalid PLE input");
        }
        if pos != self.next_pos || pos >= MAX_CTX {
            return Err("invalid PLE position");
        }
        // Part 2 is IQ4_NL, no extra tensor scale. read() takes flat element
        // offsets, which can exceed 2^32 even with only one row per head.
        for (row, dst) in rows(token, self.prev)
            .into_iter()
            .zip(self.emb.chunks_exact_mut(ROW))
        {
            let off = row.checked_mul(ROW).ok_or("PLE table index overflow")?;
            w.read(LAYERS, "per_layer_token_embd.weight", off, dst)?;
        }
        w.trace(LAYERS, "ple_embd", &self.emb);
        w.projections(
            PLE,
            &self.emb,
            [
                ("ple_key.weight", &mut self.proj),
                ("ple_value.weight", &mut self.value),
            ],
        )?;
        grouped_rms(
            w,
            PLE,
            "ple_norm_key.weight",
            &mut self.proj,
            &mut self.scratch,
        )?;
        self.norm.copy_from_slice(x);
        grouped_rms(
            w,
            PLE,
            "ple_norm_query.weight",
            &mut self.norm,
            &mut self.scratch,
        )?;

        let inv_sqrt = 1.0 / math::sqrt(D as f32);
        let mut gates = [0.0; C];
        for (c, key) in self.proj.chunks_exact_mut(D).enumerate() {
            let query = &self.norm[c * D..(c + 1) * D];
            // ggml MUL rounds each product to f32 before the generic CPU
            // SUM_ROWS accumulates in double and returns a single f32.
            let dot: f64 = key.iter().zip(query).map(|(&k, &q)| f64::from(k * q)).sum();
            gates[c] = ple_gate((dot as f32) * inv_sqrt);
            for (dst, &v) in key.iter_mut().zip(&self.value) {
                *dst = v * gates[c];
            }
        }
        w.trace(PLE, "ple_gate", &gates);
        w.trace(PLE, "ple_gated_value", &self.proj);
        self.norm.copy_from_slice(&self.proj);
        grouped_rms(
            w,
            PLE,
            "ple_norm_conv.weight",
            &mut self.norm,
            &mut self.scratch,
        )?;
        w.read(PLE, "ple_conv1d.weight", 0, &mut self.kernel)?;

        // The oldest slot is overwritten only after all taps at t-9, t-6,
        // t-3 and t have been consumed. GGUF stores the four taps together.
        let slot = |k: usize| ((pos + k * DILATION) % HISTORY) * WIDE;
        let (a, b, c) = (slot(0), slot(1), slot(2));
        let batch = w.work().filter(|r| r.silu());
        for (i, k) in self.kernel.chunks_exact(TAPS).enumerate() {
            // GGML's depthwise convolution folds each tap with FMA.
            // In contrast, the GDN convolution rounds each product first.
            let sum = k[0] * self.history[a + i];
            let sum = math::fma(k[1], self.history[b + i], sum);
            let sum = math::fma(k[2], self.history[c + i], sum);
            let sum = math::fma(k[3], self.norm[i], sum);
            self.scratch[i] = if batch.is_some() {
                sum
            } else {
                math::silu(sum)
            };
        }
        if let Some(run) = batch {
            math::silu_batch(run.local(), &mut self.scratch)?;
        }
        w.trace(PLE, "ple_conv_out", &self.scratch);
        for (i, v) in x.iter_mut().enumerate() {
            *v += self.proj[i] + self.scratch[i];
        }
        self.history[a..a + WIDE].copy_from_slice(&self.norm);
        // EOS cuts off earlier IDs for the *next* token only. The depthwise
        // convolution continues across EOS until a true sequence reset.
        self.prev = if token == EOS {
            [EOS; 2]
        } else {
            [token, self.prev[0]]
        };
        self.next_pos += 1;
        Ok(())
    }

    /// Run independent positions together. Down and injection must finish
    /// before the SiLU, and the up projection consumes its new inputs.
    pub(super) fn mix_many(
        &mut self,
        w: &mut impl Weights,
        layer: usize,
        ffn: bool,
        residual: &[f32],
        out: &mut [f32],
        gates: &mut [[f32; C]],
        norm: &mut [f32],
        q: &mut [super::quant::Input],
        tiles: &mut [super::decoder::prefill::Tile],
    ) -> Result<()> {
        use super::decoder::prefill::gather;
        let n = q.len();
        if !matches!(n, 2 | 4 | 8 | 16)
            || layer >= LAYERS
            || gates.len() != n
            || residual.len() != n * WIDE
            || out.len() != n * D
            || norm.len() != n * WIDE
            || tiles.len() < WIDE / 8
        {
            return Err("invalid HC group dimensions");
        }
        let (name, down, up) = names(layer, ffn)?;
        // HC retains four independent FP64 accumulator chains. The larger
        // layer group reuses this scratch after completing each quartet.
        if n > 4 {
            for p in (0..n).step_by(4) {
                self.mix_many(
                    w,
                    layer,
                    ffn,
                    &residual[p * WIDE..][..4 * WIDE],
                    &mut out[p * D..][..4 * D],
                    &mut gates[p..p + 4],
                    &mut norm[p * WIDE..][..4 * WIDE],
                    &mut q[p..p + 4],
                    tiles,
                )?;
            }
            return Ok(());
        }
        let fuse = w.work().is_some_and(|run| run.prompt.fuse() && run.arith());
        if fuse {
            // Identical gamma for each position, identical FP64 column order.
            w.read(layer, name, 0, &mut self.scratch)?;
            for (x, z) in residual.chunks_exact(WIDE).zip(norm.chunks_exact_mut(WIDE)) {
                super::ordered::rms4(x, &self.scratch, z);
            }
        } else {
            norm.copy_from_slice(residual);
            for values in norm.chunks_exact_mut(WIDE) {
                grouped_rms(w, layer, name, values, &mut self.scratch)?;
            }
        }
        w.hc_batch(layer, down, norm, q, tiles)?;
        // Reuse the output until the final mix writes it.
        let low = &mut out[..n * RANK];
        for (i, (lo, gate)) in low.chunks_exact_mut(RANK).zip(gates).enumerate() {
            gather(&tiles[..RANK / 8], i, lo)?;
            let inject = &mut tiles[RANK / 8][i][..C];
            *gate = activate(w, layer, lo, inject)?;
        }
        w.hc_batch(layer, up, low, q, tiles)?;
        for (i, (z, y)) in norm
            .chunks_exact(WIDE)
            .zip(out.chunks_exact_mut(D))
            .enumerate()
        {
            gather(&tiles[..WIDE / 8], i, &mut self.proj)?;
            finish_mix(w, layer, z, &self.proj, y, fuse)?;
        }
        Ok(())
    }

    /// Returns ready-to-apply injection factors. The output head has no
    /// injection and returns zeros, including after an ordinary block.
    pub(super) fn mix(
        &mut self,
        w: &mut impl Weights,
        layer: usize,
        ffn: bool,
        x: &[f32],
        out: &mut [f32],
    ) -> Result<[f32; C]> {
        if x.len() != WIDE || out.len() != D {
            return Err("invalid HC dimensions");
        }
        let (norm, down, up) = names(layer, ffn)?;
        if w.work().is_some_and(|run| run.arith()) {
            w.read(layer, norm, 0, &mut self.scratch)?;
            super::ordered::rms4(x, &self.scratch, &mut self.norm);
        } else {
            self.norm.copy_from_slice(x);
            grouped_rms(w, layer, norm, &mut self.norm, &mut self.scratch)?;
        }
        w.trace(layer, "hc_norm", &self.norm);
        // This checkpoint merges down and inject in all 80 block mixers.
        // Its attention matrices are Q8_0, while FFN and head matrices are BF16.
        let n = if layer == LAYERS { RANK } else { RANK + C };
        w.mv(layer, down, 0, &self.norm, &mut self.low[..n])?;
        let (lo, inject) = self.low[..n].split_at_mut(RANK);
        let gate = activate(w, layer, lo, inject)?;
        w.mv(layer, up, 0, lo, &mut self.proj)?;
        w.trace(layer, "hc_gate", &self.proj);
        let (norm, proj) = (&self.norm[..], &self.proj[..]);
        finish_mix(w, layer, norm, proj, out, true)?;
        Ok(gate)
    }
}

pub(super) fn combine(x: &mut [f32], y: &[f32], gate: [f32; C]) {
    assert_eq!(x.len(), WIDE);
    assert_eq!(y.len(), D);
    for (stream, g) in x.chunks_exact_mut(D).zip(gate) {
        for (dst, &v) in stream.iter_mut().zip(y) {
            *dst += v * g;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::qwen4::Run;

    // Calculated from the GGUF integers with arbitrary precision. These also
    // cover element offsets larger than a u32, including the last head.
    const FIRST: [usize; HEADS] = [
        1464083, 17662187, 20055672, 30568612, 40696707, 54637979, 62277139, 74835424, 85500802,
        90692701, 100995293, 119338867, 121688594, 139095709, 149503347, 155497583,
    ];
    const AT_EOS: [usize; HEADS] = [
        6445018, 15633073, 27839370, 38942801, 48144854, 54852476, 68144759, 76938044, 86566768,
        93750258, 108442497, 111053803, 123868834, 132029806, 146140688, 155649940,
    ];

    #[derive(Default)]
    struct Synthetic {
        expected: Option<[usize; HEADS]>,
        fail: Option<&'static str>,
        value: f32,
        conv: bool,
        varied: bool,
        run: Option<Run>,
    }

    impl Weights for Synthetic {
        fn work(&self) -> Option<&Run> {
            self.run.as_ref()
        }

        fn read(&self, layer: usize, name: &str, offset: usize, out: &mut [f32]) -> Result<()> {
            if self.fail == Some(name) {
                return Err("read failed");
            }
            if name == "per_layer_token_embd.weight" {
                assert_eq!((layer, offset % ROW, out.len()), (LAYERS, 0, ROW));
                let row = offset / ROW;
                assert!(row < 160_003_584);
                out.fill(0.0);
                out[0] = (row & 65535) as f32;
                out[ROW - 1] = (row >> 16) as f32;
                return Ok(());
            }
            assert_eq!(offset, 0);
            match (layer, name) {
                (PLE, "ple_norm_query.weight" | "ple_norm_conv.weight") => out.fill(1.0),
                (PLE, "ple_norm_key.weight") => out.fill(1.0 / 64.0),
                (PLE, "ple_conv1d.weight") => {
                    assert_eq!(out.len(), WIDE * TAPS);
                    for (i, k) in out.chunks_exact_mut(TAPS).enumerate() {
                        let a = if self.conv { 1.0 + (i % 2) as f32 } else { 0.0 };
                        k.copy_from_slice(&[a, 2.0 * a, 4.0 * a, 8.0 * a]);
                    }
                }
                (0, "hc_attn_norm.weight")
                | (39, "hc_ffn_norm.weight")
                | (LAYERS, "output_hc_norm.weight") => {
                    assert_eq!(out.len(), WIDE);
                    for (i, stream) in out.chunks_exact_mut(D).enumerate() {
                        stream.fill((i + 1) as f32);
                    }
                }
                _ => panic!("unexpected read {layer} {name}"),
            }
            Ok(())
        }

        fn mv(
            &mut self,
            layer: usize,
            name: &str,
            expert: usize,
            input: &[f32],
            out: &mut [f32],
        ) -> Result<()> {
            assert_eq!(expert, 0);
            if self.fail == Some(name) {
                return Err("projection failed");
            }
            match (layer, name) {
                (PLE, "ple_key.weight") => {
                    assert_eq!((input.len(), out.len()), (D, WIDE));
                    if let Some(expected) = self.expected {
                        for (r, block) in expected.into_iter().zip(input.chunks_exact(ROW)) {
                            assert_eq!(r, block[0] as usize | ((block[ROW - 1] as usize) << 16));
                        }
                    }
                    for (stream, v) in out.chunks_exact_mut(D).zip([1.0, -1.0, 0.0, 2.0]) {
                        stream.fill(v);
                    }
                }
                (PLE, "ple_value.weight") => {
                    assert_eq!((input.len(), out.len()), (D, D));
                    out.fill(self.value);
                }
                (0, "hc_attn_down_inject.weight")
                | (39, "hc_ffn_down_inject.weight")
                | (LAYERS, "output_hc_down.weight") => {
                    let n = if layer == LAYERS { RANK } else { RANK + C };
                    assert_eq!((input.len(), out.len()), (WIDE, n));
                    out.fill(0.0);
                    out[..C].copy_from_slice(&[4.0, -4.0, 0.0, 8.0]);
                    if self.varied {
                        for (i, v) in out[..RANK].iter_mut().enumerate() {
                            *v = input[31 * i] * 3.5;
                        }
                    }
                    if layer != LAYERS {
                        out[RANK..].copy_from_slice(&[0.0, 4.0, -8.0, 12.0]);
                    }
                }
                (0, "hc_attn_up.weight")
                | (39, "hc_ffn_up.weight")
                | (LAYERS, "output_hc_up.weight") => {
                    assert_eq!((input.len(), out.len()), (RANK, WIDE));
                    if self.varied {
                        for (i, v) in out.iter_mut().enumerate() {
                            *v = input[i % RANK] + (i * 71 % 509) as f32 / 37.0 - 7.0;
                        }
                    } else {
                        for (stream, &logit) in out.chunks_exact_mut(D).zip(input) {
                            stream.fill(logit);
                        }
                    }
                }
                _ => panic!("unexpected projection {layer} {name}"),
            }
            Ok(())
        }
    }

    fn close(a: f32, b: f32) {
        assert!((a - b).abs() <= 2e-5 * (1.0 + b.abs()), "{a} vs {b}");
    }

    fn norm_const(v: f32) -> f32 {
        v / math::sqrt(v * v + 1e-6)
    }

    #[test]
    fn split_columns_preserve_ple_low_rank_injection_and_mixed_bits() {
        fn collect(run: Option<Run>) -> Vec<u32> {
            let mut w = Synthetic {
                run,
                varied: true,
                conv: true,
                value: -0.625,
                ..Synthetic::default()
            };
            let mut hc = Hc::new();
            let mut x: Vec<_> = (0..WIDE)
                .map(|i| (i * 137 % 313) as f32 / 41.0 - 3.5)
                .collect();
            hc.ple(&mut w, 0, 123, &mut x).unwrap();
            let mut bits: Vec<_> = x.iter().chain(&hc.scratch).map(|v| v.to_bits()).collect();
            let mut out = vec![f32::NAN; D];
            for (layer, ffn) in [(0, false), (39, true), (LAYERS, false)] {
                let factors = hc.mix(&mut w, layer, ffn, &x, &mut out).unwrap();
                bits.extend(factors.map(f32::to_bits));
                bits.extend(hc.low[..RANK].iter().chain(&out).map(|v| v.to_bits()));
            }
            if let Some(r) = w.work() {
                r.validate().unwrap();
                assert_eq!(r.stats().work, [2 * D / 16 / 4; 4]);
            }
            bits
        }
        let expected = collect(None);
        let wide = crate::qwen4::wide_available();
        for mode in ["gates", "fast", "h-tvfast", "x-tvfast"] {
            if !wide && matches!(mode, "h-tvfast" | "x-tvfast") {
                continue;
            }
            let run = Run::new(mode, 4, wide).unwrap();
            let got = collect(Some(run));
            assert_eq!(got.len(), expected.len());
            for (i, (&a, &b)) in got.iter().zip(&expected).enumerate() {
                assert_eq!(a, b, "{mode} at {i}");
            }
        }
    }

    #[test]
    fn decode_mixes_four_streams_in_one_guard_and_leaves_prefill_unchanged() {
        if !crate::qwen4::wide_available() {
            return;
        }
        let w = Synthetic {
            run: Some(Run::new("h-tvfast", 4, true).unwrap()),
            ..Synthetic::default()
        };
        let run = w.work().unwrap();
        let norm: Vec<_> = (0..WIDE)
            .map(|i| (i * 29 % 101) as f32 / 23.0 - 2.)
            .collect();
        let proj: Vec<_> = (0..WIDE)
            .map(|i| (i * 19 % 257) as f32 / 7.0 - 18.)
            .collect();
        let mut expected = vec![f32::NAN; D];
        let mut got = vec![f32::NAN; D];
        finish_mix(&w, 0, &norm, &proj, &mut expected, false).unwrap();
        assert_eq!(run.stats().entered, [8; 4]);
        finish_mix(&w, 0, &norm, &proj, &mut got, true).unwrap();
        assert_eq!(run.stats().entered, [9; 4]);
        run.validate().unwrap();
        for (i, (a, b)) in got.iter().zip(&expected).enumerate() {
            assert_eq!(a.to_bits(), b.to_bits(), "stream mix at {i}");
        }
    }

    #[test]
    fn mixer_uses_four_independent_norms_and_only_injects_into_blocks() {
        let mut hc = Hc::new();
        let mut w = Synthetic::default();
        let mut x = vec![0.0; WIDE];
        let mut out = vec![0.0; D];
        let mut expected = 0.0;
        for (c, v) in [1.0, -2.0, 4.0, 8.0].into_iter().enumerate() {
            x[c * D..(c + 1) * D].fill(v);
            let gate = math::sigmoid(math::silu([1.0, -1.0, 0.0, 2.0][c]));
            expected += norm_const(v) * (c + 1) as f32 * gate;
        }
        let factors = [0.0, 1.0, -2.0, 3.0].map(|s| 2.0 * math::sigmoid(s));
        for (layer, ffn) in [(0, false), (39, true), (LAYERS, false)] {
            let gate = hc.mix(&mut w, layer, ffn, &x, &mut out).unwrap();
            assert_eq!(gate, if layer == LAYERS { [0.0; C] } else { factors });
            for &v in &out {
                close(v, expected * 0.25);
            }
        }
        let before = x.clone();
        out[0] = -3.0;
        combine(&mut x, &out, factors);
        for i in 0..WIDE {
            assert_eq!(x[i], before[i] + out[i % D] * factors[i / D]);
        }
    }

    #[test]
    fn lexical_rows_use_current_eos_context_and_reset_afterwards() {
        let mut hc = Hc::new();
        let mut w = Synthetic::default();
        let mut x = vec![0.0; WIDE];
        for (pos, (token, expected)) in [
            (248_319, Some(FIRST)),
            (13, None),
            (EOS, Some(AT_EOS)),
            (248_319, Some(FIRST)),
        ]
        .into_iter()
        .enumerate()
        {
            w.expected = expected;
            hc.ple(&mut w, pos, token, &mut x).unwrap();
        }
    }

    #[test]
    fn lexical_gate_is_signed_and_broadcasts_a_single_value_vector() {
        assert_eq!(ple_gate(0.0), 0.5);
        assert_eq!(ple_gate(-0.0), 0.5);
        close(ple_gate(1e-12), math::sigmoid(0.001));
        close(ple_gate(-1e-12), math::sigmoid(-0.001));
        let mut hc = Hc::new();
        let mut w = Synthetic {
            value: 2.0,
            ..Synthetic::default()
        };
        let mut x = vec![1.0; WIDE];
        hc.ple(&mut w, 0, 1, &mut x).unwrap();
        for (stream, k) in x.chunks_exact(D).zip([1.0, -1.0, 0.0, 2.0]) {
            let s = norm_const(k) * norm_const(1.0) * math::sqrt(D as f32) / 64.0;
            let expected = 1.0 + 2.0 * math::sigmoid(math::sqrt(s.abs()).copysign(s));
            for &v in stream {
                close(v, expected);
            }
        }
    }

    #[test]
    fn dilated_ring_matches_full_history_across_eos_wrap_and_reset() {
        let mut hc = Hc::new();
        let mut w = Synthetic {
            conv: true,
            ..Synthetic::default()
        };
        let mut x = vec![0.0; WIDE];
        let mut past = [0.0; 22];
        for t in 0..past.len() {
            x.fill(0.0); // zero query gives gate = 1/2
            let v = (t + 1) as f32 * if t % 5 == 2 { -1.0 } else { 1.0 };
            w.value = 2.0 * v;
            hc.ple(&mut w, t, if t == 7 { EOS } else { 3 }, &mut x)
                .unwrap();
            past[t] = norm_const(v);
            let mut sum = 0.0;
            for (lag, coeff) in [(9, 1.0), (6, 2.0), (3, 4.0), (0, 8.0)] {
                if t >= lag {
                    sum += coeff * past[t - lag];
                }
            }
            for i in [0, 1, D + 1, WIDE - 1] {
                close(x[i], v + math::silu(sum * (1 + i % 2) as f32));
            }
        }
        hc.reset();
        w.expected = Some(FIRST);
        w.value = 2.0;
        x.fill(0.0);
        hc.ple(&mut w, 0, 248_319, &mut x).unwrap();
        close(x[0], 1.0 + math::silu(8.0 * norm_const(1.0)));
    }

    #[test]
    fn reverse_ple_steps_recover_dilated_rows_across_wrap_and_eos() {
        let mut hc = Hc::new();
        hc.next_pos = HISTORY - 1;
        hc.prev = [301, 405];
        for (i, v) in hc.history.iter_mut().enumerate() {
            *v = (i + 1) as f32;
        }
        let expected = hc.history.clone();
        let mut w = Synthetic {
            value: 2.,
            ..Synthetic::default()
        };
        let mut x = vec![0.; WIDE];
        let mut undo: [Rewind; 3] = core::array::from_fn(|_| Rewind::new().unwrap());
        for (i, token) in [EOS, 302, 303].into_iter().enumerate() {
            undo[i].before(&hc);
            hc.ple(&mut w, HISTORY - 1 + i, token, &mut x).unwrap();
        }
        assert!(undo[0].restore(&mut hc, HISTORY - 1).is_err());
        for i in (0..3).rev() {
            undo[i].restore(&mut hc, HISTORY - 1 + i).unwrap();
        }
        assert_eq!(hc.next_pos, HISTORY - 1);
        assert_eq!(hc.prev, [301, 405]);
        assert_eq!(hc.history, expected);
    }

    #[test]
    fn errors_preserve_state_and_outputs_for_retry() {
        let mut hc = Hc::new();
        let mut w = Synthetic {
            value: 2.0,
            ..Synthetic::default()
        };
        let mut x = vec![1.0; WIDE];
        let mut out = vec![7.0; D];
        assert!(hc.ple(&mut w, 1, 0, &mut x).is_err());
        assert!(hc.ple(&mut w, 0, VOCAB as u32, &mut x).is_err());
        assert!(hc.ple(&mut w, 0, 0, &mut x[..D]).is_err());
        assert!(hc.mix(&mut w, LAYERS, true, &x, &mut out).is_err());
        assert!(hc.mix(&mut w, 0, false, &x, &mut out[..D - 1]).is_err());
        w.fail = Some("hc_attn_up.weight");
        assert_eq!(
            hc.mix(&mut w, 0, false, &x, &mut out),
            Err("projection failed")
        );
        assert!(out.iter().all(|&v| v == 7.0));
        w.fail = Some("ple_conv1d.weight");
        assert_eq!(hc.ple(&mut w, 0, 123, &mut x), Err("read failed"));
        assert!(x.iter().all(|&v| v == 1.0));
        assert!(hc.history.iter().all(|&v| v == 0.0));
        w.fail = None;
        w.expected = Some(FIRST);
        hc.ple(&mut w, 0, 248_319, &mut x).unwrap();
        assert!(hc.ple(&mut w, 0, 1, &mut x).is_err());
    }
}
