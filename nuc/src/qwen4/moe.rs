//! Eight routed experts and one independent shared expert. Only selected
//! expert matrices are touched, including for the last decoder block.
use super::{math, Result, Weights, D};
use alloc::{vec, vec::Vec};

const ROUTES: usize = 256;
const USED: usize = 8;
const INNER: usize = 512;

fn select(scores: &mut [f32; ROUTES]) -> Result<[(usize, f32); USED]> {
    if scores.iter().any(|x| !x.is_finite()) {
        return Err("nonfinite router");
    }
    math::softmax(scores);
    let mut selected = [(0, -1.0); USED];
    for (id, &p) in scores.iter().enumerate() {
        // Strict ordering makes equal scores prefer the lower expert index.
        if p > selected[USED - 1].1 {
            let mut j = USED - 1;
            while j > 0 && p > selected[j - 1].1 {
                selected[j] = selected[j - 1];
                j -= 1;
            }
            selected[j] = (id, p);
        }
    }
    let sum = selected.iter().map(|(_, p)| *p as f64).sum::<f64>() as f32;
    if !sum.is_finite() || sum <= 0. {
        return Err("bad router normalization");
    }
    for (_, p) in &mut selected {
        *p /= sum;
    }
    Ok(selected)
}

pub(super) struct Moe {
    gate: Vec<f32>,
    up: Vec<f32>,
    down: Vec<f32>,
}

impl Moe {
    pub(super) fn new() -> Self {
        Self {
            gate: vec![0.; INNER],
            up: vec![0.; INNER],
            down: vec![0.; D],
        }
    }

    pub(super) fn step(
        &mut self,
        w: &mut impl Weights,
        l: usize,
        x: &[f32],
        out: &mut [f32],
    ) -> Result<()> {
        if x.len() != D || out.len() != D {
            return Err("expert dimensions");
        }
        let mut scores = [0.0; ROUTES];
        w.mv(l, "ffn_gate_inp.weight", 0, x, &mut scores)?;
        w.trace(l, "ffn_moe_logits", &scores);
        let ids = select(&mut scores)?;
        w.trace(l, "ffn_moe_topk", &ids.map(|(id, _)| id as f32));
        w.trace(l, "ffn_moe_weights_norm", &ids.map(|(_, p)| p));
        out.fill(0.);
        for (id, p) in ids {
            self.expert(w, l, Some(id), x)?;
            for (v, &a) in out.iter_mut().zip(&self.down) {
                *v += p * a;
            }
        }
        w.trace(l, "ffn_moe_out", out);
        self.expert(w, l, None, x)?;
        w.trace(l, "ffn_shexp", &self.down);
        let mut shared = [0.0];
        w.mv(l, "ffn_gate_inp_shexp.weight", 0, x, &mut shared)?;
        let gate = math::sigmoid(shared[0]);
        for (v, &a) in out.iter_mut().zip(&self.down) {
            *v += gate * a;
        }
        w.trace(l, "ffn_out", out);
        Ok(())
    }

    fn expert(
        &mut self,
        w: &mut impl Weights,
        l: usize,
        id: Option<usize>,
        x: &[f32],
    ) -> Result<()> {
        let (id, gate, up, down) = match id {
            Some(i) => (
                i,
                "ffn_gate_exps.weight",
                "ffn_up_exps.weight",
                "ffn_down_exps.weight",
            ),
            None => (
                0,
                "ffn_gate_shexp.weight",
                "ffn_up_shexp.weight",
                "ffn_down_shexp.weight",
            ),
        };
        w.mv(l, gate, id, x, &mut self.gate)?;
        w.mv(l, up, id, x, &mut self.up)?;
        for (v, &a) in self.gate.iter_mut().zip(&self.up) {
            *v = math::silu(*v) * a;
        }
        w.mv(l, down, id, &self.gate, &mut self.down)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn stable_and_renormalized() {
        let mut logits = [0.; ROUTES];
        let uniform = select(&mut logits).unwrap();
        for (i, t) in uniform.into_iter().enumerate() {
            assert_eq!(t, (i, 0.125));
        }
        logits[255] = 2.;
        logits[63] = 1.;
        let s = select(&mut logits).unwrap();
        assert_eq!(s.map(|(i, _)| i), [255, 63, 0, 1, 2, 3, 4, 5]);
        assert!((s.iter().map(|(_, p)| *p).sum::<f32>() - 1.).abs() < 2e-7);
        logits[100] = f32::NAN;
        assert!(select(&mut logits).is_err());
    }

    struct Stub {
        called: Vec<usize>,
    }
    impl Weights for Stub {
        fn read(&self, _: usize, _: &str, _: usize, _: &mut [f32]) -> Result<()> {
            Err("no reads")
        }
        fn mv(&mut self, l: usize, n: &str, i: usize, x: &[f32], y: &mut [f32]) -> Result<()> {
            assert_eq!(l, 0);
            match n {
                "ffn_gate_inp.weight" => y.fill(0.),
                "ffn_gate_inp_shexp.weight" => y.fill(0.),
                "ffn_gate_shexp.weight" | "ffn_gate_exps.weight" => y.fill(-2.),
                "ffn_up_shexp.weight" | "ffn_up_exps.weight" => y.fill(3.),
                "ffn_down_exps.weight" | "ffn_down_shexp.weight" => {
                    assert_eq!(x.len(), INNER);
                    assert!(x.iter().all(|&z| z == math::silu(-2.) * 3.));
                    let idx = if n.contains("shexp") {
                        assert_eq!(i, 0);
                        256
                    } else {
                        i
                    };
                    self.called.push(idx);
                    y.fill(idx as f32);
                }
                _ => return Err("extra expert"),
            }
            Ok(())
        }
    }
    #[test]
    fn shared_gate_and_separate_routed_weights() {
        let mut w = Stub { called: Vec::new() };
        let mut y = [123.; D];
        Moe::new().step(&mut w, 0, &[0.; D], &mut y).unwrap();
        assert_eq!(w.called, [0, 1, 2, 3, 4, 5, 6, 7, 256]);
        assert_eq!(y, [131.5; D]);
    }
}
