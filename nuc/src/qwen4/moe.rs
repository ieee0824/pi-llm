//! Eight routed experts and one independent shared expert. Only selected
//! expert matrices are touched, including for the last decoder block.
use super::{math, parallel::Lane, Result, Weights, D};
use alloc::{vec, vec::Vec};

const ROUTES: usize = 256;
pub(super) const USED: usize = 8;
pub(super) const INNER: usize = 512;
pub(super) type Selection = [(usize, f32); USED];

pub(super) fn local_silu(w: &impl Weights) -> Option<&Lane> {
    w.work().filter(|r| r.silu()).map(|r| r.local())
}

fn select(scores: &mut [f32; ROUTES], lane: Option<&Lane>) -> Result<[(usize, f32); USED]> {
    if scores.iter().any(|x| !x.is_finite()) {
        return Err("nonfinite router");
    }
    if let Some(lane) = lane {
        math::softmax_batch(lane, scores)?;
    } else {
        math::softmax(scores);
    }
    let mut selected = [(0, -1.0); USED];
    for (id, &p) in scores.iter().enumerate() {
        // Provisional top eight. Resolve ties after the linear scan.
        if p > selected[USED - 1].1 {
            let mut j = USED - 1;
            while j > 0 && p > selected[j - 1].1 {
                selected[j] = selected[j - 1];
                j -= 1;
            }
            selected[j] = (id, p);
        }
    }
    // The common path is already strictly ordered. Reproduce the pinned
    // CPU permutation only for ties within the eight or across the cut.
    let cutoff = selected[USED - 1].1;
    if selected.windows(2).any(|w| w[0].1 == w[1].1)
        || scores.iter().filter(|&&p| p == cutoff).nth(1).is_some()
    {
        selected = super::rank::experts(scores).map(|id| (id, scores[id]));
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

// Shared, sequential and grouped experts use the same rounded SiLU result
// before multiplying by the up projection. The batch owns its SIMD guard.
pub(super) fn silu_up(lane: Option<&Lane>, gate: &mut [f32], up: &[f32]) -> Result<()> {
    debug_assert_eq!(gate.len(), up.len());
    if let Some(lane) = lane {
        math::silu_batch(lane, gate)?;
        for (v, &a) in gate.iter_mut().zip(up) {
            *v *= a;
        }
    } else {
        for (v, &a) in gate.iter_mut().zip(up) {
            *v = math::silu(*v) * a;
        }
    }
    Ok(())
}

/// Keep exactly the two trace payloads used by the UEFI route audit.
pub(super) struct Route {
    ids: [f32; USED],
    probabilities: [f32; USED],
}

impl Route {
    pub(super) fn emit(&self, w: &impl Weights, layer: usize) {
        w.trace(layer, "ffn_moe_topk", &self.ids);
        w.trace(layer, "ffn_moe_weights_norm", &self.probabilities);
    }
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
        self.step_traced(w, l, x, out, |w, event| event.emit(w, l))
    }

    pub(super) fn step_traced<W: Weights>(
        &mut self,
        w: &mut W,
        l: usize,
        x: &[f32],
        out: &mut [f32],
        route: impl FnOnce(&W, Route),
    ) -> Result<()> {
        self.route_traced(w, l, x, out, route)?;
        self.expert(w, l, None, x)?;
        Self::add_shared(w, l, x, out, &self.down)
    }

    pub(super) fn route_traced<W: Weights>(
        &mut self,
        w: &mut W,
        l: usize,
        x: &[f32],
        out: &mut [f32],
        route: impl FnOnce(&W, Route),
    ) -> Result<()> {
        if x.len() != D || out.len() != D {
            return Err("expert dimensions");
        }
        let (ids, event) = Self::choose(w, l, x)?;
        route(w, event);
        if !w.routed(l, &ids, x, out)? {
            out.fill(0.);
            for (id, p) in ids {
                self.expert(w, l, Some(id), x)?;
                for (v, &a) in out.iter_mut().zip(&self.down) {
                    *v += p * a;
                }
            }
        }
        w.trace(l, "ffn_moe_out", out);
        Ok(())
    }

    pub(super) fn choose(w: &mut impl Weights, l: usize, x: &[f32]) -> Result<(Selection, Route)> {
        let mut scores = [0.0; ROUTES];
        w.mv(l, "ffn_gate_inp.weight", 0, x, &mut scores)?;
        w.trace(l, "ffn_moe_logits", &scores);
        let ids = select(&mut scores, local_silu(w))?;
        Ok((
            ids,
            Route {
                ids: ids.map(|(id, _)| id as f32),
                probabilities: ids.map(|(_, p)| p),
            },
        ))
    }

    pub(super) fn add_shared(
        w: &mut impl Weights,
        l: usize,
        x: &[f32],
        out: &mut [f32],
        down: &[f32],
    ) -> Result<()> {
        debug_assert_eq!((x.len(), out.len(), down.len()), (D, D, D));
        w.trace(l, "ffn_shexp", down);
        let mut shared = [0.0];
        w.mv(l, "ffn_gate_inp_shexp.weight", 0, x, &mut shared)?;
        let gate = math::sigmoid(shared[0]);
        for (v, &a) in out.iter_mut().zip(down) {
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
        let shared = id.is_none();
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
        if shared {
            w.projections(l, x, [(gate, &mut self.gate), (up, &mut self.up)])?;
        } else {
            w.mv(l, gate, id, x, &mut self.gate)?;
            w.mv(l, up, id, x, &mut self.up)?;
        }
        silu_up(local_silu(w), &mut self.gate, &self.up)?;
        w.mv(l, down, id, &self.gate, &mut self.down)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::qwen4::{wide_available, Run};

    #[test]
    fn apple_order_and_renormalization() {
        let mut logits = [0.; ROUTES];
        let uniform = select(&mut logits, None).unwrap();
        for (i, t) in uniform.into_iter().enumerate() {
            assert_eq!(t, (if i == 0 { 128 } else { i }, 0.125));
        }
        logits[255] = 2.;
        logits[63] = 1.;
        let s = select(&mut logits, None).unwrap();
        assert_eq!(s.map(|(i, _)| i), [255, 63, 0, 128, 4, 5, 6, 7]);
        assert!((s.iter().map(|(_, p)| *p).sum::<f32>() - 1.).abs() < 2e-7);
        logits[100] = f32::NAN;
        assert!(select(&mut logits, None).is_err());
    }

    #[test]
    fn batched_logits_and_rounded_gate_products_match_every_bit() {
        let run = Run::new("silu", 4, wide_available()).unwrap();
        let local = Some(run.local());
        let mut scores = core::array::from_fn(|i| (i % 37) as f32 / 5. - 3.);
        scores[0] = -100.;
        // More equal maxima than active experts, across vector boundaries.
        for i in [1, 15, 16, 63, 64, 127, 128, 192, 254, 255] {
            scores[i] = 9.;
        }
        let mut batched = scores;
        let expected = select(&mut scores, None).unwrap();
        let actual = select(&mut batched, local).unwrap();
        assert_eq!(actual.map(|(i, _)| i), [255, 128, 1, 15, 16, 192, 127, 64]);
        assert_eq!(
            expected.map(|(_, p)| p.to_bits()),
            actual.map(|(_, p)| p.to_bits())
        );
        assert_eq!(scores.map(f32::to_bits), batched.map(f32::to_bits));
        batched[17] = f32::INFINITY;
        assert_eq!(select(&mut batched, local), Err("nonfinite router"));

        let mut gate: [f32; INNER] = core::array::from_fn(|i| (i as f32 - 257.) / 13.);
        gate[..4].copy_from_slice(&[0., -0., -100., 100.]);
        let up: [f32; INNER] = core::array::from_fn(|i| (i % 47) as f32 / 7. - 3.);
        let mut batched = gate;
        silu_up(None, &mut gate, &up).unwrap();
        silu_up(local, &mut batched, &up).unwrap();
        assert_eq!(gate.map(f32::to_bits), batched.map(f32::to_bits));
        run.validate().unwrap();
    }

    #[derive(Default)]
    struct Stub<'a> {
        called: Vec<usize>,
        batch: Option<Result<()>>,
        run: Option<&'a Run>,
    }
    impl Weights for Stub<'_> {
        fn work(&self) -> Option<&Run> {
            self.run
        }
        fn read(&self, _: usize, _: &str, _: usize, _: &mut [f32]) -> Result<()> {
            Err("no reads")
        }
        fn routed(
            &mut self,
            l: usize,
            ids: &[(usize, f32); USED],
            x: &[f32],
            y: &mut [f32],
        ) -> Result<bool> {
            let Some(result) = self.batch else {
                return Ok(false);
            };
            assert_eq!((l, x.len(), y.len()), (0, D, D));
            assert_eq!(*ids, [128, 1, 2, 3, 4, 5, 6, 7].map(|i| (i, 0.125)));
            self.called.push(257);
            result?;
            y.fill(19.5);
            Ok(true)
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
        let mut w = Stub::default();
        let mut y = [123.; D];
        Moe::new().step(&mut w, 0, &[0.; D], &mut y).unwrap();
        assert_eq!(w.called, [128, 1, 2, 3, 4, 5, 6, 7, 256]);
        assert_eq!(y, [147.5; D]);
    }

    #[test]
    fn local_gate_batches_do_not_dispatch_other_workers() {
        let run = Run::new("silu", 4, wide_available()).unwrap();
        let mut w = Stub {
            run: Some(&run),
            ..Stub::default()
        };
        let mut y = [0.; D];
        let mut moe = Moe::new();
        moe.step(&mut w, 0, &[0.; D], &mut y).unwrap();
        assert_eq!(w.called, [128, 1, 2, 3, 4, 5, 6, 7, 256]);
        assert_eq!(y, [147.5; D]);
        w.called.clear();
        w.batch = Some(Ok(()));
        moe.step(&mut w, 0, &[0.; D], &mut y).unwrap();
        assert_eq!(w.called, [257, 256]);
        assert_eq!(y, [147.5; D]);
        assert_eq!(run.stats().jobs, 0);
        if wide_available() {
            // Two router softmaxes, eight local gates and two shared gates.
            assert_eq!(run.stats().entered, [12, 0, 0, 0]);
        }
        run.validate().unwrap();
    }

    #[test]
    fn batched_experts_keep_the_shared_expert_last_and_propagate_errors() {
        let mut moe = Moe::new();
        let mut w = Stub {
            batch: Some(Err("worker failed")),
            ..Stub::default()
        };
        let mut y = [123.; D];
        assert_eq!(moe.step(&mut w, 0, &[0.; D], &mut y), Err("worker failed"));
        assert_eq!(w.called, [257]);
        assert_eq!(y, [123.; D]);
        w.called.clear();
        w.batch = Some(Ok(()));
        moe.step(&mut w, 0, &[0.; D], &mut y).unwrap();
        assert_eq!(w.called, [257, 256]);
        assert_eq!(y, [147.5; D]);
    }
}
