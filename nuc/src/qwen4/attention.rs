//! Full-attention layers, one token at a time. At most 2048 text
//! positions fit in the QSA budget, so no block can be dropped.
use super::{math, Result, Weights, D, MAX_CTX};
use alloc::{vec, vec::Vec};

const HEAD: usize = 256;
const HEADS: usize = 16;
const KV_HEADS: usize = 2;
const Q: usize = HEAD * HEADS;
const KV: usize = HEAD * KV_HEADS;
const _: () = assert!(MAX_CTX <= 2048);

pub(super) struct Attention {
    keys: Vec<f32>,
    values: Vec<f32>,
    qg: Vec<f32>,
    pooled: Vec<f32>,
    dots: Vec<f32>,
    next: usize,
}

impl Attention {
    pub(super) fn new() -> Self {
        Self {
            keys: vec![0.0; MAX_CTX * KV],
            values: vec![0.0; MAX_CTX * KV],
            qg: vec![0.0; Q * 2],
            pooled: vec![0.0; Q],
            dots: vec![0.0; MAX_CTX],
            next: 0,
        }
    }

    pub(super) fn reset(&mut self) {
        // All subsequent ranges are bounded by the number of new rows.
        self.next = 0;
    }

    pub(super) fn step(
        &mut self,
        w: &mut impl Weights,
        l: usize,
        pos: usize,
        x: &[f32],
        out: &mut [f32],
    ) -> Result<()> {
        if pos >= MAX_CTX || pos != self.next || l % 4 != 3 || x.len() != D || out.len() != D {
            return Err("attention bounds");
        }
        let mut qscale = [0.; HEAD];
        let mut kscale = [0.; HEAD];
        w.read(l, "attn_q_norm.weight", 0, &mut qscale)?;
        w.read(l, "attn_k_norm.weight", 0, &mut kscale)?;
        w.mv(l, "attn_q.weight", 0, x, &mut self.qg)?;
        let k = &mut self.keys[pos * KV..][..KV];
        w.mv(l, "attn_k.weight", 0, x, k)?;
        w.mv(l, "attn_v.weight", 0, x, &mut self.values[pos * KV..][..KV])?;
        w.trace(l, "Qcur_full", &self.qg);
        w.trace(l, "Kcur", k);
        for h in k.chunks_exact_mut(HEAD) {
            math::rms(h, &kscale);
            math::rope(h, pos);
        }
        w.trace(l, "Kcur", k);
        let dots = &mut self.dots[..=pos];
        let keys = &self.keys[..(pos + 1) * KV];
        let values = &self.values[..(pos + 1) * KV];
        for (head, (qg, dst)) in self
            .qg
            .chunks_exact_mut(2 * HEAD)
            .zip(self.pooled.chunks_exact_mut(HEAD))
            .enumerate()
        {
            // Gate is per query head, not a second contiguous Q matrix.
            let (q, gate) = qg.split_at_mut(HEAD);
            math::rms(q, &qscale);
            math::rope(q, pos);
            let start = head / (HEADS / KV_HEADS) * HEAD;
            for (score, ks) in dots.iter_mut().zip(keys.chunks_exact(KV)) {
                *score = math::dot(q, &ks[start..][..HEAD]) * (1.0 / 16.0);
            }
            math::softmax(dots);
            // GGML's cache pad contributes zero. Preserve the 16 FMA
            // lanes, without reading past the live history.
            for (i, a) in dst.iter_mut().enumerate() {
                let mut sums = [0.0; 16];
                for (j, (&p, vs)) in dots.iter().zip(values.chunks_exact(KV)).enumerate() {
                    sums[j % 16] = math::fma(p, vs[start + i], sums[j % 16]);
                }
                *a = math::reduce16(sums);
            }
            for (a, &g) in dst.iter_mut().zip(gate.iter()) {
                *a *= math::sigmoid(g);
            }
        }
        w.trace(l, "attn_gated", &self.pooled);
        w.mv(l, "attn_output.weight", 0, &self.pooled, out)?;
        self.next += 1;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    struct Fake {
        value: f32,
        expected: f32,
    }
    impl Weights for Fake {
        fn read(&self, l: usize, name: &str, offset: usize, dst: &mut [f32]) -> Result<()> {
            assert_eq!((l, offset, dst.len()), (3, 0, 256));
            assert!(matches!(name, "attn_k_norm.weight" | "attn_q_norm.weight"));
            dst.fill(1.);
            Ok(())
        }
        fn mv(
            &mut self,
            _: usize,
            name: &str,
            expert: usize,
            x: &[f32],
            out: &mut [f32],
        ) -> Result<()> {
            assert_eq!(expert, 0);
            match name {
                "attn_q.weight" => {
                    for (h, qg) in out.chunks_exact_mut(512).enumerate() {
                        qg[..256].fill(1.);
                        qg[256..].fill((h % 2) as f32);
                    }
                }
                "attn_k.weight" => out.fill(0.),
                "attn_v.weight" => {
                    out[..256].fill(self.value);
                    out[256..].fill(-self.value);
                }
                "attn_output.weight" => {
                    for (h, head) in x.chunks_exact(256).enumerate() {
                        let expected = (if h < 8 { self.expected } else { -self.expected })
                            * math::sigmoid((h % 2) as f32);
                        assert!(head.iter().all(|v| (*v - expected).abs() < 1e-5));
                    }
                    out.fill(0.);
                }
                _ => return Err("unexpected tensor"),
            }
            Ok(())
        }
    }
    #[test]
    fn two_past_rows_gate_layout_and_invalidation() {
        let mut a = Attention::new();
        let x = [1.0; D];
        let mut out = [0.; D];
        let mut f = Fake {
            value: 2.,
            expected: 2.,
        };
        assert!(a.step(&mut f, 3, 1, &x, &mut out).is_err());
        a.step(&mut f, 3, 0, &x, &mut out).unwrap();
        f.value = 6.;
        f.expected = 4.;
        a.step(&mut f, 3, 1, &x, &mut out).unwrap();
        a.reset();
        f.expected = 6.;
        a.step(&mut f, 3, 0, &x, &mut out).unwrap();
        assert!(a.step(&mut f, 3, MAX_CTX, &x, &mut out).is_err());
    }
}
