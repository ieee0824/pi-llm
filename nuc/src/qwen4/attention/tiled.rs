//! Each job owns four Q heads, all sharing one K/V head. K remains
//! time-major. V stores a cache line of 16 chronological values per
//! channel, matching the scalar FMA lanes without duplicating history.
use super::{math, parallel, Attention, Result, HEAD, HEADS, KV, KV_HEADS, MAX_CTX};

#[cfg(target_arch = "x86_64")]
mod simd;

const GROUP: usize = 4;
pub(super) const LANES: usize = 16;
const BLOCK: usize = KV * LANES;
const _: () = assert!(MAX_CTX % LANES == 0 && HEADS % (KV_HEADS * GROUP) == 0);

pub(super) fn scatter(values: &mut [f32], pos: usize, row: &[f32]) {
    debug_assert_eq!(row.len(), KV);
    let block = &mut values[pos / LANES * BLOCK..][..BLOCK];
    for (dst, &v) in block.chunks_exact_mut(LANES).zip(row) {
        dst[pos % LANES] = v;
    }
}

impl Attention {
    pub(super) fn attend_tiled(
        &mut self,
        run: &parallel::Run,
        pos: usize,
        qscale: &[f32],
        kscale: &[f32],
        trace: impl FnOnce(&[f32]),
    ) -> Result<()> {
        let rotation = math::Rotation::new(pos);
        let k = &mut self.keys[pos * KV..][..KV];
        for h in k.chunks_exact_mut(HEAD) {
            math::rms(h, kscale);
            rotation.apply(h);
        }
        trace(k);
        scatter(&mut self.values, pos, &self.pooled[..KV]);

        let len = pos + 1;
        let stride = len.next_multiple_of(LANES);
        let keys = &self.keys[..len * KV];
        let values = &self.values[..stride * KV];
        let qg = &self.qg;
        let index = &self.index;
        let simd = run.simd();
        let batch_softmax = run.silu();
        let vector_gate = run.vector_gate();
        run.split2(
            &mut self.pooled,
            GROUP * HEAD,
            &mut self.dots[..HEADS * stride],
            GROUP * stride,
            |lane, first, out, dots| {
                let groups = out
                    .chunks_exact_mut(GROUP * HEAD)
                    .zip(dots.chunks_exact_mut(GROUP * stride));
                for (i, (dst, probs)) in groups.enumerate() {
                    let head = (first + i) * GROUP;
                    let hist = History {
                        keys,
                        values,
                        len,
                        stride,
                        start: head / (HEADS / KV_HEADS) * HEAD,
                    };
                    let inputs = &qg[head * 2 * HEAD..][..GROUP * 2 * HEAD];
                    for (q, pair) in dst
                        .chunks_exact_mut(HEAD)
                        .zip(inputs.chunks_exact(2 * HEAD))
                    {
                        q.copy_from_slice(&pair[..HEAD]);
                        math::rms(q, qscale);
                        rotation.apply(q);
                    }
                    hist.scores(lane, simd, dst, probs)?;
                    for p in probs.chunks_exact_mut(stride) {
                        // Only live positions participate, even on a partial
                        // final cache line. The score guard has returned.
                        index.mask(&mut p[..len]);
                        if batch_softmax {
                            math::softmax_batch(lane, &mut p[..len])?;
                        } else {
                            math::softmax(&mut p[..len]);
                        }
                    }
                    hist.pool(lane, simd, probs, dst)?;
                    for (y, pair) in dst
                        .chunks_exact_mut(HEAD)
                        .zip(inputs.chunks_exact(2 * HEAD))
                    {
                        if vector_gate {
                            let mut gate = [0.0; HEAD];
                            gate.copy_from_slice(&pair[HEAD..]);
                            math::sigmoid_batch(lane, &mut gate)?;
                            for (a, &g) in y.iter_mut().zip(&gate) {
                                *a *= g;
                            }
                        } else {
                            for (a, &g) in y.iter_mut().zip(&pair[HEAD..]) {
                                *a *= math::sigmoid(g);
                            }
                        }
                    }
                }
                Ok(())
            },
        )
    }
}

struct History<'a> {
    keys: &'a [f32],
    values: &'a [f32],
    len: usize,
    stride: usize,
    start: usize,
}

impl History<'_> {
    fn scores(
        &self,
        _lane: &parallel::Lane,
        _simd: bool,
        queries: &[f32],
        probs: &mut [f32],
    ) -> Result<()> {
        #[cfg(target_arch = "x86_64")]
        if _simd {
            return self.scores_wide(_lane, queries, probs);
        }
        for (q, p) in queries
            .chunks_exact(HEAD)
            .zip(probs.chunks_exact_mut(self.stride))
        {
            for (s, row) in p.iter_mut().zip(self.keys.chunks_exact(KV)) {
                *s = math::dot(q, &row[self.start..][..HEAD]) * (1.0 / 16.0);
            }
        }
        Ok(())
    }

    fn pool(
        &self,
        _lane: &parallel::Lane,
        _simd: bool,
        probs: &[f32],
        dst: &mut [f32],
    ) -> Result<()> {
        #[cfg(target_arch = "x86_64")]
        if _simd {
            return self.pool_wide(_lane, probs, dst);
        }
        for (p, y) in probs
            .chunks_exact(self.stride)
            .zip(dst.chunks_exact_mut(HEAD))
        {
            for (i, a) in y.iter_mut().enumerate() {
                let mut sums = [0.; LANES];
                let col = (self.start + i) * LANES;
                for (weights, block) in p[..self.len]
                    .chunks(LANES)
                    .zip(self.values.chunks_exact(BLOCK))
                {
                    for (j, &prob) in weights.iter().enumerate() {
                        sums[j] = math::fma(prob, block[col + j], sums[j]);
                    }
                }
                *a = math::reduce16(sums);
            }
        }
        Ok(())
    }
}

#[cfg(test)]
#[test]
fn fast_gates_match_the_oracle_without_nested_jobs() {
    let wide = super::super::wide_available();
    // The probe fills inactive lanes with NaNs and checks all output bits.
    for (width, len) in [
        (1, 1),
        (2, 15),
        (4, 16),
        (4, 17),
        (4, 40),
        (4, 65),
        (4, 8193),
        (4, MAX_CTX),
    ] {
        let run = parallel::Run::new("fast", width, wide).unwrap();
        assert!(run.kv());
        if wide {
            assert!(run.silu() && run.vector_gate());
        }
        super::probe::check(&run, len).unwrap();
        run.validate().unwrap();
        let stats = run.stats();
        assert_eq!(stats.jobs, usize::from(width > 1));
        assert_eq!(stats.work.iter().sum::<usize>(), HEADS / GROUP);
    }
}
