//! The only shared projection is GDN's [12_288, 2_048] QKVZ matrix.
//! Workers own disjoint groups of 8 rows across all input positions.
use super::{Cache, Result, Run, Tensor};
use crate::qwen4::{decoder::prefill::Tile, gdn::QKVZ, quant::Input, store::Kind, D};

#[cfg(target_arch = "x86_64")]
const BLOCK: usize = D / 32;
const STRIDE: usize = D / 32 * 34;
#[cfg(target_arch = "x86_64")]
const BYTES: usize = STRIDE * 8;

impl Cache {
    pub(in crate::qwen4::store) fn project_batch(
        &self,
        run: &Run,
        t: Tensor,
        x: &[f32],
        q: &mut [Input],
        output: &mut [Tile],
        pair: bool,
    ) -> Result<()> {
        if t.kind != Kind::Q8
            || t.cols != D
            || t.experts != 1
            || t.rows == 0
            || t.rows > QKVZ
            || t.rows % 8 != 0
            || output.len() != t.rows / 8
            || !run.supports_prefill()
            || !matches!(q.len(), 2 | 4)
            || x.len() != q.len() * D
        {
            return Err("Q4 batch shape");
        }
        let i = self
            .matrices
            .binary_search_by_key(&t.start, |m| m.0.start)
            .map_err(|_| "Q4 batch panel absent")?;
        let (expected, matrix) = &self.matrices[i];
        if t != *expected || matrix.size() != t.rows * STRIDE {
            return Err("Q4 batch matrix");
        }
        for (input, values) in q.iter_mut().zip(x.chunks_exact(D)) {
            input.prepare(values, false)?;
        }
        #[cfg(not(target_arch = "x86_64"))]
        {
            let _ = pair;
            Err("Q4 batch ISA")
        }
        #[cfg(target_arch = "x86_64")]
        {
            let mut storage = self.seeds.try_borrow_mut().map_err(|_| "Q4 seed busy")?;
            let seeds = if run.seeded() {
                let seeds = storage.get_mut(..q.len() * BLOCK).ok_or("Q4 batch seeds")?;
                let mut ok = false;
                run.local().guard(|| {
                    ok = q.iter().zip(seeds.chunks_exact_mut(BLOCK)).all(|(v, dst)| {
                        // SAFETY: one BSP guard covers at most 8192 activations.
                        unsafe { v.prepare_q8_seeds(dst) }
                    });
                })?;
                if !ok {
                    return Err("Q4 batch correction");
                }
                Some(&seeds[..])
            } else {
                None
            };
            let q: &[Input] = q;
            // Charge each position a full read, even for the fused variant.
            // At most 48 row evaluations (2) or 32 (4) per guard.
            let limit = super::super::group(STRIDE) / (8 * q.len());
            let mut left = output;
            for slab in matrix.slabs() {
                let n = slab.rows() / 8;
                let data = slab.bytes();
                if n == 0 || slab.rows() % 8 != 0 || n > left.len() || data.len() != n * BYTES {
                    return Err("Q4 batch slab");
                }
                let (dst, rest) = left.split_at_mut(n);
                left = rest;
                run.split(dst, 1, |lane, first, rows| {
                    let bytes = &data[first * BYTES..][..rows.len() * BYTES];
                    for (ys, bs) in rows.chunks_mut(limit).zip(bytes.chunks(limit * BYTES)) {
                        let mut ok = false;
                        lane.guard(|| {
                            ok = ys.iter_mut().zip(bs.chunks_exact(BYTES)).all(|(y, b)| {
                                // SAFETY: full tile, independent inputs prepared above,
                                // supported CPU with local extended state saved.
                                unsafe { one(q, seeds, b, y, pair) }
                            });
                        })?;
                        if !ok {
                            return Err("Q4 batch kernel");
                        }
                    }
                    Ok(())
                })?;
            }
            if !left.is_empty() {
                return Err("Q4 uncovered batch rows");
            }
            Ok(())
        }
    }
}

/// # Safety
/// Inside a checked AVX-512/VNNI guard for complete 2048-column Q8 tiles.
/// Two or four prepared inputs and optionally 64 correction vectors each.
#[cfg(target_arch = "x86_64")]
#[inline]
unsafe fn one(
    q: &[Input],
    seeds: Option<&[[i32; 4]]>,
    block: &[u8],
    y: &mut Tile,
    pair: bool,
) -> bool {
    if pair {
        for i in (0..q.len()).step_by(2) {
            let s = seeds.map(|all| all[i * BLOCK..][..2 * BLOCK].split_at(BLOCK));
            let Some(dst) = y[i..].first_chunk_mut::<2>() else {
                return false;
            };
            // SAFETY: the caller supplies two independent 2048-column inputs.
            if !unsafe { q[i].panels_q8_pair(&q[i + 1], block, dst, s) } {
                return false;
            }
        }
    } else {
        for (i, v) in q.iter().enumerate() {
            // SAFETY: same complete data, seed and guard contracts as the pair.
            unsafe {
                if let Some(s) = seeds {
                    v.panels_q8_seeded(block, &mut y[i], &s[i * BLOCK..][..BLOCK]);
                } else {
                    v.panels_q8(block, &mut y[i]);
                }
            }
        }
    }
    true
}
