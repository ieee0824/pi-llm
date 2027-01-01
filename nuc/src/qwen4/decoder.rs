//! Single-sequence, single-token traversal. Every new question must call
//! reset() or restore a matching fixed-header or session checkpoint.
pub(super) mod checkpoint;
pub(super) mod prefill;
pub(super) mod prefix;
pub(super) mod rollback;
use super::{
    attention::Attention,
    gdn::Gdn,
    hc::{self, Hc},
    moe::Moe,
    Result, Weights, D, LAYERS, MAX_CTX, VOCAB,
};
use alloc::{vec, vec::Vec};

enum AttentionLayer {
    Linear(Gdn),
    Full(Attention),
}

pub(super) struct Decoder {
    mixer: Hc,
    proposal: super::gdn::State,
    layers: Vec<AttentionLayer>,
    moe: Moe,
    residual: Vec<f32>,
    input: Vec<f32>,
    output: Vec<f32>,
    logits: Vec<f32>,
    pos: usize,
    valid: bool,
    is_header: bool,
    // Opaque ownership tags for the in-place attention data. A rewind
    // retires later checkpoints even if a branch reaches the same length.
    saved: Vec<u64>,
}

pub(super) fn best_two(scores: &[f32]) -> Result<[u32; 2]> {
    if scores.len() < 2 || scores.len() > VOCAB {
        return Err("score dimensions");
    }
    let mut idx = [usize::MAX; 2];
    let mut top = [f32::NEG_INFINITY; 2];
    for (i, &v) in scores.iter().enumerate() {
        if !v.is_finite() {
            return Err("nonfinite logit");
        }
        if v > top[0] {
            top = [v, top[0]];
            idx = [i, idx[0]];
        } else if v > top[1] {
            top[1] = v;
            idx[1] = i;
        }
    }
    Ok(idx.map(|i| i as u32))
}

impl Decoder {
    pub(super) fn new() -> Self {
        Self {
            mixer: Hc::new(),
            proposal: super::gdn::proposal(),
            layers: (0..LAYERS)
                .map(|i| {
                    if i % 4 == 3 {
                        AttentionLayer::Full(Attention::new())
                    } else {
                        AttentionLayer::Linear(Gdn::new())
                    }
                })
                .collect(),
            moe: Moe::new(),
            residual: vec![0.; 4 * D],
            input: vec![0.; D],
            output: vec![0.; D],
            logits: vec![0.; VOCAB],
            pos: 0,
            valid: true,
            is_header: true,
            saved: vec![0; MAX_CTX / checkpoint::ALIGN],
        }
    }

    pub(super) fn enable_index(&mut self) {
        for layer in &mut self.layers {
            if let AttentionLayer::Full(a) = layer {
                a.index.enabled = true;
            }
        }
    }

    pub(super) fn reset(&mut self) {
        self.saved.fill(0);
        self.pos = 0;
        self.is_header = true;
        self.valid = true;
        self.mixer.reset();
        for a in &mut self.layers {
            match a {
                AttentionLayer::Linear(g) => g.reset(),
                AttentionLayer::Full(g) => g.reset(),
            }
        }
    }

    /// Return the full score vector for requested positions. An interrupted
    /// token may already have changed a subset of caches, so fail closed.
    pub(super) fn step(
        &mut self,
        w: &mut impl Weights,
        token: u32,
        predict: bool,
    ) -> Result<&[f32]> {
        if !self.valid || self.pos >= MAX_CTX || token as usize >= VOCAB {
            return Err("token or context");
        }
        self.valid = false;
        w.read(
            LAYERS,
            "token_embd.weight",
            token as usize * D,
            &mut self.input,
        )?;
        for s in self.residual.chunks_exact_mut(D) {
            s.copy_from_slice(&self.input);
        }
        w.trace(LAYERS, "hc_init", &self.residual);
        let ordered = w.work().is_some_and(|run| run.arith());
        let finite = |v: &[f32]| {
            if ordered {
                super::ordered::finite(v)
            } else {
                v.iter().all(|x| x.is_finite())
            }
        };
        for (l, a) in self.layers.iter_mut().enumerate() {
            if l == 1 {
                self.mixer.ple(w, self.pos, token, &mut self.residual)?;
            }
            let gates = self
                .mixer
                .mix(w, l, false, &self.residual, &mut self.input)?;
            match a {
                AttentionLayer::Linear(g) => {
                    g.step_with(w, l, &self.input, &mut self.output, &mut self.proposal)?
                }
                AttentionLayer::Full(g) => g.step(w, l, self.pos, &self.input, &mut self.output)?,
            }
            hc::combine(&mut self.residual, &self.output, gates);
            w.trace(l, "hc_combine", &self.residual);
            let gates = self
                .mixer
                .mix(w, l, true, &self.residual, &mut self.input)?;
            self.moe.step(w, l, &self.input, &mut self.output)?;
            hc::combine(&mut self.residual, &self.output, gates);
            if !finite(&self.residual) {
                return Err("nonfinite residual");
            }
            w.trace(l, "l_last", &self.residual);
        }
        if predict {
            self.mixer
                .mix(w, LAYERS, false, &self.residual, &mut self.input)?;
            w.mv(LAYERS, "output.weight", 0, &self.input, &mut self.logits)?;
            w.trace(LAYERS, "result_output", &self.logits);
            if !finite(&self.logits) {
                return Err("nonfinite logits");
            }
        }
        if let Some(&id) = prefix::IDS.get(self.pos) {
            self.is_header &= id == token;
        }
        self.pos += 1;
        self.valid = true;
        Ok(if predict { &self.logits } else { &[] })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn rank_and_finite() {
        assert_eq!(best_two(&[-2., -4., -2.]), Ok([0, 2]));
        assert_eq!(best_two(&[3., 4., 5., 4.]), Ok([2, 1]));
        assert!(best_two(&[1., 0., f32::NEG_INFINITY]).is_err());
        assert!(best_two(&[0.]).is_err());
    }
    #[derive(Default)]
    struct Dummy {
        fail: bool,
        projections: usize,
        router: usize,
    }
    impl Weights for Dummy {
        fn read(&self, _: usize, _: &str, _: usize, y: &mut [f32]) -> Result<()> {
            y.fill(0.);
            Ok(())
        }
        fn mv(&mut self, l: usize, n: &str, _: usize, _: &[f32], y: &mut [f32]) -> Result<()> {
            if l == 4 && self.fail {
                return Err("interrupted");
            }
            if n == "output.weight" {
                self.projections += 1;
                assert_eq!(l, LAYERS);
            }
            if n == "ffn_gate_inp.weight" {
                self.router += 1;
            }
            y.fill(0.);
            Ok(())
        }
    }
    #[test]
    fn interrupted_tokens_require_fresh_history() {
        let mut d = Decoder::new();
        let mut w = Dummy {
            fail: true,
            ..Dummy::default()
        };
        assert!(d.step(&mut w, VOCAB as u32, true).is_err());
        assert_eq!(d.step(&mut w, 0, true).unwrap_err(), "interrupted");
        w.fail = false;
        assert!(d.step(&mut w, 0, true).is_err());
        d.reset();
        w.router = 0;
        assert!(d.step(&mut w, 0, false).unwrap().is_empty());
        assert_eq!(w.projections, 0);
        assert_eq!(best_two(d.step(&mut w, 1, true).unwrap()), Ok([0, 1]));
        assert_eq!((w.projections, w.router), (1, 80));
        d.pos = MAX_CTX;
        assert!(d.step(&mut w, 1, true).is_err());
    }
}
