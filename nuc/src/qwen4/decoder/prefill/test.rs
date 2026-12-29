use super::*;
use core::cell::RefCell;

#[test]
fn schedule_covers_only_unprojected_tokens_and_obeys_header_boundary() {
    for name in [
        "off", "order2", "order4", "reuse2", "reuse4", "pair2", "pair4",
    ] {
        let mode = Prefill::parse(name).unwrap();
        assert_eq!(mode.name(), name);
        for input in (1..=35).chain(2044..=MAX_CTX) {
            for start in [0, prefix::LEN] {
                if start >= input {
                    continue;
                }
                for capture in [false, true] {
                    let mut pos = start;
                    while pos < input - 1 {
                        let step = mode.group(pos, input, capture);
                        assert!(matches!(step, 1 | 2 | 4));
                        assert!(step <= mode.width());
                        assert!(pos + step < input);
                        if capture && pos < prefix::LEN {
                            assert!(pos + step <= prefix::LEN);
                        }
                        pos += step;
                    }
                    assert_eq!(pos, input - 1);
                    for j in pos..pos + 128 {
                        assert_eq!(mode.group(j, input, capture), 1);
                    }
                }
            }
        }
    }
    for bad in ["", "on", "ORDER2", "pair3", "pair4 ", "off off"] {
        assert_eq!(Prefill::parse(bad), None);
    }
    assert_eq!(Prefill::Pair4.group(15, 100, true), 1);
    assert_eq!(Prefill::Pair4.group(13, 100, true), 2);
}

#[test]
fn invalid_requests_rejected_before_accessing_weights() {
    let mut d = Decoder::new();
    for ids in [
        &[][..],
        &[1],
        &[1, 2, 3],
        &[1, 2, 3, 4, 5],
        &[0, VOCAB as u32],
        &[0, 1, 2, u32::MAX],
    ] {
        assert!(d.check_group(ids, Prefill::Pair4).is_err());
    }
    assert!(d.check_group(&[1, 2], Prefill::Off).is_err());
    assert!(d.check_group(&[1, 2, 3, 4], Prefill::Reuse2).is_err());
    d.pos = MAX_CTX - 4;
    d.check_group(&[0; 4], Prefill::Pair4).unwrap();
    d.pos += 1;
    assert!(d.check_group(&[0; 4], Prefill::Order4).is_err());
    d.check_group(&[0; 2], Prefill::Order4).unwrap();
    d.pos = usize::MAX;
    assert!(d.check_group(&[0; 2], Prefill::Order4).is_err());
    assert!(d.valid);
    let run = Run::new("pfast", 4, false).unwrap();
    assert!(!run.supports_prefill());
    run.validate().unwrap();
}

// Nonzero, input-sensitive fixtures run the actual 40 layers, including
// causal history, on machines without the target's wide instructions.
struct Synthetic {
    run: Run,
    routes: RefCell<Vec<(usize, bool, [u32; 8])>>,
    fail: bool,
    calls: usize,
}
impl Synthetic {
    fn new() -> Self {
        Self {
            run: Run::new("pfast", 4, false).unwrap(),
            routes: RefCell::default(),
            fail: false,
            calls: 0,
        }
    }
    fn project(l: usize, x: &[f32], i: usize) -> f32 {
        let a = x[(i * 13 + l + 1) % x.len()];
        a * 0.125 + ((i * 37 + l) % 257) as f32 / 512.0 - 0.25
    }
}

impl Weights for Synthetic {
    fn work(&self) -> Option<&Run> {
        Some(&self.run)
    }
    fn read(&self, _: usize, name: &str, start: usize, y: &mut [f32]) -> Result<()> {
        for (i, v) in y.iter_mut().enumerate() {
            *v = match name {
                "ssm_a" => -0.8,
                "token_embd.weight" | "per_layer_token_embd.weight" => {
                    ((start + 137 * i) % 101) as f32 / 51. - 1.
                }
                "ssm_conv1d.weight" | "ple_conv1d.weight" => (i % 4 + 1) as f32 / 32.,
                _ => 1.,
            };
        }
        Ok(())
    }
    fn mv(&mut self, layer: usize, name: &str, _: usize, x: &[f32], y: &mut [f32]) -> Result<()> {
        if self.fail && layer == 5 && name == "ssm_out.weight" {
            return Err("synthetic interruption");
        }
        for (i, v) in y.iter_mut().enumerate() {
            *v = Self::project(layer, x, i);
        }
        Ok(())
    }
    fn routed(
        &mut self,
        _: usize,
        _: &[(usize, f32); 8],
        x: &[f32],
        y: &mut [f32],
    ) -> Result<bool> {
        for (v, &u) in y.iter_mut().zip(x) {
            *v = u * 0.03125;
        }
        Ok(true)
    }
    fn qkv_batch(
        &mut self,
        layer: usize,
        x: &[f32],
        q: &mut [quant::Input],
        out: &mut [Tile],
        _: bool,
    ) -> Result<()> {
        assert_eq!(q.len() * D, x.len());
        assert_eq!(out.len() * 8, QKVZ);
        for (p, input) in x.chunks_exact(D).enumerate() {
            for (r, tile) in out.iter_mut().enumerate() {
                for i in 0..8 {
                    tile[p][i] = Self::project(layer, input, r * 8 + i);
                }
            }
        }
        self.calls += 1;
        Ok(())
    }
    fn trace(&self, layer: usize, name: &str, v: &[f32]) {
        if matches!(name, "ffn_moe_topk" | "ffn_moe_weights_norm") {
            assert_eq!(v.len(), 8);
            self.routes.borrow_mut().push((
                layer,
                name == "ffn_moe_topk",
                core::array::from_fn(|i| v[i].to_bits()),
            ));
        }
    }
}

#[test]
fn grouped_history_matches_scalar_and_recovers_only_after_reset() {
    let mut d = Decoder::new();
    let mut g = Group::new();
    let mut w = Synthetic::new();
    let tokens = [79, 248046, 91, 8, 176, 5, 9, 81];
    w.fail = true;
    assert_eq!(
        d.prefill(&mut w, &tokens[..4], &mut g, Prefill::Pair4),
        Err("synthetic interruption")
    );
    assert!(w.routes.borrow().is_empty());
    assert!(!d.valid);
    w.fail = false;
    assert!(d
        .prefill(&mut w, &tokens[..4], &mut g, Prefill::Pair4)
        .is_err());
    assert!(d.step(&mut w, 1, true).is_err());
    d.reset();
    for t in &tokens[..7] {
        d.step(&mut w, *t, false).unwrap();
    }
    let expected: Vec<_> = d
        .step(&mut w, tokens[7], true)
        .unwrap()
        .iter()
        .map(|v| v.to_bits())
        .collect();
    let routes = w.routes.take();
    assert_eq!(routes.len(), 8 * LAYERS * 2);
    assert_ne!(routes[..80], routes[80..160]);
    for method in [Prefill::Order4, Prefill::Pair4] {
        d.reset();
        w.calls = 0;
        d.prefill(&mut w, &tokens[..4], &mut g, method).unwrap();
        d.prefill(&mut w, &tokens[4..6], &mut g, method).unwrap();
        assert_eq!(w.calls, if method == Prefill::Order4 { 0 } else { 60 });
        assert!(!d.is_header);
        d.step(&mut w, tokens[6], false).unwrap();
        let scores = d.step(&mut w, tokens[7], true).unwrap();
        assert!(scores
            .iter()
            .map(|v| v.to_bits())
            .eq(expected.iter().copied()));
        assert_eq!(d.pos, 8);
        assert_eq!(w.routes.take(), routes);
    }
    w.run.validate().unwrap();
}
