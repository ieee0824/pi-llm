use super::*;
use core::cell::RefCell;

#[test]
fn schedule_covers_only_unprojected_tokens_and_obeys_header_boundary() {
    for name in [
        "off", "order2", "order4", "reuse2", "reuse4", "pair2", "pair4", "qkv4", "proj4", "share4",
        "quad4", "both4", "mixq4", "mixb4", "mix4",
    ] {
        let mode = Prefill::parse(name).unwrap();
        assert_eq!(mode.name(), name);
        for input in (1..=35).chain(2044..=4097).chain(MAX_CTX - 8..=MAX_CTX) {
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
    fail_down: bool,
    fail_mix: bool,
    fail_vocab: bool,
    force_end: bool,
    mixed: [usize; 2],
    calls: usize,
    quads: usize,
}
impl Synthetic {
    fn new() -> Self {
        Self {
            run: Run::new("pfast", 4, false).unwrap(),
            routes: RefCell::default(),
            fail: false,
            fail_down: false,
            fail_mix: false,
            fail_vocab: false,
            force_end: false,
            mixed: [0; 2],
            calls: 0,
            quads: 0,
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
        if self.fail_down && layer == 16 && name == "ffn_down_shexp.weight" {
            return Err("interrupted shared projection");
        }
        if self.fail && layer == 5 && name == "ssm_out.weight" {
            return Err("synthetic interruption");
        }
        for (i, v) in y.iter_mut().enumerate() {
            // Use distinct maps even when the shapes are the same.
            let offset = match name {
                "attn_k.weight" => 7,
                "attn_v.weight" => 13,
                "ffn_gate_shexp.weight" => 17,
                "ffn_up_shexp.weight" => 19,
                "ffn_down_shexp.weight" => 23,
                _ => 0,
            };
            *v = Self::project(layer + offset, x, i);
        }
        if name == "output.weight" && self.force_end {
            y[248046] = 1000.;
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
    fn hc_batch(
        &mut self,
        layer: usize,
        name: &str,
        x: &[f32],
        q: &mut [quant::Input],
        work: &mut [Tile],
    ) -> Result<()> {
        let ffn = name.starts_with("hc_ffn_");
        let down = name.ends_with("down_inject.weight");
        if self.fail_mix && layer == 1 && ffn && !down {
            return Err("interrupted HC projection");
        }
        let (cols, rows) = if down { (4 * D, 260) } else { (256, 4 * D) };
        assert_eq!(q.len() * cols, x.len());
        let mut y = vec![0.; rows];
        for (p, input) in x.chunks_exact(cols).enumerate() {
            self.mv(layer, name, 0, input, &mut y)?;
            for (tile, row) in work.iter_mut().zip(y.chunks(8)) {
                tile[p][..row.len()].copy_from_slice(row);
            }
        }
        self.mixed[ffn as usize] += 1;
        Ok(())
    }
    fn q8_batch<const N: usize>(
        &mut self,
        layer: usize,
        name: &str,
        x: &[f32],
        q: &mut [quant::Input],
        out: &mut [Tile<N>],
        op: Batch,
    ) -> Result<()> {
        let (cols, rows) = match name {
            "output.weight" => {
                assert_eq!(layer, LAYERS);
                assert_eq!(
                    op,
                    if q.len() == 2 {
                        Batch::Pair
                    } else {
                        Batch::Quad
                    }
                );
                if self.fail_vocab {
                    return Err("interrupted vocabulary projection");
                }
                (D, VOCAB)
            }
            "attn_qkv_gate.weight" => (D, QKVZ),
            "attn_q.weight" => (D, 2 * Q),
            "attn_k.weight" | "attn_v.weight" => (D, KV),
            "ssm_out.weight" | "attn_output.weight" => (Q, D),
            "ffn_down_shexp.weight" => (crate::qwen4::moe::INNER, D),
            "ffn_gate_shexp.weight" | "ffn_up_shexp.weight" => (D, crate::qwen4::moe::INNER),
            _ => panic!("unexpected projection"),
        };
        if op == Batch::Quad {
            assert_eq!(cols, D);
            assert!(matches!(q.len(), 4 | 8 | 16));
            self.quads += 1;
        }
        assert_eq!(q.len() * cols, x.len());
        assert_eq!(out.len() * 8, rows);
        let mut y = vec![0.; rows];
        for (p, input) in x.chunks_exact(cols).enumerate() {
            self.mv(layer, name, 0, input, &mut y)?;
            for (tile, row) in out.iter_mut().zip(y.chunks_exact(8)) {
                tile[p].copy_from_slice(row);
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
fn verified_prefix_preserves_routes_scores_and_next_scalar_step() {
    use crate::qwen4::{decoder::best_two, end_token};
    // Alternating widths, every possible rejection offset, and a final
    // scalar step. Reuse one workspace throughout, including after a reset.
    let schedule = [(4, 1), (2, 2), (4, 3), (4, 2), (2, 1), (4, 4)];
    let length = 1 + schedule.iter().map(|&(_, k)| k).sum::<usize>();
    let mut d = Decoder::new();
    let mut g = Group::new();
    let mut spec = Verification::new().unwrap();
    let mut w = Synthetic::new();
    let mut tokens = vec![79];
    let mut expected = Vec::new();
    let mut top = Vec::new();
    d.enable_index();
    for i in 0..length {
        let logits = d.step(&mut w, tokens[i], true).unwrap();
        let pair = best_two(logits).unwrap();
        assert!(!end_token(pair[0]));
        top.push(pair);
        tokens.push(pair[0]);
        expected.extend(logits.iter().map(|v| v.to_bits()));
    }
    let routes = w.routes.take();
    d.reset();
    d.enable_index();
    let mut pos = 0;
    for (n, k) in schedule {
        let mut ids = [248044; MAX];
        ids[..k].copy_from_slice(&tokens[pos..pos + k]);
        // A proposed EOS is intentionally wrong after the matching prefix.
        let y = d.verify(&mut w, &ids[..n], &mut g, &mut spec).unwrap();
        assert_eq!(y.ids, &top[pos..pos + k]);
        assert!(y
            .logits
            .iter()
            .map(|v| v.to_bits())
            .eq(expected[pos * VOCAB..(pos + k) * VOCAB].iter().copied()));
        pos += k;
        assert_eq!(d.pos, pos);
        assert_eq!(w.routes.borrow().len(), pos * LAYERS * 2);
    }
    let logits = d.step(&mut w, tokens[pos], true).unwrap();
    assert!(logits
        .iter()
        .map(|v| v.to_bits())
        .eq(expected[pos * VOCAB..].iter().copied()));
    assert_eq!(w.routes.take(), routes);

    // Matching an end marker must not cause publication of another token.
    w.force_end = true;
    let ids = [17, 248046, 248046, 248046];
    let y = d.verify(&mut w, &ids, &mut g, &mut spec).unwrap();
    assert_eq!(y.ids.len(), 1);
    assert_eq!(y.ids[0][0], 248046);
    assert_eq!(y.logits.len(), VOCAB);
    assert_eq!(w.routes.take().len(), 2 * LAYERS);

    w.fail_vocab = true;
    assert!(matches!(
        d.verify(&mut w, &ids, &mut g, &mut spec),
        Err("interrupted vocabulary projection")
    ));
    assert!(w.routes.borrow().is_empty());
    assert!(d.step(&mut w, 77, true).is_err());
    assert!(!d.valid);
    w.run.validate().unwrap();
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
    d.reset();
    assert_eq!(
        d.prefill(&mut w, &tokens[..4], &mut g, Prefill::Proj4),
        Err("synthetic interruption")
    );
    assert!(w.routes.borrow().is_empty());
    assert!(!d.valid);
    w.fail = false;
    w.fail_down = true;
    d.reset();
    assert_eq!(
        d.prefill(&mut w, &tokens[..4], &mut g, Prefill::Both4),
        Err("interrupted shared projection")
    );
    assert!(w.routes.borrow().is_empty());
    assert!(!d.valid);
    w.fail_down = false;
    assert!(d
        .prefill(&mut w, &tokens[..4], &mut g, Prefill::Pair4)
        .is_err());
    assert!(d.step(&mut w, 1, true).is_err());
    d.reset();
    w.fail_mix = true;
    assert_eq!(
        d.prefill(&mut w, &tokens[..4], &mut g, Prefill::Mix4),
        Err("interrupted HC projection")
    );
    assert!(!d.valid);
    assert!(w.routes.borrow().is_empty());
    assert!(d.step(&mut w, 1, true).is_err());
    w.fail_mix = false;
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
    for (method, count, quads) in [
        (Prefill::Order4, 0, 0),
        (Prefill::Pair4, 60, 0),
        (Prefill::Qkv4, 120, 0),
        (Prefill::Proj4, 200, 0),
        (Prefill::Share4, 440, 0),
        (Prefill::Quad4, 200, 60),
        (Prefill::Both4, 440, 140),
        (Prefill::MixQ4, 440, 140),
        (Prefill::MixB4, 440, 140),
        (Prefill::Mix4, 440, 140),
    ] {
        d.reset();
        w.mixed = [0; 2];
        w.calls = 0;
        w.quads = 0;
        d.prefill(&mut w, &tokens[..4], &mut g, method).unwrap();
        d.prefill(&mut w, &tokens[4..6], &mut g, method).unwrap();
        assert_eq!((w.calls, w.quads), (count, quads));
        assert_eq!(
            w.mixed,
            [false, true].map(|f| if method.mixer(f) { 160 } else { 0 })
        );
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

#[test]
fn indexed_session_survives_budget_changes_but_not_a_standalone_reset() {
    use crate::qwen4::{Checkpoint, Question};

    let mut rt = Runtime::new(false).unwrap();
    let mut w = Synthetic::new();
    let mut g = Group::new();
    let mut saved = Checkpoint::new().unwrap();
    let mut q = Question {
        tokens: vec![23; 1029],
        limit: 1023,
        scores: false,
    };
    let check_index = |rt: &Runtime, enabled| {
        for layer in &rt.decoder.layers {
            if let AttentionLayer::Full(a) = layer {
                assert_eq!(a.index.enabled, enabled);
            }
        }
    };

    assert!(!q.needs_index());
    rt.reset_indexed();
    check_index(&rt, true);
    for chunk in q.tokens[..32].chunks_exact(4) {
        rt.decoder
            .prefill(&mut w, chunk, &mut g, Prefill::Mix4)
            .unwrap();
    }
    saved.capture(&mut rt, &q.tokens, 32).unwrap();
    for limit in [1024, 1023] {
        q.limit = limit;
        assert_eq!(q.needs_index(), limit == 1024);
        rt.decoder.step(&mut w, q.tokens[32], false).unwrap();
        saved.restore(&mut rt, &q.tokens).unwrap();
        assert_eq!(rt.decoder.pos, 32);
        check_index(&rt, true);
    }
    rt.reset_for(&q);
    check_index(&rt, false);
    assert!(saved.restore(&mut rt, &q.tokens).is_err());
    q.limit = 1024;
    rt.reset_for(&q);
    check_index(&rt, true);
    assert!(saved.restore(&mut rt, &q.tokens).is_err());
    w.run.validate().unwrap();
}

#[test]
fn session_branch_reuses_live_kv_and_retires_later_states() {
    use crate::qwen4::Checkpoint;
    let mut d = Decoder::new();
    let mut g = Group::new();
    let mut w = Synthetic::new();
    let mut earlier = Checkpoint::new().unwrap();
    let mut later = Checkpoint::new().unwrap();
    let mut ids: [u32; 49] = core::array::from_fn(|i| (i * 17 + 1) as u32);
    ids[31] = 248_044;
    let project = |d: &mut Decoder, w: &mut Synthetic| {
        w.routes.borrow_mut().clear();
        let y = d
            .step(w, 53, true)
            .unwrap()
            .iter()
            .map(|x| x.to_bits())
            .collect::<Vec<_>>();
        (y, w.routes.take())
    };
    // Force pooled-index construction from the very first position.
    d.enable_index();
    for chunk in ids[..32].chunks_exact(4) {
        d.prefill(&mut w, chunk, &mut g, Prefill::Mix4).unwrap();
    }
    earlier.save(&mut d, &ids, 32).unwrap();
    assert_eq!(earlier.position(), 32);
    let expected = project(&mut d, &mut w);
    assert!(earlier.resume(&mut d, &ids[..32]).is_err());
    let mut different = ids;
    different[30] += 1;
    assert!(earlier.resume(&mut d, &different).is_err());
    earlier.resume(&mut d, &ids).unwrap();
    assert_eq!(project(&mut d, &mut w), expected);
    earlier.resume(&mut d, &ids).unwrap();
    for chunk in ids[32..48].chunks_exact(4) {
        d.prefill(&mut w, chunk, &mut g, Prefill::Mix4).unwrap();
    }
    later.save(&mut d, &ids, 48).unwrap();
    let expected = project(&mut d, &mut w);
    later.resume(&mut d, &ids).unwrap();
    assert_eq!(project(&mut d, &mut w), expected);
    earlier.resume(&mut d, &ids).unwrap();
    ids[33] += 1;
    for chunk in ids[32..48].chunks_exact(4) {
        d.prefill(&mut w, chunk, &mut g, Prefill::Mix4).unwrap();
    }
    assert!(later.resume(&mut d, &ids).is_err());
    assert_eq!(d.pos, 48);
    earlier.resume(&mut d, &ids).unwrap();
    w.fail = true;
    assert!(d
        .prefill(&mut w, &ids[32..36], &mut g, Prefill::Mix4)
        .is_err());
    assert!(earlier.resume(&mut d, &ids).is_err());
    w.run.validate().unwrap();
}

#[test]
fn prompt_groups_stop_at_capture_boundaries_and_preserve_the_tail() {
    use crate::qwen4::InputPlan;
    for name in ["4 0", "8 63", "16 63"] {
        let plan = InputPlan::parse(name).unwrap();
        for input in (1..100).chain(2047..2067).chain(MAX_CTX - 31..=MAX_CTX) {
            for start in [0, 16, 32, 2048] {
                if start >= input {
                    continue;
                }
                let mut pos = start;
                let mut groups = [0; 2];
                while pos + 1 < input {
                    let n = Prefill::Mix4.input_group(pos, input, true, plan);
                    assert!(matches!(n, 1 | 2 | 4 | 8 | 16));
                    assert!(n <= plan.width() && pos + n < input);
                    assert_eq!(pos / 16, (pos + n - 1) / 16);
                    groups[0] += usize::from(n == 2);
                    groups[1] += n / 4;
                    pos += n;
                }
                assert_eq!(
                    groups,
                    [(input - 1 - start) % 4 / 2, (input - 1 - start) / 4]
                );
                assert_eq!(Prefill::Mix4.input_group(pos, input, false, plan), 1);
                assert!(Prefill::Both4.input_group(start, input, false, plan) <= 4);
            }
        }
    }
}

#[test]
fn wide_prompt_preserves_each_route_and_every_logit() {
    let mut d = Decoder::new();
    let mut g = Group::new();
    let mut w = Synthetic::new();
    let ids: [u32; 25] = core::array::from_fn(|i| ((i * 137 + 11) % 751) as u32);
    for &id in &ids[..24] {
        d.step(&mut w, id, false).unwrap();
    }
    let scores: Vec<_> = d
        .step(&mut w, ids[24], true)
        .unwrap()
        .iter()
        .map(|v| v.to_bits())
        .collect();
    let routes = w.routes.take();
    for pattern in [[16, 8], [8, 16]] {
        d.reset();
        let mut pos = 0;
        for n in pattern {
            d.prefill(&mut w, &ids[pos..pos + n], &mut g, Prefill::Mix4)
                .unwrap();
            pos += n;
        }
        assert!(d
            .step(&mut w, ids[pos], true)
            .unwrap()
            .iter()
            .map(|v| v.to_bits())
            .eq(scores.iter().copied()));
        assert_eq!(w.routes.take(), routes);
    }
    d.reset();
    assert!(d
        .verify(&mut w, &ids[..8], &mut g, &mut Verification::new().unwrap())
        .is_err());
    assert!(d.valid && d.pos == 0);
    w.run.validate().unwrap();
}
