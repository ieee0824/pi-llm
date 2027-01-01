//! Greedy verification processes the last emitted token and one or three
//! proposals. A mismatch still yields one correct next token. Any inputs
//! after that prediction were speculative and must be discarded.

use super::{
    gather, ticks, Decoder, Group, Prefill, Result, Rollback, RoutesOnly, Run, Runtime, Source,
    Tile, Weights, D, LAYERS, MAX, VOCAB,
};
use crate::qwen4::{decoder::best_two, end_token, ordered};
use alloc::vec::Vec;

pub(in crate::qwen4) struct Verification {
    rollback: Rollback,
    tiles: Vec<Tile>,
    logits: Vec<f32>,
    top: [[u32; 2]; MAX],
}

/// Only committed predictions, including the correction or bonus token.
/// Scores for prediction i occupy logits[i * VOCAB..][..VOCAB].
pub struct Verified<'a> {
    pub ids: &'a [[u32; 2]],
    pub logits: &'a [f32],
}

impl Verification {
    pub(super) fn new() -> Result<Self> {
        let mut tiles = Vec::new();
        tiles
            .try_reserve_exact(VOCAB / 8)
            .map_err(|_| "Q4 verify tiles")?;
        tiles.resize(VOCAB / 8, [[0.; 8]; MAX]);
        let mut logits = Vec::new();
        logits
            .try_reserve_exact(MAX * VOCAB)
            .map_err(|_| "Q4 verify logits")?;
        logits.resize(MAX * VOCAB, 0.);
        Ok(Self {
            rollback: Rollback::new()?,
            tiles,
            logits,
            top: [[0; 2]; MAX],
        })
    }
}

impl Runtime {
    /// Reserve all buffers once on the BSP, before dispatching any work.
    pub fn prepare_spec(&mut self) -> Result<()> {
        if self.spec.is_none() {
            self.spec = Some(Verification::new()?);
        }
        Ok(())
    }

    /// Caller limits ids.len() by the remaining generation budget.
    /// Router events are traced here, logits are returned for the caller's
    /// audit. Neither path exposes the rejected suffix.
    pub fn verify_with(
        &mut self,
        src: &impl Source,
        ids: &[u32],
        run: &Run,
    ) -> Result<Verified<'_>> {
        let start = ticks();
        if !run.supports_prefill() || run.seeded() || self.panel_info().is_none() {
            return Err("Q4 verify unavailable");
        }
        let group = self.group.as_mut().ok_or("Q4 prefill workspace")?;
        let spec = self.spec.as_mut().ok_or("Q4 verify workspace")?;
        let source = RoutesOnly(src);
        let mut weights = self.scratch.bind(&source);
        weights.run = Some(run);
        let out = self.decoder.verify(&mut weights, ids, group, spec)?;
        run.record_total(start);
        Ok(out)
    }
}

impl Decoder {
    pub(super) fn verify<'a>(
        &mut self,
        w: &mut impl Weights,
        ids: &[u32],
        g: &mut Group,
        spec: &'a mut Verification,
    ) -> Result<Verified<'a>> {
        let method = Prefill::Mix4;
        self.traverse(w, ids, g, method, Some(&mut spec.rollback))?;
        let n = ids.len();
        let inputs = &mut g.inputs[..n * D];
        // The final HC uses distinct shapes and rounding from layer HC.
        // Preserve its single-position implementation, then share the
        // much larger vocabulary projection in the packed Q8 backend.
        for (r, dst) in g
            .residual
            .chunks_exact(4 * D)
            .zip(inputs.chunks_exact_mut(D))
        {
            self.mixer.mix(w, LAYERS, false, r, dst)?;
        }
        w.q8_batch(
            LAYERS,
            "output.weight",
            inputs,
            &mut g.q[..n],
            &mut spec.tiles,
            method.input_batch(n),
        )?;
        let arith = w.work().is_some_and(Run::arith);
        let mut committed = 0;
        for (i, logits) in spec.logits.chunks_exact_mut(VOCAB).take(n).enumerate() {
            gather(&spec.tiles, i, logits)?;
            let top = if arith {
                if !ordered::finite(logits) {
                    return Err("nonfinite logits");
                }
                ordered::top(logits)?
            } else {
                best_two(logits)?
            };
            spec.top[i] = top;
            committed += 1;
            if end_token(top[0]) || ids.get(i + 1) != Some(&top[0]) {
                break;
            }
        }
        spec.rollback.restore(self, committed, n)?;
        self.publish(w, ids, g, committed);
        Ok(Verified {
            ids: &spec.top[..committed],
            logits: &spec.logits[..committed * VOCAB],
        })
    }
}
