//! One Qwen4-35B-A3B linear attention layer, one sequence, one position.
//! GGUF layout and recurrence follow llama.cpp e7cf044 (conversion/qwen.py,
//! src/models/{qwen4exp.cpp,models.h}, ggml-cpu/ops.cpp). The caller handles
//! the hyper-connection and residual. Reductions here are scalar f32.

use super::{math, Result, Weights, D};
use alloc::{vec, vec::Vec};

const HEAD: usize = 128;
const N_KEY: usize = 16;
const N_VALUE: usize = 32;
const KEYS: usize = N_KEY * HEAD;
const VALUES: usize = N_VALUE * HEAD;
const CHANNELS: usize = 2 * KEYS + VALUES;
const EPS: f32 = 1e-6;

pub(super) struct Gdn {
    // State is indexed [value head][value lane][key lane].
    state: Vec<f32>,
    // Per-channel, oldest first. Only raw Q/K/V projections enter the history.
    history: Vec<[f32; 3]>,

    // Reused scratch. No allocation or full-state snapshot per step.
    qkvz: Vec<f32>,
    kernel: Vec<f32>,
    filtered: Vec<f32>,
    delta: Vec<f32>,
    heads: Vec<f32>,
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

impl Gdn {
    pub(super) fn new() -> Self {
        Self {
            state: vec![0.0; VALUES * HEAD],
            history: vec![[0.0; 3]; CHANNELS],
            qkvz: vec![0.0; CHANNELS + VALUES],
            kernel: vec![0.0; CHANNELS * 4],
            filtered: vec![0.0; CHANNELS],
            delta: vec![0.0; VALUES],
            heads: vec![0.0; VALUES],
        }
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
        if x.len() != D || out.len() != D {
            return Err("GDN input and output must each have 2048 elements");
        }

        // Concatenation is by projection, not by head. Z bypasses convolution.
        w.mv(layer, "attn_qkv_gate.weight", 0, x, &mut self.qkvz)?;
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
        for v in &mut self.filtered {
            *v = math::silu(*v);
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

        for (h, head) in self.heads.chunks_exact_mut(HEAD).enumerate() {
            let (qh, kh) = (paired(q, h), paired(k, h));
            let start = h * HEAD;
            for (j, dst) in head.iter_mut().enumerate() {
                let lane = start + j;
                let row = &self.state[lane * HEAD..(lane + 1) * HEAD];
                let (delta, y) = propose(row, qh, kh, v[lane], beta[h], decay[h]);
                self.delta[lane] = delta;
                *dst = y * scale;
            }
        }
        w.trace(layer, "attn_output", &self.heads);
        // Qwen4 uses sigmoid here, independently of the convolution SiLU.
        for (head, zh) in self.heads.chunks_exact_mut(HEAD).zip(z.chunks_exact(HEAD)) {
            math::rms(head, &norm);
            for (dst, &gate) in head.iter_mut().zip(zh) {
                *dst *= math::sigmoid(gate);
            }
        }
        w.trace(layer, "final_output", &self.heads);
        w.mv(layer, "ssm_out.weight", 0, &self.heads, out)?;
        w.trace(layer, "linear_attn_out", out);

        // Reapply the small set of rank-one corrections only after the last
        // fallible call. An I/O error leaves both recurrent buffers unchanged.
        for (lane, row) in self.state.chunks_exact_mut(HEAD).enumerate() {
            let h = lane / HEAD;
            for (s, &ki) in row.iter_mut().zip(paired(k, h)) {
                *s = updated(*s, decay[h], ki, self.delta[lane]);
            }
        }
        remember(&mut self.history, qkv);
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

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

    struct Fixture {
        fail_output: bool,
    }

    impl Weights for Fixture {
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
        let mut w = Fixture { fail_output: false };
        let mut x = vec![0.0; D];
        let mut y = vec![0.0; D];
        assert!(g.step(&mut w, 2, &x[1..], &mut y).is_err());
        assert!(g.step(&mut w, 2, &x, &mut y[1..]).is_err());

        x[0] = 0.01;
        g.step(&mut w, 2, &x, &mut y).unwrap();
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
}
