//! Bounded traversal of known, non-projecting input positions. Only the
//! QKVZ projection can read weights once for more than one position.
//! All mutable histories stay in one Decoder, in causal order.
use super::{prefix, AttentionLayer, Decoder, Result, Weights, D, LAYERS, MAX_CTX, VOCAB};
use crate::qwen4::{gdn::QKVZ, hc, moe::Route, parallel::ticks, quant, Run, Runtime, Source};
use alloc::{vec, vec::Vec};

#[cfg(test)]
mod test;

const MAX: usize = 4;
pub(in crate::qwen4) type Tile = [[f32; 8]; MAX];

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
        ]
        .into_iter()
        .find(|p| p.name() == name)
    }

    fn width(self) -> usize {
        match self {
            Self::Off => 1,
            Self::Order2 | Self::Reuse2 | Self::Pair2 => 2,
            Self::Order4 | Self::Reuse4 | Self::Pair4 => 4,
        }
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
    q: [quant::Input; MAX],
    tiles: Vec<Tile>,
    routes: Vec<Route>,
}

impl Group {
    pub(in crate::qwen4) fn new() -> Self {
        Self {
            residual: vec![0.; MAX * 4 * D],
            inputs: vec![0.; MAX * D],
            q: core::array::from_fn(|_| quant::Input::new()),
            tiles: vec![[[0.; 8]; MAX]; QKVZ / 8],
            routes: Vec::with_capacity(MAX * LAYERS),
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
    /// Process exactly two or four consecutive known prompt tokens with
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
        if !run.supports_prefill() || self.panel_info().is_none() {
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
            || !matches!(ids.len(), 2 | 4)
            || ids.len() > method.width()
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
        self.check_group(ids, method)?;
        self.valid = false;
        let n = ids.len();
        let residuals = &mut g.residual[..n * 4 * D];
        let inputs = &mut g.inputs[..n * D];
        let mut gates = [[0.0; 4]; MAX];
        g.routes.clear();
        for (&id, residual) in ids.iter().zip(residuals.chunks_exact_mut(4 * D)) {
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
            for (i, (residual, input)) in residuals
                .chunks_exact_mut(4 * D)
                .zip(inputs.chunks_exact_mut(D))
                .enumerate()
            {
                if l == 1 {
                    self.mixer.ple(w, self.pos + i, ids[i], residual)?;
                }
                gates[i] = self.mixer.mix(w, l, false, residual, input)?;
            }
            let together = matches!(a, AttentionLayer::Linear(_))
                && !matches!(method, Prefill::Order2 | Prefill::Order4);
            if together {
                w.qkv_batch(
                    l,
                    inputs,
                    &mut g.q[..n],
                    &mut g.tiles,
                    matches!(method, Prefill::Pair2 | Prefill::Pair4),
                )?;
            }
            for (i, (residual, input)) in residuals
                .chunks_exact_mut(4 * D)
                .zip(inputs.chunks_exact(D))
                .enumerate()
            {
                match a {
                    AttentionLayer::Linear(linear) if together => linear.projected(
                        w,
                        l,
                        input,
                        &mut self.output,
                        &mut self.proposal,
                        &g.tiles,
                        i,
                    )?,
                    AttentionLayer::Linear(linear) => {
                        linear.step_with(w, l, input, &mut self.output, &mut self.proposal)?
                    }
                    AttentionLayer::Full(attention) => {
                        attention.step(w, l, self.pos + i, input, &mut self.output)?
                    }
                }
                hc::combine(residual, &self.output, gates[i]);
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
        // Each successful layer appended exactly one route per position.
        // Replay the payloads, not digests of the individual positions.
        for (i, &token) in ids.iter().enumerate() {
            for (layer, events) in g.routes.chunks_exact(n).enumerate() {
                events[i].emit(w, layer);
            }
            if let Some(&id) = prefix::IDS.get(self.pos) {
                self.is_header &= id == token;
            }
            self.pos += 1;
        }
        self.valid = true;
        Ok(())
    }
}
