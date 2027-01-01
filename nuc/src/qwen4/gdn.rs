//! One Qwen4-35B-A3B linear attention layer, one sequence, one position.
//! GGUF layout and recurrence follow llama.cpp e7cf044 (conversion/qwen.py,
//! src/models/{qwen4exp.cpp,models.h}, ggml-cpu/ops.cpp). The caller handles
//! the hyper-connection and residual. Both state kernels use the same
//! 16-lane FMA and horizontal reduction order.

use super::{
    math,
    parallel::{ticks, Lane, Run},
    Result, Weights, D,
};
use alloc::{vec, vec::Vec};

mod check;
#[cfg(target_arch = "x86_64")]
mod wide;

const HEAD: usize = 128;
const N_KEY: usize = 16;
const N_VALUE: usize = 32;
const KEYS: usize = N_KEY * HEAD;
pub(super) const VALUES: usize = N_VALUE * HEAD;
use super::decoder::prefill::{gather, Destination};
const CHANNELS: usize = 2 * KEYS + VALUES;
pub(super) const QKVZ: usize = CHANNELS + VALUES;
const HEAD_STATE: usize = HEAD * HEAD;
const STATE: usize = N_VALUE * HEAD_STATE;
const EPS: f32 = 1e-6;

/// Keep the allocation and the aligned logical view together when
/// swapping a complete state. Only the logical view enters checkpoints.
pub(super) struct State {
    storage: Vec<f32>,
    skip: usize,
}
impl State {
    fn new(n: usize) -> Self {
        Self::aligned(vec![0.; n + 15], n)
    }
    fn try_new(n: usize) -> Result<Self> {
        let mut storage = Vec::new();
        storage
            .try_reserve_exact(n + 15)
            .map_err(|_| "GDN state allocation")?;
        storage.resize(n + 15, 0.);
        Ok(Self::aligned(storage, n))
    }
    fn aligned(mut storage: Vec<f32>, n: usize) -> Self {
        let skip = storage.as_ptr().align_offset(64);
        assert!(skip <= 15);
        storage.truncate(n + skip);
        Self { storage, skip }
    }
}
impl core::ops::Deref for State {
    type Target = [f32];
    fn deref(&self) -> &[f32] {
        &self.storage[self.skip..]
    }
}
impl core::ops::DerefMut for State {
    fn deref_mut(&mut self) -> &mut [f32] {
        &mut self.storage[self.skip..]
    }
}

/// A single proposal buffer can serve all 30 sequential layers.
pub(super) fn proposal() -> State {
    State::new(STATE)
}

pub(super) fn probe(run: &Run) -> Result<u64> {
    check::probe(run)
}

pub(super) struct Gdn {
    // State is indexed [value head][value lane][key lane].
    state: State,
    // Per-channel, oldest first. Only raw Q/K/V projections enter the history.
    history: Vec<[f32; 3]>,

    // Reused scratch. No allocation per step.
    qkvz: Vec<f32>,
    kernel: Vec<f32>,
    filtered: Vec<f32>,
    delta: Vec<f32>,
    heads: Vec<f32>,
}

/// One possible stopping point inside a verified group. The 2 MiB state
/// remains live until the *next* position swaps it into the proposal.
/// Only the 3-sample convolution window needs copying at this position.
pub(super) struct Rewind {
    state: State,
    history: Vec<[f32; 3]>,
}

impl Rewind {
    pub(super) fn new() -> Result<Self> {
        let mut history = Vec::new();
        history
            .try_reserve_exact(CHANNELS)
            .map_err(|_| "GDN rewind allocation")?;
        history.resize(CHANNELS, [0.; 3]);
        Ok(Self {
            state: State::try_new(STATE)?,
            history,
        })
    }

    pub(super) fn save_window(&mut self, layer: &Gdn) {
        self.history.copy_from_slice(&layer.history);
    }

    pub(super) fn take_previous(&mut self, proposal: &mut State) {
        core::mem::swap(&mut self.state, proposal);
    }

    pub(super) fn restore(&mut self, layer: &mut Gdn) {
        core::mem::swap(&mut self.state, &mut layer.state);
        core::mem::swap(&mut self.history, &mut layer.history);
    }
}

// Match build_gdn_l2_norm: RMS with eps / HEAD, then a separate head scale.
// This gives x / sqrt(sum(x^2) + eps), including for very small projections.
fn normalize_qk(x: &mut [f32], scale: f32) {
    for h in x.chunks_exact_mut(HEAD) {
        let sum = h.iter().map(|&v| (v * v) as f64).sum::<f64>();
        let inv_rms = 1.0 / math::sqrt((sum / HEAD as f64) as f32 + EPS / HEAD as f32);
        for v in h {
            *v = (*v * inv_rms) * scale;
        }
    }
}

// A lane owns whole heads, so every RMS reduction retains its original
// order. Z still belongs to the input projection and must stay read-only.
fn gate_heads(
    heads: &mut [f32],
    first: usize,
    z: &[f32],
    norm: &[f32],
    vector: Option<&Lane>,
) -> Result<()> {
    let z = &z[first * HEAD..][..heads.len()];
    for (head, zh) in heads.chunks_exact_mut(HEAD).zip(z.chunks_exact(HEAD)) {
        math::rms(head, norm);
        if let Some(lane) = vector {
            let mut gates = [0.; HEAD];
            gates.copy_from_slice(zh);
            math::sigmoid_batch(lane, &mut gates)?;
            for (dst, &gate) in head.iter_mut().zip(&gates) {
                *dst *= gate;
            }
        } else {
            for (dst, &gate) in head.iter_mut().zip(zh) {
                *dst *= math::sigmoid(gate);
            }
        }
    }
    Ok(())
}

fn convolve(history: &[[f32; 3]], current: &[f32], kernel: &[f32], out: &mut [f32]) {
    for (i, sample) in out.iter_mut().enumerate() {
        let w = &kernel[4 * i..4 * i + 4];
        let [a, b, c] = history[i];
        // The reference rounds each convolution product before the sum.
        *sample = a * w[0] + b * w[1] + c * w[2] + current[i] * w[3];
    }
}

fn remember(history: &mut [[f32; 3]], current: &[f32]) {
    for (h, &x) in history.iter_mut().zip(current) {
        *h = [h[1], h[2], x];
    }
}

// The converter tiles the V heads (and their gates and output columns).
// In this GGUF, both V[h] and V[h+16] use Q[h], K[h].
fn paired(x: &[f32], h: usize) -> &[f32] {
    let start = (h % N_KEY) * HEAD;
    &x[start..start + HEAD]
}

#[inline]
fn updated(s: f32, decay: f32, k: f32, delta: f32) -> f32 {
    math::fma(k, delta, s * decay)
}

// Project a proposed state row without overwriting the committed sequence.
// Preserve the f32 evaluation order: decay before prediction, update before
// readout. Factoring decay outside the dot product changes rounding.
fn propose(row: &[f32], q: &[f32], k: &[f32], v: f32, beta: f32, decay: f32) -> (f32, f32) {
    let mut scaled = [0.; HEAD];
    let len = row.len();
    for (d, &s) in scaled.iter_mut().zip(row) {
        *d = s * decay;
    }
    let delta = (v - math::dot(&scaled[..len], k)) * beta;
    for (s, &ki) in scaled.iter_mut().zip(k) {
        *s = math::fma(ki, delta, *s);
    }
    (delta, math::dot(&scaled[..len], q))
}

struct Input<'a> {
    q: &'a [f32],
    k: &'a [f32],
    v: &'a [f32],
    beta: &'a [f32],
    decay: &'a [f32],
    scale: f32,
}

impl Input<'_> {
    // Baseline: retain only the correction until output projection succeeds.
    fn original(&self, state: &[f32], delta: &mut [f32], heads: &mut [f32]) {
        for (h, head) in heads.chunks_exact_mut(HEAD).enumerate() {
            let (q, k) = (paired(self.q, h), paired(self.k, h));
            for (j, dst) in head.iter_mut().enumerate() {
                let lane = h * HEAD + j;
                let row = &state[lane * HEAD..(lane + 1) * HEAD];
                let (d, y) = propose(row, q, k, self.v[lane], self.beta[h], self.decay[h]);
                delta[lane] = d;
                *dst = y * self.scale;
            }
        }
    }

    fn reapply(&self, state: &mut [f32], delta: &[f32]) {
        for (lane, row) in state.chunks_exact_mut(HEAD).enumerate() {
            let h = lane / HEAD;
            for (s, &ki) in row.iter_mut().zip(paired(self.k, h)) {
                *s = updated(*s, self.decay[h], ki, delta[lane]);
            }
        }
    }

    // Compute each proposed row once. The scratch contents may be from
    // another layer or a previously interrupted projection.
    fn scalar_head(&self, h: usize, old: &[f32], next: &mut [f32], head: &mut [f32]) {
        let (q, k) = (paired(self.q, h), paired(self.k, h));
        for (j, (row, dst)) in old
            .chunks_exact(HEAD)
            .zip(next.chunks_exact_mut(HEAD))
            .enumerate()
        {
            for (x, &s) in dst.iter_mut().zip(row) {
                *x = s * self.decay[h];
            }
            let d = (self.v[h * HEAD + j] - math::dot(dst, k)) * self.beta[h];
            for (x, &ki) in dst.iter_mut().zip(k) {
                *x = math::fma(ki, d, *x);
            }
            head[j] = math::dot(dst, q) * self.scale;
        }
    }

    fn stage(
        &self,
        run: &Run,
        state: &[f32],
        next: &mut [f32],
        heads: &mut [f32],
        stream: bool,
    ) -> Result<()> {
        if stream && (next.as_ptr().align_offset(64) != 0 || !run.simd()) {
            return Err("GDN streaming state");
        }
        if state.len() != STATE || next.len() != STATE || heads.len() != VALUES {
            return Err("GDN state dimensions");
        }
        #[cfg(target_arch = "x86_64")]
        let simd = run.simd();
        // Only immutable inputs and two disjoint output ranges reach the APs.
        // Each guard covers one 64 KiB head. Join outside the guard.
        run.split2(
            next,
            HEAD_STATE,
            heads,
            HEAD,
            |_lane, first, rows, outputs| {
                for (i, (dst, head)) in rows
                    .chunks_exact_mut(HEAD_STATE)
                    .zip(outputs.chunks_exact_mut(HEAD))
                    .enumerate()
                {
                    let h = first + i;
                    let old = &state[h * HEAD_STATE..(h + 1) * HEAD_STATE];
                    #[cfg(target_arch = "x86_64")]
                    if simd {
                        // SAFETY: Run checks the wide ISA and the guard enables
                        // and restores the vector state on this logical CPU.
                        _lane.guard(|| unsafe {
                            if stream {
                                wide::update::<true>(self, h, old, dst, head)
                            } else {
                                wide::update::<false>(self, h, old, dst, head)
                            }
                        })?;
                        continue;
                    }
                    self.scalar_head(h, old, dst, head);
                }
                Ok(())
            },
        )
    }
}

impl Gdn {
    pub(super) fn new() -> Self {
        Self {
            state: proposal(),
            history: vec![[0.0; 3]; CHANNELS],
            qkvz: vec![0.0; CHANNELS + VALUES],
            kernel: vec![0.0; CHANNELS * 4],
            filtered: vec![0.0; CHANNELS],
            delta: vec![0.0; VALUES],
            heads: vec![0.0; VALUES],
        }
    }

    pub(super) fn template(&mut self, copy: &mut super::decoder::prefix::History) -> Result<()> {
        copy.block(&mut self.state)?;
        copy.block(self.history.as_flattened_mut())
    }

    pub(super) fn reset(&mut self) {
        self.state.fill(0.0);
        self.history.fill([0.0; 3]);
    }

    pub(super) fn step(
        &mut self,
        w: &mut impl Weights,
        layer: usize,
        x: &[f32],
        out: &mut [f32],
    ) -> Result<()> {
        self.compute(w, layer, x, out, None)
    }

    pub(super) fn step_with(
        &mut self,
        w: &mut impl Weights,
        layer: usize,
        x: &[f32],
        out: &mut [f32],
        proposal: &mut State,
    ) -> Result<()> {
        if w.work().is_some_and(|run| run.gdn()) {
            self.compute(w, layer, x, out, Some(proposal))
        } else {
            self.step(w, layer, x, out)
        }
    }

    fn compute(
        &mut self,
        w: &mut impl Weights,
        layer: usize,
        x: &[f32],
        out: &mut [f32],
        next: Option<&mut State>,
    ) -> Result<()> {
        if x.len() != D || out.len() != D {
            return Err("GDN input and output must each have 2048 elements");
        }

        // Concatenation is by projection, not by head. Z bypasses convolution.
        w.mv(layer, "attn_qkv_gate.weight", 0, x, &mut self.qkvz)?;
        self.after_projection(w, layer, x, Destination::Output(out), next, true)
    }

    /// Histories stay sequential even if both projections are batched.
    pub(super) fn projected(
        &mut self,
        w: &mut impl Weights,
        layer: usize,
        x: &[f32],
        out: Destination<'_>,
        proposal: &mut State,
        tiles: &[super::decoder::prefill::PromptTile],
        position: usize,
    ) -> Result<()> {
        if x.len() != D || !out.valid() || !w.work().is_some_and(Run::gdn) {
            return Err("GDN projected input");
        }
        gather(tiles, position, &mut self.qkvz)?;
        self.after_projection(w, layer, x, out, Some(proposal), false)
    }

    fn after_projection(
        &mut self,
        w: &mut impl Weights,
        layer: usize,
        x: &[f32],
        out: Destination<'_>,
        mut next: Option<&mut State>,
        single: bool,
    ) -> Result<()> {
        w.trace(layer, "linear_attn_qkvz", &self.qkvz);
        let (qkv, z) = self.qkvz.split_at(CHANNELS);
        let mut ba = [0.0; 2 * N_VALUE];
        w.mv(layer, "ssm_beta_alpha.weight", 0, x, &mut ba)?;
        w.trace(layer, "beta_alpha", &ba);
        let (beta, alpha) = ba.split_at_mut(N_VALUE);
        let mut dt = [0.0; N_VALUE];
        let mut gate = [0.0; N_VALUE];
        let mut norm = [0.0; HEAD];
        w.read(layer, "ssm_dt.bias", 0, &mut dt)?;
        w.read(layer, "ssm_a", 0, &mut gate)?;
        w.read(layer, "ssm_norm.weight", 0, &mut norm)?;
        w.read(layer, "ssm_conv1d.weight", 0, &mut self.kernel)?;
        for h in 0..N_VALUE {
            beta[h] = math::sigmoid(beta[h]);
            // ssm_a already contains -exp(A_log) in the converted weights.
            gate[h] *= math::softplus(alpha[h] + dt[h]);
        }
        w.trace(layer, "beta_sigmoid", beta);
        w.trace(layer, "gate", &gate);
        let decay = gate.map(math::exp);

        convolve(&self.history, qkv, &self.kernel, &mut self.filtered);
        w.trace(layer, "conv_output_raw", &self.filtered);
        if let Some(run) = w.work().filter(|r| r.silu()) {
            run.split(&mut self.filtered, 16, |lane, _, dst| {
                math::silu_batch(lane, dst)
            })?;
        } else {
            for v in &mut self.filtered {
                *v = math::silu(*v);
            }
        }
        w.trace(layer, "conv_output_silu", &self.filtered);
        let (q, kv) = self.filtered.split_at_mut(KEYS);
        let (k, v) = kv.split_at_mut(KEYS);
        let scale = 1.0 / math::sqrt(HEAD as f32);
        normalize_qk(q, scale);
        normalize_qk(k, scale);
        w.trace(layer, "q_conv_predelta", q);
        w.trace(layer, "k_conv_predelta", k);
        w.trace(layer, "v_conv_predelta", v);

        let input = Input {
            q,
            k,
            v,
            beta,
            decay: &decay,
            scale,
        };
        let run = w.work();
        let timing = run.map(|r| (r, ticks()));
        if let Some(dst) = next.as_deref_mut() {
            input.stage(
                run.ok_or("GDN run missing")?,
                &self.state,
                dst,
                &mut self.heads,
                single && run.is_some_and(Run::stream_gdn),
            )?;
        } else {
            input.original(&self.state, &mut self.delta, &mut self.heads);
        }
        if let Some((r, t0)) = timing {
            r.record_gdn(t0);
        }
        w.trace(layer, "attn_output", &self.heads);
        // Qwen4 uses sigmoid here, independently of the convolution SiLU.
        if let Some(run) = w.work().filter(|r| r.gates()) {
            let vector = run.vector_gate();
            run.split(&mut self.heads, HEAD, |lane, first, dst| {
                gate_heads(dst, first, z, &norm, vector.then_some(lane))
            })?;
        } else {
            gate_heads(&mut self.heads, 0, z, &norm, None)?;
        }
        w.trace(layer, "final_output", &self.heads);
        match out {
            Destination::Output(out) => {
                w.mv(layer, "ssm_out.weight", 0, &self.heads, out)?;
                w.trace(layer, "linear_attn_out", out);
            }
            Destination::Heads(dst) => dst.copy_from_slice(&self.heads),
        }

        // Single positions commit after projection. With deferred output
        // the enclosing group remains invalid until the projection succeeds.
        let timing = w.work().map(|r| (r, ticks()));
        if let Some(dst) = next {
            core::mem::swap(&mut self.state, dst);
        } else {
            input.reapply(&mut self.state, &self.delta);
        }
        if let Some((run, t0)) = timing {
            run.record_gdn(t0);
        }
        remember(&mut self.history, qkv);
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn rewind_rotates_aligned_states_and_restores_matching_convolution() {
        let mut layer = Gdn::new();
        let mut next = proposal();
        let mut saved = Rewind::new().unwrap();
        for i in 1..=5 {
            let sample = [i as f32, -0.0, -(i as f32)];
            layer.history.fill(sample);
            layer.state[STATE - 1] = sample[0];
            let wanted = layer.state.as_ptr();
            saved.save_window(&layer);
            // projected() swaps the completed candidate and its predecessor.
            core::mem::swap(&mut layer.state, &mut next);
            saved.take_previous(&mut next);
            assert_eq!(next.as_ptr().align_offset(64), 0);
            assert_ne!(next.as_ptr(), wanted);
            layer.history.fill([0.; 3]);
            layer.state[STATE - 1] = -99.;
            saved.restore(&mut layer);
            assert_eq!(layer.state.as_ptr(), wanted);
            assert_eq!(layer.state[STATE - 1], sample[0]);
            assert!(layer
                .history
                .iter()
                .all(|v| v.map(f32::to_bits) == sample.map(f32::to_bits)));
        }
    }

    #[test]
    fn causal_filter_uses_raw_samples_oldest_to_newest_per_channel() {
        let mut hist = [[0.0; 3]; 2];
        let kernel = [1000.0, 100.0, 10.0, 1.0, 1.0, 0.0, 0.0, 0.0];
        let mut out = [0.0; 2];
        for (i, expected) in [1.0, 12.0, 123.0, 1234.0, 2345.0].into_iter().enumerate() {
            let now = [i as f32 + 1.0, i as f32 + 7.0];
            convolve(&hist, &now, &kernel, &mut out);
            assert_eq!(out, [expected, if i < 3 { 0.0 } else { i as f32 + 4.0 }]);
            remember(&mut hist, &now);
        }
    }

    #[test]
    fn decay_precedes_prediction_and_update_precedes_readout() {
        // [4, 8] decays to [2, 4]. Prediction = 2.5, delta = 1.5,
        // and the updated row [2.75, 4.5625] is read against [1, -2].
        let (delta, y) = propose(&[4.0, 8.0], &[1.0, -2.0], &[0.5, 0.375], 5.5, 0.5, 0.5);
        assert_eq!(delta, 1.5);
        assert_eq!(y, -6.375);
    }

    // A single Q/K head has a nonzero projection. Two different V heads
    // must reference it, with separate beta, decay, norm lanes and Z.
    const A: usize = HEAD + 2;
    const B: usize = 17 * HEAD + 7;
    const LN3: f32 = 1.098_612_3;

    struct Fixture<'a> {
        fail_output: bool,
        run: Option<&'a Run>,
    }

    impl Weights for Fixture<'_> {
        fn work(&self) -> Option<&Run> {
            self.run
        }

        fn mv(
            &mut self,
            layer: usize,
            name: &str,
            expert: usize,
            x: &[f32],
            y: &mut [f32],
        ) -> Result<()> {
            assert_eq!((layer, expert), (2, 0));
            y.fill(0.0);
            match name {
                "attn_qkv_gate.weight" => {
                    assert_eq!((x.len(), y.len()), (D, 12288));
                    if x[1] != 0. {
                        // Vary every Q, K, V and Z head, including the first
                        // element on either side of each worker boundary.
                        for (i, v) in y.iter_mut().enumerate() {
                            *v = ((i * 23 % 257) as f32 - 128.) / 27.;
                        }
                        return Ok(());
                    }
                    y[HEAD + 4] = 0.002;
                    y[HEAD + 11] = 0.002;
                    y[KEYS + HEAD + 4] = 0.002;
                    y[2 * KEYS + A] = x[0];
                    y[2 * KEYS + B] = 2.0 * x[0];
                    y[2 * KEYS + 2] = 1.0;
                    y[2 * KEYS + 16 * HEAD + 7] = 1.0;
                    y[CHANNELS + A] = LN3;
                }
                "ssm_beta_alpha.weight" => {
                    assert_eq!((x.len(), y.len()), (D, 64));
                    y[1] = LN3;
                    y[N_VALUE + 17] = LN3;
                }
                "ssm_out.weight" => {
                    assert_eq!((x.len(), y.len()), (4096, D));
                    if self.fail_output {
                        return Err("projection failed");
                    }
                    y[..4].copy_from_slice(&[x[A], x[B], x[2], x[16 * HEAD + 7]]);
                }
                _ => panic!("unexpected matrix {name}"),
            }
            Ok(())
        }

        fn read(&self, layer: usize, name: &str, offset: usize, y: &mut [f32]) -> Result<()> {
            assert_eq!((layer, offset), (2, 0));
            y.fill(0.0);
            match name {
                "ssm_dt.bias" => y[1] = LN3,
                "ssm_a" => {
                    y.fill(-1.0);
                    y[17] = -2.0;
                }
                "ssm_norm.weight" => {
                    y.fill(1.0);
                    y[2] = 2.0;
                }
                "ssm_conv1d.weight" => {
                    assert_eq!(y.len(), 32768);
                    for taps in y.chunks_exact_mut(4) {
                        taps[3] = 1.0;
                    }
                }
                _ => panic!("unexpected tensor {name}"),
            }
            Ok(())
        }
    }

    fn close(got: f32, want: f32) {
        let tolerance = 2e-4 * want.abs().max(1e-4);
        assert!((got - want).abs() <= tolerance, "got {got}, want {want}");
    }

    #[test]
    fn tiled_heads_small_norms_gating_recurrence_and_restart() {
        let mut g = Gdn::new();
        let mut w = Fixture {
            fail_output: false,
            run: None,
        };
        let mut x = vec![0.0; D];
        let mut y = vec![0.0; D];
        assert!(g.step(&mut w, 2, &x[1..], &mut y).is_err());
        assert!(g.step(&mut w, 2, &x, &mut y[1..]).is_err());

        x[0] = 0.01;
        // A reader without a Run takes the old path even with no scratch.
        g.step_with(&mut w, 2, &x, &mut y, &mut State::new(0))
            .unwrap();
        let t = math::silu(0.002);
        let q = t / math::sqrt(2.0 * t * t + 1e-6);
        let k = t / math::sqrt(t * t + 1e-6);
        let a = 0.75 * math::silu(0.01) * k;
        let b = 0.5 * math::silu(0.02) * k;
        let norm = |s: f32| {
            let z = s * q / math::sqrt(128.0);
            z / math::sqrt(z * z / 128.0 + 1e-6)
        };
        close(g.state[A * HEAD + 4], a);
        close(g.state[B * HEAD + 4], b);
        assert_eq!(g.state[A * HEAD + 11], 0.0);
        close(y[0], norm(a) * 2.0 * 0.75);
        close(y[1], norm(b) * 0.5);
        assert_eq!(&y[2..4], &[0.0, 0.0]);
        let first = y.clone();

        x[0] = 0.0;
        w.fail_output = true;
        assert_eq!(g.step(&mut w, 2, &x, &mut y), Err("projection failed"));
        assert_eq!(g.history[2 * KEYS + A], [0.0, 0.0, 0.01]);
        w.fail_output = false;
        g.step(&mut w, 2, &x, &mut y).unwrap();
        // softplus(ln 3) = ln 4. A has ssm_a=-1, B has ssm_a=-2.
        close(g.state[A * HEAD + 4], a * 0.25 * (1.0 - 0.75 * k * k));
        close(g.state[B * HEAD + 4], b / 16.0 * (1.0 - 0.5 * k * k));

        g.reset();
        assert!(g.history.iter().all(|h| *h == [0.0; 3]));
        assert!(g.state.iter().all(|&s| s == 0.0));
        x[0] = 0.01;
        g.step(&mut w, 2, &x, &mut y).unwrap();
        assert_eq!(y, first);
    }

    #[test]
    fn split_silu_rms_and_gates_preserve_every_head() {
        let mut x = vec![0.; D];
        x[1] = 1.;
        let mut w = Fixture {
            fail_output: false,
            run: None,
        };
        let mut reference = Gdn::new();
        let mut expected = vec![0.; D];
        reference.step(&mut w, 2, &x, &mut expected).unwrap();
        let mut scratch = proposal();
        for mode in ["gates", "fast"] {
            let run = Run::new(mode, 4, super::super::wide_available()).unwrap();
            let mut w = Fixture {
                fail_output: false,
                run: Some(&run),
            };
            let mut actual = Gdn::new();
            let mut out = vec![0.; D];
            actual
                .step_with(&mut w, 2, &x, &mut out, &mut scratch)
                .unwrap();
            assert!(check::same_bits(&actual.filtered, &reference.filtered));
            assert!(check::same_bits(&actual.state, &reference.state));
            assert!(check::same_bits(&actual.heads, &reference.heads));
            assert!(check::same_bits(&actual.qkvz, &reference.qkvz));
            assert!(check::same_bits(&out, &expected));
            // This fixture's matrix projections do not dispatch any jobs.
            let units = usize::from(run.silu()) * (CHANNELS / 16)
                + (usize::from(run.gdn()) + usize::from(run.gates())) * N_VALUE;
            assert_eq!(run.stats().work, [units / 4; 4]);
            run.validate().unwrap();
        }
    }

    #[test]
    fn staged_projection_can_retry_and_swap_across_layers() {
        let run = Run::new("gdn", 4, false).unwrap();
        let mut w = Fixture {
            fail_output: false,
            run: Some(&run),
        };
        let mut reference = [Gdn::new(), Gdn::new()];
        let mut staged = [Gdn::new(), Gdn::new()];
        let mut scratch = proposal();
        let mut x = vec![0.; D];
        let mut out = vec![0.; D];
        let mut expected = vec![0.; D];
        let mut short = State::new(STATE - 1);
        assert_eq!(
            staged[0].step_with(&mut w, 2, &x, &mut out, &mut short),
            Err("GDN state dimensions")
        );
        for (i, value) in [0.01, -0.28, 0.07, 0.0].into_iter().enumerate() {
            let a = &mut reference[i % 2];
            let b = &mut staged[i % 2];
            let old = b.state.as_ptr();
            let candidate = scratch.as_ptr();
            if i == 2 {
                x[0] = -0.03;
                w.fail_output = true;
                assert_eq!(
                    b.step_with(&mut w, 2, &x, &mut out, &mut scratch),
                    Err("projection failed")
                );
                assert_eq!(b.state.as_ptr(), old);
                assert_eq!(scratch.as_ptr(), candidate);
                assert!(check::same_bits(&a.state, &b.state));
                assert_eq!(b.history, a.history);
                w.fail_output = false;
            }
            x[0] = value;
            if i == 0 {
                scratch.fill(f32::NAN);
            }
            a.step(&mut w, 2, &x, &mut expected).unwrap();
            b.step_with(&mut w, 2, &x, &mut out, &mut scratch).unwrap();
            assert_eq!(b.state.as_ptr(), candidate);
            assert_eq!(scratch.as_ptr(), old);
            assert!(check::same_bits(&a.state, &b.state));
            assert!(check::same_bits(&a.heads, &b.heads));
            assert!(check::same_bits(&out, &expected));
            assert_eq!(b.history, a.history);
        }
        run.validate().unwrap();
    }

    #[test]
    fn probe_checks_cancellation_rounding_and_all_head_partitions() {
        probe(&Run::new("base", 1, false).unwrap()).unwrap();
        let available = super::super::wide_available();
        let swap = Run::new("swap", 4, available).unwrap();
        probe(&swap).unwrap();
        swap.validate().unwrap();
        assert_eq!(swap.stats().work, [8; 4]);
        assert_eq!(swap.stats().entered, [0; 4]);
        for width in [1, 2, 4] {
            let run = Run::new("gdn", width, false).unwrap();
            probe(&run).unwrap();
            run.validate().unwrap();
            let mut counts = [0; 4];
            counts[..width].fill(N_VALUE / width);
            assert_eq!(run.stats().work, counts);
            if available {
                let wide = Run::new("gdn", width, true).unwrap();
                probe(&wide).unwrap();
                wide.validate().unwrap();
                assert_eq!(wide.stats().entered, counts);
            }
        }
    }
}
