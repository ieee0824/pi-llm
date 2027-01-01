//! Bounded traversal for prompt prefill and greedy draft verification.
//! Independent projections can share weights between positions. Mutable
//! histories advance causally and publish only the committed prefix.
use super::rollback::Rollback;
use super::{prefix, AttentionLayer, Decoder, Result, Weights, D, LAYERS, MAX_CTX, VOCAB};
use crate::qwen4::attention::{KV, Q};
use crate::qwen4::{gdn::QKVZ, hc, moe::Route, parallel::ticks, quant, Run, Runtime, Source};
use alloc::{vec, vec::Vec};
const _: () = assert!(2 * Q + 2 * KV <= QKVZ && Q == crate::qwen4::gdn::VALUES);

mod experts;
mod verify;
pub(in crate::qwen4) use verify::Verification;
pub use verify::Verified;
#[cfg(test)]
mod test;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(in crate::qwen4) enum Batch {
    Separate,
    Pair,
    Quad,
}

// Keep the verification/vocabulary tiles at four. Only known input
// positions get the larger layer-local workspace.
const MAX: usize = 4;
pub(in crate::qwen4) const PROMPT: usize = 16;
pub(in crate::qwen4) type Tile<const N: usize = MAX> = [[f32; 8]; N];
pub(in crate::qwen4) type PromptTile = Tile<PROMPT>;

/// A grouped decoder remains invalid until all deferred projections
/// succeed. A single-token call always uses Output, preserving rollback.
pub(in crate::qwen4) enum Destination<'a> {
    Output(&'a mut [f32]),
    Heads(&'a mut [f32]),
}

impl Destination<'_> {
    pub(in crate::qwen4) fn valid(&self) -> bool {
        match self {
            Self::Output(x) => x.len() == D,
            Self::Heads(x) => x.len() == Q,
        }
    }
}

pub(in crate::qwen4) fn gather<const N: usize>(
    tiles: &[Tile<N>],
    position: usize,
    dst: &mut [f32],
) -> Result<()> {
    if position >= N || tiles.len().checked_mul(8) != Some(dst.len()) {
        return Err("Q4 projection tiles");
    }
    for (row, tile) in dst.chunks_exact_mut(8).zip(tiles) {
        row.copy_from_slice(&tile[position]);
    }
    Ok(())
}

#[derive(Clone, Copy, PartialEq, Debug, Default)]
pub enum Prefill {
    #[default]
    Off,
    Order2,
    Order4,
    Reuse2,
    Reuse4,
    Pair2,
    Pair4,
    Qkv4,
    Proj4,
    Share4,
    Quad4,
    Both4,
    MixQ4,
    MixB4,
    Mix4,
}

impl Prefill {
    pub fn name(self) -> &'static str {
        match self {
            Self::Off => "off",
            Self::Order2 => "order2",
            Self::Order4 => "order4",
            Self::Reuse2 => "reuse2",
            Self::Reuse4 => "reuse4",
            Self::Pair2 => "pair2",
            Self::Pair4 => "pair4",
            Self::Qkv4 => "qkv4",
            Self::Proj4 => "proj4",
            Self::Share4 => "share4",
            Self::Quad4 => "quad4",
            Self::Both4 => "both4",
            Self::MixQ4 => "mixq4",
            Self::MixB4 => "mixb4",
            Self::Mix4 => "mix4",
        }
    }

    pub fn parse(name: &str) -> Option<Self> {
        [
            Self::Off,
            Self::Order2,
            Self::Order4,
            Self::Reuse2,
            Self::Reuse4,
            Self::Pair2,
            Self::Pair4,
            Self::Qkv4,
            Self::Proj4,
            Self::Share4,
            Self::Quad4,
            Self::Both4,
            Self::MixQ4,
            Self::MixB4,
            Self::Mix4,
        ]
        .into_iter()
        .find(|p| p.name() == name)
    }

    pub fn extended(self) -> bool {
        self.deferred() || self == Self::Qkv4
    }

    fn deferred(self) -> bool {
        self.shared() || matches!(self, Self::Proj4 | Self::Quad4)
    }

    fn shared(self) -> bool {
        matches!(
            self,
            Self::Share4 | Self::Both4 | Self::MixQ4 | Self::MixB4 | Self::Mix4
        )
    }

    fn mixer(self, ffn: bool) -> bool {
        matches!(
            (self, ffn),
            (Self::MixQ4, false) | (Self::MixB4, true) | (Self::Mix4, _)
        )
    }

    fn input_batch(self, n: usize) -> Batch {
        if n >= 4
            && matches!(
                self,
                Self::Quad4 | Self::Both4 | Self::MixQ4 | Self::MixB4 | Self::Mix4
            )
        {
            Batch::Quad
        } else if self.extended() || matches!(self, Self::Pair2 | Self::Pair4) {
            Batch::Pair
        } else {
            Batch::Separate
        }
    }

    fn width(self) -> usize {
        match self {
            Self::Off => 1,
            Self::Order2 | Self::Reuse2 | Self::Pair2 => 2,
            Self::Order4
            | Self::Reuse4
            | Self::Pair4
            | Self::Qkv4
            | Self::Proj4
            | Self::Share4
            | Self::Quad4
            | Self::Both4
            | Self::MixQ4
            | Self::MixB4
            | Self::Mix4 => 4,
        }
    }

    /// Checkpoints (including the fixed header) are multiples of 16.
    /// Start a wide traversal only at an aligned position. Never cross
    /// an earlier boundary, or the first token that needs logits.
    pub fn input_group(
        self,
        pos: usize,
        input: usize,
        capture: bool,
        plan: crate::qwen4::InputPlan,
    ) -> usize {
        if self == Self::Mix4 {
            let left = input.saturating_sub(1).saturating_sub(pos);
            for n in [16, 8] {
                if n <= plan.width() && left >= n && pos % n == 0 {
                    return n;
                }
            }
        }
        self.group(pos, input, capture)
    }

    /// Never include the position that produces the first prediction.
    /// A capture ends exactly at the fixed checkpoint boundary.
    pub fn group(self, pos: usize, input: usize, capture: bool) -> usize {
        let mut remaining = input.saturating_sub(1).saturating_sub(pos);
        if capture && pos < prefix::LEN {
            remaining = remaining.min(prefix::LEN - pos);
        }
        match remaining.min(self.width()) {
            4 => 4,
            2..=3 => 2,
            _ => 1,
        }
    }
}

// Allocated on the BSP when preparing the packed matrices, before any
// workers run. No extra state per attention layer or KV entry.
pub(in crate::qwen4) struct Group {
    residual: Vec<f32>,
    inputs: Vec<f32>,
    q: [quant::Input; PROMPT],
    tiles: Vec<PromptTile>,
    mix_tiles: Vec<Tile>,
    heads: Vec<f32>,
    routes: Vec<Route>,
}

impl Group {
    pub(in crate::qwen4) fn new() -> Self {
        Self {
            residual: vec![0.; PROMPT * 4 * D],
            inputs: vec![0.; PROMPT * D],
            q: core::array::from_fn(|_| quant::Input::new()),
            tiles: vec![[[0.; 8]; PROMPT]; QKVZ / 8],
            mix_tiles: vec![[[0.; 8]; MAX]; QKVZ / 8],
            // Between attention steps, double as four full HC norms.
            heads: vec![0.; PROMPT * 4 * D],
            routes: Vec::with_capacity(PROMPT * LAYERS),
        }
    }
}

// The old host diagnostic interface expects every intermediate from
// exactly one position. Only the router audit is exported by prefill.
struct RoutesOnly<'a, S>(&'a S);

impl<S: Source> Source for RoutesOnly<'_, S> {
    fn span(&self, start: usize) -> Option<&[u8]> {
        self.0.span(start)
    }
    fn trace(&self, layer: usize, label: &str, values: &[f32]) {
        if matches!(label, "ffn_moe_topk" | "ffn_moe_weights_norm") {
            self.0.trace(layer, label, values);
        }
    }
}

impl Runtime {
    /// Process an aligned group of known prompt tokens with
    /// no logits. On success emit only router traces, in token-major order.
    /// A failed computation requires reset or a complete template restore.
    pub fn prefill_with(
        &mut self,
        src: &impl Source,
        ids: &[u32],
        method: Prefill,
        run: &Run,
    ) -> Result<()> {
        let start = ticks();
        if !run.supports_prefill()
            || (method.extended() && run.seeded())
            || ids.len() > run.prompt.width()
            || self.panel_info().is_none()
        {
            return Err("Q4 prefill unavailable");
        }
        let workspace = self.group.as_mut().ok_or("Q4 prefill workspace")?;
        let source = RoutesOnly(src);
        let mut weights = self.scratch.bind(&source);
        weights.run = Some(run);
        self.decoder.prefill(&mut weights, ids, workspace, method)?;
        run.record_total(start);
        Ok(())
    }
}

impl Decoder {
    fn check_group(&self, ids: &[u32], method: Prefill) -> Result<()> {
        if !self.valid
            || !(matches!(ids.len(), 2 | 4) && ids.len() <= method.width()
                || method == Prefill::Mix4 && matches!(ids.len(), 8 | 16))
            || ids.iter().any(|&id| id as usize >= VOCAB)
            || !matches!(self.pos.checked_add(ids.len()), Some(n) if n <= MAX_CTX)
        {
            return Err("Q4 prefill bounds");
        }
        Ok(())
    }

    fn prefill(
        &mut self,
        w: &mut impl Weights,
        ids: &[u32],
        g: &mut Group,
        method: Prefill,
    ) -> Result<()> {
        self.traverse(w, ids, g, method, None)?;
        self.publish(w, ids, g, ids.len());
        Ok(())
    }

    /// Leave the decoder invalid and its public position unchanged until
    /// we know which positions (and corresponding routes) can be committed.
    fn traverse(
        &mut self,
        w: &mut impl Weights,
        ids: &[u32],
        g: &mut Group,
        method: Prefill,
        mut rollback: Option<&mut Rollback>,
    ) -> Result<()> {
        self.check_group(ids, method)?;
        if rollback.is_some() && ids.len() > MAX {
            return Err("Q4 verify width");
        }
        self.valid = false;
        let n = ids.len();
        let op = method.input_batch(n);
        let mut gates = [[0.0; 4]; PROMPT];
        g.routes.clear();
        for (&id, residual) in ids
            .iter()
            .zip(g.residual[..n * 4 * D].chunks_exact_mut(4 * D))
        {
            w.read(
                LAYERS,
                "token_embd.weight",
                id as usize * D,
                &mut self.input,
            )?;
            for part in residual.chunks_exact_mut(D) {
                part.copy_from_slice(&self.input);
            }
        }

        for (l, a) in self.layers.iter_mut().enumerate() {
            let residuals = &mut g.residual[..n * 4 * D];
            let inputs = &mut g.inputs[..n * D];
            for (i, (residual, input)) in residuals
                .chunks_exact_mut(4 * D)
                .zip(inputs.chunks_exact_mut(D))
                .enumerate()
            {
                if l == 1 {
                    if let Some(rb) = rollback.as_deref_mut() {
                        rb.before_ple(i, &self.mixer)?;
                    }
                    self.mixer.ple(w, self.pos + i, ids[i], residual)?;
                }
                if !method.mixer(false) {
                    gates[i] = self.mixer.mix(w, l, false, residual, input)?;
                }
            }
            if method.mixer(false) {
                self.mixer.mix_many(
                    w,
                    l,
                    false,
                    residuals,
                    inputs,
                    &mut gates[..n],
                    &mut g.heads[..n * 4 * D],
                    &mut g.q[..n],
                    &mut g.mix_tiles,
                )?;
            }
            let linear_batch = matches!(a, AttentionLayer::Linear(_))
                && !matches!(method, Prefill::Order2 | Prefill::Order4);
            let defer = method.deferred();
            if linear_batch {
                w.q8_batch(
                    l,
                    "attn_qkv_gate.weight",
                    inputs,
                    &mut g.q[..n],
                    &mut g.tiles,
                    op,
                )?;
            } else if method.extended() {
                // Q includes its gate. Keep K and V in separate tile ranges.
                let mut free = g.tiles.as_mut_slice();
                for (name, rows) in [
                    ("attn_q.weight", 2 * Q),
                    ("attn_k.weight", KV),
                    ("attn_v.weight", KV),
                ] {
                    let (tiles, rest) = free.split_at_mut(rows / 8);
                    w.q8_batch(l, name, inputs, &mut g.q[..n], tiles, op)?;
                    free = rest;
                }
            }
            for (i, (residual, input)) in residuals
                .chunks_exact_mut(4 * D)
                .zip(inputs.chunks_exact(D))
                .enumerate()
            {
                let dest = if defer {
                    Destination::Heads(&mut g.heads[i * Q..][..Q])
                } else {
                    Destination::Output(&mut self.output)
                };
                match a {
                    AttentionLayer::Linear(linear) if linear_batch => {
                        linear.projected(w, l, input, dest, &mut self.proposal, &g.tiles, i)?
                    }
                    AttentionLayer::Linear(linear) => {
                        let Destination::Output(out) = dest else {
                            return Err("Q4 missing grouped projection");
                        };
                        linear.step_with(w, l, input, out, &mut self.proposal)?
                    }
                    AttentionLayer::Full(attention) => attention.projected(
                        w,
                        l,
                        self.pos + i,
                        input,
                        dest,
                        method
                            .extended()
                            .then_some((&g.tiles[..(2 * Q + 2 * KV) / 8], i)),
                    )?,
                }
                if let Some(rb) = rollback.as_deref_mut() {
                    rb.after(i, n, l, a, &mut self.proposal)?;
                }
                if !defer {
                    hc::combine(residual, &self.output, gates[i]);
                }
            }
            if defer {
                // Histories have advanced in token order. The next mixer
                // cannot read any position until its output is available.
                let name = match a {
                    AttentionLayer::Linear(_) => "ssm_out.weight",
                    AttentionLayer::Full(_) => "attn_output.weight",
                };
                let out = &mut g.tiles[..D / 8];
                w.q8_batch(l, name, &g.heads[..n * Q], &mut g.q[..n], out, Batch::Pair)?;
                for (i, residual) in residuals.chunks_exact_mut(4 * D).enumerate() {
                    gather(out, i, &mut self.output)?;
                    hc::combine(residual, &self.output, gates[i]);
                }
            }
            if method.shared() {
                g.shared_layer(
                    w,
                    l,
                    n,
                    op,
                    method.mixer(true),
                    &mut self.mixer,
                    &mut self.moe,
                )?;
                continue;
            }
            for residual in residuals.chunks_exact_mut(4 * D) {
                let gate = self.mixer.mix(w, l, true, residual, &mut self.input)?;
                self.moe
                    .step_traced(w, l, &self.input, &mut self.output, |_, event| {
                        g.routes.push(event)
                    })?;
                hc::combine(residual, &self.output, gate);
                if residual.iter().any(|v| !v.is_finite()) {
                    return Err("nonfinite residual");
                }
            }
        }
        if g.routes.len() != n * LAYERS {
            return Err("Q4 prefill routes");
        }
        Ok(())
    }

    fn publish(&mut self, w: &impl Weights, ids: &[u32], g: &Group, committed: usize) {
        // Each successful layer appended exactly one route per position.
        // Replay the payloads, not digests of the individual positions.
        for (i, &token) in ids[..committed].iter().enumerate() {
            for (layer, events) in g.routes.chunks_exact(ids.len()).enumerate() {
                events[i].emit(w, layer);
            }
            if let Some(&id) = prefix::IDS.get(self.pos) {
                self.is_header &= id == token;
            }
            self.pos += 1;
        }
        self.valid = true;
    }
}
