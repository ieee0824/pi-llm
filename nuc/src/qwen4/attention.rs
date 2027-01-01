//! Causal attention with QSA block selection for long requests.
use super::{math, parallel, Result, Weights, D, MAX_CTX};
use alloc::{vec, vec::Vec};

mod index;
mod probe;
mod tiled;

const HEAD: usize = 256;
const HEADS: usize = 16;
const KV_HEADS: usize = 2;
use super::decoder::prefill::{gather, Destination, PromptTile};
pub(super) const Q: usize = HEAD * HEADS;
pub(super) const KV: usize = HEAD * KV_HEADS;
pub(super) const DENSE_CTX: usize = index::DENSE;

pub(super) struct Attention {
    pub(super) index: index::Index,
    keys: Vec<f32>,
    values: Vec<f32>,
    // Rebuild the PV schedule per query, never as part of a checkpoint.
    pv_tiles: Vec<tiled::PvTile>,
    finite_v: bool,
    qg: Vec<f32>,
    pooled: Vec<f32>,
    dots: Vec<f32>,
    next: usize,
    tiled: bool,
}

/// K/V rows are append-only. Their readers always exclude everything
/// beyond the live cursor, including padding in a partially filled V tile.
#[derive(Default)]
pub(super) struct Rewind {
    next: usize,
    tiled: bool,
    indexed: bool,
    finite_v: bool,
    partial: Option<index::PooledKey>,
}

impl Rewind {
    pub(super) fn save(&mut self, layer: &Attention) {
        self.next = layer.next;
        self.tiled = layer.tiled;
        self.indexed = layer.index.enabled;
        self.finite_v = layer.finite_v;
        self.partial = layer.index.partial(layer.next).copied();
    }

    pub(super) fn restore(&self, layer: &mut Attention, end: usize, advanced: usize) -> Result<()> {
        if self.next != end
            || layer.next != advanced
            || layer.tiled != self.tiled
            || layer.index.enabled != self.indexed
        {
            return Err("attention rewind cursor");
        }
        layer.next = end;
        layer.finite_v = self.finite_v;
        if let Some(key) = &self.partial {
            layer.index.rewind(end, key);
        }
        Ok(())
    }
}

impl Attention {
    pub(super) fn new() -> Self {
        Self {
            index: index::Index::new(),
            keys: vec![0.0; MAX_CTX * KV],
            values: vec![0.0; MAX_CTX * KV],
            pv_tiles: Vec::with_capacity(MAX_CTX / tiled::LANES),
            finite_v: true,
            qg: vec![0.0; Q * 2],
            pooled: vec![0.0; Q],
            // Per-head scratch. A split worker must never allocate.
            dots: vec![0.0; MAX_CTX * HEADS],
            next: 0,
            tiled: false,
        }
    }

    pub(super) fn template(&mut self, copy: &mut super::decoder::prefix::History) -> Result<()> {
        const END: usize = super::decoder::prefix::LEN;
        // Never save or read a stale tail from an earlier question.
        const _: () = assert!(END % tiled::LANES == 0 && END < MAX_CTX);
        if copy.restoring {
            self.index.enabled = false;
            self.next = END;
            self.tiled = true;
        } else if self.next != END || !self.tiled {
            return Err("Q4 template KV");
        }
        copy.block(&mut self.keys[..END * KV])?;
        copy.block(&mut self.values[..END * KV])?;
        if copy.restoring {
            self.finite_v = self.values[..END * KV].iter().all(|v| v.is_finite());
        }
        Ok(())
    }

    pub(super) fn reset(&mut self) {
        // All subsequent ranges are bounded by the number of new rows.
        self.next = 0;
        self.index.enabled = false;
        self.finite_v = true;
    }

    pub(super) fn live_cursor(&self, pos: usize, indexed: bool) -> bool {
        self.tiled && self.next == pos && self.index.enabled == indexed
    }

    // The decoder validates ownership of the complete K/V and pooled-index
    // prefix before rewinding. Tiles and index blocks past end are overwritten
    // from their first element. rank() rebuilds the per-query selection.
    pub(super) fn checkpoint(&mut self, end: usize, indexed: bool, restoring: bool) -> Result<()> {
        if end % tiled::LANES != 0 || end % 4 != 0 || end >= MAX_CTX {
            return Err("Q4 session tile boundary");
        }
        if restoring {
            // A rewind can keep a conservative false after a bad suffix.
            // Never assume an existing V prefix has become finite.
            self.next = end;
            self.tiled = true;
            self.index.enabled = indexed;
        } else if !self.live_cursor(end, indexed) {
            return Err("Q4 session KV");
        }
        Ok(())
    }

    pub(super) fn step(
        &mut self,
        w: &mut impl Weights,
        l: usize,
        pos: usize,
        x: &[f32],
        out: &mut [f32],
    ) -> Result<()> {
        self.projected(w, l, pos, x, Destination::Output(out), None)
    }

    pub(super) fn projected(
        &mut self,
        w: &mut impl Weights,
        l: usize,
        pos: usize,
        x: &[f32],
        out: Destination<'_>,
        projected: Option<(&[PromptTile], usize)>,
    ) -> Result<()> {
        if pos >= MAX_CTX || pos != self.next || l % 4 != 3 || x.len() != D || !out.valid() {
            return Err("attention bounds");
        }
        let tiled = w.work().is_some_and(|r| r.kv());
        if pos != 0 && tiled != self.tiled {
            return Err("attention layout");
        }
        self.index.update(w, l, pos, x)?;
        let mut qscale = [0.; HEAD];
        let mut kscale = [0.; HEAD];
        w.read(l, "attn_q_norm.weight", 0, &mut qscale)?;
        w.read(l, "attn_k_norm.weight", 0, &mut kscale)?;
        let k = &mut self.keys[pos * KV..][..KV];
        let v = if tiled {
            // Staged until the timed scatter, before Q replaces this scratch.
            &mut self.pooled[..KV]
        } else {
            &mut self.values[pos * KV..][..KV]
        };
        if let Some((tiles, i)) = projected {
            if tiles.len() != (2 * Q + 2 * KV) / 8 {
                return Err("Q4 attention tiles");
            }
            let (qg, kv) = tiles.split_at(2 * Q / 8);
            let (kt, vt) = kv.split_at(KV / 8);
            gather(qg, i, &mut self.qg)?;
            gather(kt, i, k)?;
            gather(vt, i, v)?;
        } else {
            w.projections(
                l,
                x,
                [
                    ("attn_q.weight", &mut self.qg),
                    ("attn_k.weight", k),
                    ("attn_v.weight", v),
                ],
            )?;
        }
        w.trace(l, "Qcur_full", &self.qg);
        w.trace(l, "Kcur", k);
        let run = w.work();
        let t0 = parallel::ticks();
        self.attend(run, pos, &qscale, &kscale, |k| w.trace(l, "Kcur", k))?;
        if let Some(r) = run {
            r.record_kv(t0);
        }
        w.trace(l, "attn_gated", &self.pooled);
        match out {
            Destination::Output(dst) => w.mv(l, "attn_output.weight", 0, &self.pooled, dst)?,
            Destination::Heads(dst) => dst.copy_from_slice(&self.pooled),
        }
        self.tiled = tiled;
        self.next += 1;
        Ok(())
    }

    fn attend(
        &mut self,
        run: Option<&parallel::Run>,
        pos: usize,
        qscale: &[f32],
        kscale: &[f32],
        trace: impl FnOnce(&[f32]),
    ) -> Result<()> {
        if let Some(r) = run.filter(|r| r.kv()) {
            return self.attend_tiled(r, pos, qscale, kscale, trace);
        }
        let k = &mut self.keys[pos * KV..][..KV];
        for h in k.chunks_exact_mut(HEAD) {
            math::rms(h, kscale);
            math::rope(h, pos);
        }
        trace(k);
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
            math::rms(q, qscale);
            math::rope(q, pos);
            let start = head / (HEADS / KV_HEADS) * HEAD;
            for (score, ks) in dots.iter_mut().zip(keys.chunks_exact(KV)) {
                *score = math::dot(q, &ks[start..][..HEAD]) * (1.0 / 16.0);
            }
            self.index.mask(dots);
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
        Ok(())
    }
}

pub(super) fn check_qsa(run: &parallel::Run, len: usize) -> Result<u64> {
    index::check_qsa(run, len)
}

/// Check against the scalar path, returning TSC for just the selected
/// one-layer attention kernel (no projections, setup or comparisons).
pub(super) fn probe(run: &parallel::Run, len: usize) -> Result<u64> {
    probe::check(run, len)
}

#[cfg(test)]
mod tests {
    use super::*;
    struct Fake<'a> {
        value: f32,
        expected: f32,
        run: Option<&'a parallel::Run>,
        fail: bool,
    }
    impl Weights for Fake<'_> {
        fn work(&self) -> Option<&parallel::Run> {
            self.run
        }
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
                    if core::mem::take(&mut self.fail) {
                        return Err("output failure");
                    }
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
            run: None,
            fail: false,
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

    #[test]
    fn retry_and_reset_do_not_read_stale_tiles() {
        let run = parallel::Run::new("kv", 4, false).unwrap();
        let mut f = Fake {
            value: 1.,
            expected: 1.,
            run: Some(&run),
            fail: false,
        };
        let mut a = Attention::new();
        a.values.fill(f32::NAN);
        a.dots.fill(f32::NAN);
        let x = [1.; D];
        let mut out = [0.; D];
        for pos in 0..16 {
            a.step(&mut f, 3, pos, &x, &mut out).unwrap();
        }
        f.run = None;
        assert_eq!(a.step(&mut f, 3, 16, &x, &mut out), Err("attention layout"));
        f.run = Some(&run);
        f.fail = true;
        f.value = 101.;
        assert_eq!(a.step(&mut f, 3, 16, &x, &mut out), Err("output failure"));
        f.value = 18.;
        f.expected = 2.;
        a.step(&mut f, 3, 16, &x, &mut out).unwrap();
        a.reset();
        f.expected = f.value;
        a.step(&mut f, 3, 0, &x, &mut out).unwrap();
        a.reset();
        f.run = None;
        a.step(&mut f, 3, 0, &x, &mut out).unwrap();
    }
}
