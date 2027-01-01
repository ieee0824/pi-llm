//! Group the common expert. Each token keeps its own routed sum,
//! gate scalar and nonlinear activation. Reuse the completed attention
//! buffers instead of adding per-token storage to the decoder.
use super::{gather, Batch, Group, D, Q};
use crate::qwen4::{
    hc::{self, Hc},
    moe::{self, Moe, INNER},
    Result, Weights,
};

// Reuse the head outputs for n routed vectors, n hidden activations,
// and one temporary up/down projection. A group has at least 2 positions.
const _: () = assert!(INNER <= D && 2 * Q >= 2 * (D + INNER) + D);

impl Group {
    pub(super) fn shared_layer(
        &mut self,
        w: &mut impl Weights,
        layer: usize,
        n: usize,
        op: Batch,
        mix: bool,
        mixer: &mut Hc,
        moe: &mut Moe,
    ) -> Result<()> {
        let residuals = &mut self.residual[..n * 4 * D];
        let inputs = &mut self.inputs[..n * D];
        let mut gates = [[0.; 4]; super::PROMPT];
        if mix {
            mixer.mix_many(
                w,
                layer,
                true,
                residuals,
                inputs,
                &mut gates[..n],
                &mut self.heads[..n * 4 * D],
                &mut self.q[..n],
                &mut self.mix_tiles,
            )?;
        }
        let (routed, free) = self.heads.split_at_mut(n * D);
        let (hidden, free) = free.split_at_mut(n * INNER);
        let tmp = &mut free[..D];
        let group = w.work().is_some_and(|r| r.expert_plan.group);
        let mut ids = [[(0, 0.); moe::USED]; super::PROMPT];
        for (i, residual) in residuals.chunks_exact_mut(4 * D).enumerate() {
            let x = &mut inputs[i * D..][..D];
            if !mix {
                gates[i] = mixer.mix(w, layer, true, residual, x)?;
            }
            if group {
                let (selection, event) = Moe::choose(w, layer, x)?;
                ids[i] = selection;
                self.routes.push(event);
            } else {
                moe.route_traced(w, layer, x, &mut routed[i * D..][..D], |_, event| {
                    self.routes.push(event)
                })?;
            }
        }
        if group {
            w.routed_group(layer, &ids[..n], inputs, routed)?;
        }

        let q = &mut self.q[..n];
        let (gate, up) = self.tiles[..2 * INNER / 8].split_at_mut(INNER / 8);
        w.q8_batch(layer, "ffn_gate_shexp.weight", inputs, q, gate, op)?;
        w.q8_batch(layer, "ffn_up_shexp.weight", inputs, q, up, op)?;
        for (i, value) in hidden.chunks_exact_mut(INNER).enumerate() {
            gather(gate, i, value)?;
            gather(up, i, &mut tmp[..INNER])?;
            moe::silu_up(moe::local_silu(w), value, &tmp[..INNER])?;
        }

        // The nonlinear output is a fresh, narrower input. Never reuse
        // the quantized values or scales prepared for gate and up.
        let down = &mut self.tiles[..D / 8];
        w.q8_batch(layer, "ffn_down_shexp.weight", hidden, q, down, Batch::Pair)?;
        for (i, residual) in residuals.chunks_exact_mut(4 * D).enumerate() {
            let out = &mut routed[i * D..][..D];
            gather(down, i, tmp)?;
            Moe::add_shared(w, layer, &inputs[i * D..][..D], out, tmp)?;
            hc::combine(residual, out, gates[i]);
            if residual.iter().any(|v| !v.is_finite()) {
                return Err("nonfinite residual");
            }
        }
        Ok(())
    }
}
