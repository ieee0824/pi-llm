//! Two or four positions for the two HC projections. Never combine
//! terms across positions, and charge every input to the guard budget.
use super::super::{bf16, copy_bytes, parallel_rows, prepare_q8};
use super::{Cache, Kind, Result, Run, Source, Tensor};
use crate::qwen4::{decoder::prefill::Tile, parallel::Lane, quant::Input};

#[derive(Clone, Copy, Debug, PartialEq)]
struct Plan {
    tiles: usize,
    columns: usize,
}

fn plan(t: Tensor, n: usize, large: bool) -> Result<Plan> {
    if !matches!(n, 2 | 4)
        || !matches!(t.kind, Kind::Q8 | Kind::Bf16)
        || !matches!(t.cols, 256 | 8192)
        || t.experts != 1
        || t.rows < 8
        || t.rows > 8192
        || t.rows % 8 != 0 && (t.cols != 8192 || t.rows != 260)
    {
        return Err("Q4 HC batch shape");
    }
    // A long eight-row panel fits for one input only. Split K so
    // the FP32/FP64 partials can cross a CPU restore point as plain data.
    let scale = if large { 4 } else { 1 };
    let (tiles, columns) = if t.cols == 8192 {
        (1, t.cols / n.min(4).div_ceil(scale))
    } else {
        (16 * scale / n, t.cols)
    };
    let charged_rows = tiles * 8 * n;
    if charged_rows > 128 * scale
        || t.bytes(columns)? * charged_rows > (128 * scale) << 10
        || columns % 64 != 0
    {
        return Err("Q4 HC guard budget");
    }
    Ok(Plan { tiles, columns })
}

impl Cache {
    pub(in crate::qwen4::store) fn mixer(
        &self,
        run: &Run,
        src: &impl Source,
        t: Tensor,
        x: &[f32],
        q: &mut [Input],
        workspace: &mut [Tile],
        crossing: &mut [u8],
    ) -> Result<()> {
        let n = q.len();
        let large = run.prompt.larger() && run.local().single_rows(1) == 512;
        let limits = plan(t, n, large)?;
        let stride = t.bytes(t.cols)?;
        let rows = t.rows / 8 * 8;
        let output = t.rows.div_ceil(8);
        if !run.supports_prefill()
            || run.seeded()
            || x.len() != n * t.cols
            || workspace.len() < output
        {
            return Err("Q4 HC workspace");
        }
        let ix = self
            .matrices
            .binary_search_by_key(&t.start, |v| v.0.start)
            .map_err(|_| "Q4 HC panel absent")?;
        let (expected, matrix) = &self.matrices[ix];
        if t != *expected || matrix.size() != rows * stride {
            return Err("Q4 HC panel extent");
        }
        let (dst, scratch) = workspace.split_at_mut(output);
        let x = if t.kind == Kind::Bf16 {
            // Keep the unrounded normalization vector for the final mix.
            let tmp = scratch
                .as_flattened_mut()
                .as_flattened_mut()
                .get_mut(..x.len())
                .ok_or("Q4 HC BF16 scratch")?;
            for (f, &v) in tmp.iter_mut().zip(x) {
                *f = bf16(v);
            }
            &tmp[..]
        } else {
            for (input, values) in q.iter_mut().zip(x.chunks_exact(t.cols)) {
                prepare_q8(Some(run), input, values)?;
            }
            x
        };
        // Only the wide budget can cover an entire 8192-column BF16
        // reduction for four positions. The four injection rows below still
        // use the original GGUF bytes and the rounded FP32 input.
        #[cfg(target_arch = "x86_64")]
        let exact = if t.kind == Kind::Bf16
            && run.prompt.exact()
            && run.exact_dense() == Some(true)
            && limits.columns == t.cols
        {
            self.exact
                .as_ref()
                .ok_or("Q4 exact HC missing")?
                .batch(ix, x)?
        } else {
            None
        };
        #[cfg(target_arch = "x86_64")]
        let (matrix, scaled) = if let Some((m, values)) = &exact {
            run.record_input(0, n);
            (*m, Some(&values[..]))
        } else {
            (matrix, None)
        };
        #[cfg(not(target_arch = "x86_64"))]
        let scaled = None;
        let q = &*q;
        let (mut left, tail) = dst.split_at_mut(rows / 8);
        let tile_bytes = stride * 8;
        for slab in matrix.slabs() {
            let count = slab.rows() / 8;
            let data = slab.bytes();
            if count == 0
                || slab.rows() % 8 != 0
                || count > left.len()
                || data.len() != count * tile_bytes
            {
                return Err("Q4 HC slab");
            }
            let (out, rest) = left.split_at_mut(count);
            left = rest;
            run.split(out, 1, |lane, start, tiles| {
                let bytes = &data[start * tile_bytes..][..tiles.len() * tile_bytes];
                match q.try_into() {
                    Ok(pair) => {
                        worker::<2>(lane, t, x, scaled, pair, tiles, bytes, tile_bytes, limits)
                    }
                    Err(_) => worker::<4>(
                        lane,
                        t,
                        x,
                        scaled,
                        q.try_into().map_err(|_| "Q4 HC inputs")?,
                        tiles,
                        bytes,
                        tile_bytes,
                        limits,
                    ),
                }
            })?;
        }
        if !left.is_empty() {
            return Err("Q4 HC uncovered tiles");
        }
        if let [last] = tail {
            // The four injection rows are not packed into the panel.
            // Resolve a page crossing on the BSP before dispatching.
            let (start, bytes) = t.range(rows * t.cols, 4 * t.cols)?;
            let data = if let Some(slice) = src.span(start).and_then(|b| b.get(..bytes)) {
                slice
            } else {
                let tmp = crossing.get_mut(..bytes).ok_or("Q4 HC crossing space")?;
                copy_bytes(src, start, tmp)?;
                &tmp[..]
            };
            for (p, input) in q.iter().enumerate() {
                parallel_rows(
                    run,
                    input,
                    t.kind,
                    &x[p * t.cols..][..t.cols],
                    data,
                    stride,
                    &mut last[p][..4],
                )?;
            }
        }
        Ok(())
    }
}

#[cfg(target_arch = "x86_64")]
fn worker<const N: usize>(
    lane: &Lane,
    t: Tensor,
    x: &[f32],
    scaled: Option<&[f64]>,
    q: &[Input; N],
    dst: &mut [Tile],
    data: &[u8],
    tile_bytes: usize,
    limits: Plan,
) -> Result<()> {
    use crate::qwen4::{
        dense::{mix_bf16, mix_exact},
        quant::MixPartial,
    };
    for (tiles, bytes) in dst
        .chunks_mut(limits.tiles)
        .zip(data.chunks(limits.tiles * tile_bytes))
    {
        // Only long panels have more than one range and then tiles.len()
        // is exactly one. No vector values survive outside a lane guard.
        let mut fp32 = [MixPartial::ZERO; N];
        let mut fp64 = [[0.; 8]; N];
        for first in (0..t.cols).step_by(limits.columns) {
            let mut ok = false;
            let range = first..first + limits.columns;
            lane.guard(|| {
                ok = tiles
                    .iter_mut()
                    .zip(bytes.chunks_exact(tile_bytes))
                    .all(|(out, b)| {
                        // SAFETY: lane guard established wide features. plan()
                        // bounds a complete set of panels or one column range.
                        unsafe {
                            if t.kind == Kind::Q8 {
                                Input::mix_q8(q, b, out, &mut fp32, range.clone())
                            } else if let Some(v) = scaled {
                                mix_exact::<N>(v, b, out)
                            } else {
                                mix_bf16(x, b, out, &mut fp64, range.clone())
                            }
                        }
                    });
            })?;
            if !ok {
                return Err("Q4 HC panel kernel");
            }
        }
    }
    Ok(())
}

#[cfg(not(target_arch = "x86_64"))]
fn worker<const N: usize>(
    _: &Lane,
    _: Tensor,
    _: &[f32],
    _: Option<&[f64]>,
    _: &[Input; N],
    _: &mut [Tile],
    _: &[u8],
    _: usize,
    _: Plan,
) -> Result<()> {
    Err("Q4 HC ISA")
}

#[test]
fn both_widths_charge_all_positions_to_the_same_guard_limits() {
    for kind in [Kind::Q8, Kind::Bf16] {
        for n in [2, 4] {
            for (cols, rows) in [(256, 8192), (8192, 260)] {
                let t = Tensor {
                    cols,
                    rows,
                    kind,
                    experts: 1,
                    start: 0,
                };
                let p = plan(t, n, false).unwrap();
                let large = plan(t, n, true).unwrap();
                assert_eq!(large.columns, cols);
                assert!(large.tiles * 8 * n <= 512);
                assert!(large.tiles * 8 * n * t.bytes(large.columns).unwrap() <= 512 << 10);
                assert_eq!(cols % p.columns, 0);
                assert!(p.tiles * 8 * n <= 128);
                assert!(p.tiles * 8 * n * t.bytes(p.columns).unwrap() <= 128 << 10);
                assert!(cols == p.columns || p.tiles == 1);
                assert!(plan(t, 3, false).is_err());
                assert!(plan(Tensor { rows: 259, ..t }, n, false).is_err());
                assert!(plan(
                    Tensor {
                        kind: Kind::F32,
                        ..t
                    },
                    n,
                    false
                )
                .is_err());
                assert!(plan(Tensor { cols: 2048, ..t }, n, false).is_err());
            }
        }
    }
}
