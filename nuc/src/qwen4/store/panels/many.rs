//! Q8 projections across positions. The 512-column down projection, 2048-column
//! inputs, and 4096-column outputs keep distinct bounds per SIMD guard.
//! Workers own disjoint groups of 8 rows across all input positions.
use super::{lookup, Cache, Result, Run, Tensor};
use crate::qwen4::{
    decoder::prefill::{Batch, Tile},
    gdn::QKVZ,
    quant::Input,
    store::Kind,
    D, LAYERS,
};

#[cfg(target_arch = "x86_64")]
const BLOCK: usize = D / 32;

// Only the authenticated vocabulary matrix may exceed the decoder's
// original per-layer workspace. Its caller supplies a separate tile buffer.
fn allowed_rows(t: Tensor) -> bool {
    (t.rows != 0 && t.rows <= QKVZ && t.rows % 8 == 0) || Some(t) == lookup(LAYERS, "output.weight")
}

#[test]
fn only_output_may_exceed_the_per_layer_workspace() {
    let t = lookup(LAYERS, "output.weight").unwrap();
    assert!(allowed_rows(t));
    assert_eq!((t.cols, t.rows, t.family()), (D, crate::qwen4::VOCAB, 0));
    assert!(allowed_rows(lookup(0, "attn_qkv_gate.weight").unwrap()));
    for invalid in [
        Tensor {
            start: t.start + 1,
            ..t
        },
        Tensor {
            rows: t.rows - 8,
            ..t
        },
        Tensor {
            rows: QKVZ + 8,
            ..t
        },
        Tensor {
            rows: QKVZ - 1,
            ..t
        },
        Tensor { rows: 0, ..t },
        Tensor { cols: 4096, ..t },
        Tensor { experts: 2, ..t },
        Tensor {
            kind: Kind::Bf16,
            ..t
        },
    ] {
        assert!(!allowed_rows(invalid));
    }
}

impl Cache {
    pub(in crate::qwen4::store) fn project_batch<const N: usize>(
        &self,
        run: &Run,
        t: Tensor,
        x: &[f32],
        q: &mut [Input],
        output: &mut [Tile<N>],
        op: Batch,
    ) -> Result<()> {
        if t.kind != Kind::Q8
            || !match op {
                Batch::Separate => t.cols == D,
                Batch::Pair => t.cols == D || (matches!(t.cols, 512 | 4096) && !run.seeded()),
                Batch::Quad => t.cols == D && q.len() >= 4 && !run.seeded(),
            }
            || t.experts != 1
            || !allowed_rows(t)
            || output.len() != t.rows / 8
            || !run.supports_prefill()
            || q.len() > N
            || !(matches!(q.len(), 2 | 4)
                || (matches!(q.len(), 8 | 16)
                    && !run.seeded()
                    && q.len() <= run.prompt.width()
                    && t.rows <= QKVZ))
            || x.len() != q.len() * t.cols
        {
            return Err("Q4 batch shape");
        }
        let i = self
            .matrices
            .binary_search_by_key(&t.start, |m| m.0.start)
            .map_err(|_| "Q4 batch panel absent")?;
        let (expected, matrix) = &self.matrices[i];
        let stride = t.bytes(t.cols)?;
        if t != *expected || matrix.size() != t.rows * stride {
            return Err("Q4 batch matrix");
        }
        for (input, values) in q.iter_mut().zip(x.chunks_exact(t.cols)) {
            super::super::prepare_q8(Some(run), input, values)?;
        }
        #[cfg(not(target_arch = "x86_64"))]
        {
            Err("Q4 batch ISA")
        }
        #[cfg(target_arch = "x86_64")]
        {
            let mut storage = self.seeds.try_borrow_mut().map_err(|_| "Q4 seed busy")?;
            let seeds = if run.seeded() || (run.prompt.offsets() && op == Batch::Quad) {
                let seeds = storage.get_mut(..q.len() * BLOCK).ok_or("Q4 batch seeds")?;
                for (inputs, table) in q.chunks(4).zip(seeds.chunks_mut(4 * BLOCK)) {
                    let mut ok = false;
                    run.local().guard(|| {
                        ok = inputs
                            .iter()
                            .zip(table.chunks_exact_mut(BLOCK))
                            .all(|(v, dst)| {
                                // SAFETY: one BSP guard covers at most 8192 activations.
                                unsafe { v.prepare_q8_seeds(dst) }
                            });
                    })?;
                    if !ok {
                        return Err("Q4 batch correction");
                    }
                }
                if op == Batch::Quad {
                    run.record_input(2, q.len());
                }
                Some(&seeds[..])
            } else {
                None
            };
            let q: &[Input] = q;
            // Charge each position a full read, even for the fused variant.
            // Repeat groups of <=4 on the same bounded set of weight rows,
            // without extending the live SIMD state across groups. A 4096-wide
            // tile charged four times does not fit in the smaller budget.
            let budget = if run.prompt.larger() {
                run.local().single_rows(stride)
            } else {
                super::super::group(stride)
            };
            let positions = if budget < 32 { 2 } else { q.len().min(4) };
            let bytes_per_tile = stride * 8;
            let limit = budget / (8 * positions);
            if limit == 0 {
                return Err("Q4 batch guard");
            }
            let apply = |lane: &crate::qwen4::parallel::Lane, bs: &[u8], ys: &mut [Tile<N>]| {
                for base in (0..q.len()).step_by(positions) {
                    let range = base..base + positions;
                    let seeds = seeds.map(|s| &s[base * BLOCK..][..positions * BLOCK]);
                    let mut ok = false;
                    lane.guard(|| {
                        ok = ys
                            .iter_mut()
                            .zip(bs.chunks_exact(bytes_per_tile))
                            .all(|(y, b)| {
                                // SAFETY: full tile, corresponding prepared inputs and
                                // outputs. Seeded plans only use one 2048-column group.
                                unsafe {
                                    one(&q[range.clone()], seeds, b, &mut y[range.clone()], op)
                                }
                            });
                    })?;
                    if !ok {
                        return Err("Q4 batch kernel");
                    }
                }
                Ok(())
            };
            // Keep the single-position vocabulary's one rendezvous across
            // all 33 slabs. Other tensors retain the prefill schedule.
            if t.rows > QKVZ && run.q8_choice(t.family()) == 7 {
                return super::span::dispatch(matrix, run, stride, limit, output, apply);
            }
            let mut left = output;
            for slab in matrix.slabs() {
                let n = slab.rows() / 8;
                let data = slab.bytes();
                if n == 0
                    || slab.rows() % 8 != 0
                    || n > left.len()
                    || data.len() != n * bytes_per_tile
                {
                    return Err("Q4 batch slab");
                }
                let (dst, rest) = left.split_at_mut(n);
                left = rest;
                run.split(dst, 1, |lane, first, rows| {
                    let bytes = &data[first * bytes_per_tile..][..rows.len() * bytes_per_tile];
                    for (ys, bs) in rows
                        .chunks_mut(limit)
                        .zip(bytes.chunks(limit * bytes_per_tile))
                    {
                        apply(lane, bs, ys)?;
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
/// Inside a checked AVX-512/VNNI guard for full 512-, 2048- or 4096-column tiles.
/// Two or four prepared inputs and optionally 64 correction vectors each.
#[cfg(target_arch = "x86_64")]
#[inline]
unsafe fn one(
    q: &[Input],
    seeds: Option<&[[i32; 4]]>,
    block: &[u8],
    y: &mut [[f32; 8]],
    op: Batch,
) -> bool {
    if op == Batch::Quad {
        let (Ok(inputs), Ok(dst)) = (q.try_into(), y.try_into()) else {
            return false;
        };
        // SAFETY: four checked 2048-column inputs with matching corrections.
        return unsafe {
            match seeds {
                None => Input::panels_q8_quad(inputs, block, dst),
                Some(s) => Input::panels_q8_quad_seeded(inputs, block, dst, s),
            }
        };
    }
    if op == Batch::Pair {
        for i in (0..q.len()).step_by(2) {
            let s = seeds.map(|all| all[i * BLOCK..][..2 * BLOCK].split_at(BLOCK));
            let Some(dst) = y[i..].first_chunk_mut::<2>() else {
                return false;
            };
            // SAFETY: the caller supplies two equal-width independent inputs.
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
