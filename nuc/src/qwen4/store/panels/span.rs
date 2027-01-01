//! Split a projection once, letting each lane advance across slab boundaries.
//! The packed data, 8-row tile order and per-guard limits stay unchanged.
use super::{Matrix, Result, Run};
use crate::qwen4::parallel::Lane;

const TILE: usize = 8;

pub(super) fn project(
    matrix: &Matrix,
    run: &Run,
    stride: usize,
    limit: usize,
    output: &mut [f32],
    kernel: impl Fn(&[u8], &mut [f32]) + Sync,
) -> Result<()> {
    if limit % TILE != 0 {
        return Err("Q4 span guard");
    }
    let (tiles, rem) = output.as_chunks_mut::<TILE>();
    if !rem.is_empty() {
        return Err("Q4 uncovered rows");
    }
    dispatch(
        matrix,
        run,
        stride,
        limit / TILE,
        tiles,
        |lane, block, y| lane.guard(|| kernel(block, y.as_flattened_mut())),
    )
}

/// Each output item holds eight rows, either for one position or for a
/// group of positions. The caller sets the per-guard tile budget accordingly.
pub(super) fn dispatch<T: Send>(
    matrix: &Matrix,
    run: &Run,
    stride: usize,
    limit: usize,
    output: &mut [T],
    apply: impl Fn(&Lane, &[u8], &mut [T]) -> Result<()> + Sync,
) -> Result<()> {
    if stride == 0 || limit == 0 || limit > run.local().single_rows(stride) / TILE {
        return Err("Q4 span guard");
    }
    // Check every slab on the BSP before allowing any lane to write.
    let mut remaining = output.len();
    for slab in matrix.slabs() {
        let n = slab.rows();
        if n == 0
            || n % TILE != 0
            || n / TILE > remaining
            || n.checked_mul(stride) != Some(slab.bytes().len())
        {
            return Err("Q4 slab length");
        }
        remaining -= n / TILE;
    }
    if remaining != 0 || output.is_empty() {
        return Err("Q4 uncovered rows");
    }
    run.split(output, 1, |lane, first, dst| {
        visit(matrix, first, stride, limit, dst, |block, y| {
            apply(lane, block, y)
        })
    })
}

// 'first' is a tile index in the whole matrix. No slice or guard may
// straddle two allocations, even when the lane covers both of them.
fn visit<T>(
    matrix: &Matrix,
    first: usize,
    stride: usize,
    limit: usize,
    mut dst: &mut [T],
    mut apply: impl FnMut(&[u8], &mut [T]) -> Result<()>,
) -> Result<()> {
    let mut skip = first;
    let tile_bytes = stride * TILE;
    for slab in matrix.slabs() {
        let tiles = slab.rows() / TILE;
        if skip >= tiles {
            skip -= tiles;
            continue;
        }
        let count = dst.len().min(tiles - skip);
        let block = &slab.bytes()[skip * tile_bytes..][..count * tile_bytes];
        let (here, rest) = dst.split_at_mut(count);
        for (b, y) in block.chunks(limit * tile_bytes).zip(here.chunks_mut(limit)) {
            apply(b, y)?;
        }
        if rest.is_empty() {
            return Ok(());
        }
        dst = rest;
        skip = 0;
    }
    Err("Q4 uncovered rows")
}

#[cfg(test)]
mod tests {
    use super::super::{Kind, Source, Tensor};
    use super::*;
    use alloc::{vec, vec::Vec};

    const STRIDE: usize = 256 / 32 * 34;
    const LIMIT: usize = 24;

    struct Raw(Vec<u8>);
    impl Source for Raw {
        fn span(&self, offset: usize) -> Option<&[u8]> {
            self.0.get(offset..)
        }
    }

    fn fixture(rows: usize) -> Matrix {
        let t = Tensor {
            kind: Kind::Q8,
            start: 0,
            cols: 256,
            rows,
            experts: 1,
        };
        let mut raw = Raw(vec![0; rows * STRIDE]);
        // Store the absolute row index in the first scale of each row.
        for (index, row) in raw.0.chunks_exact_mut(STRIDE).enumerate() {
            row[..2].copy_from_slice(&(index as u16).to_le_bytes());
        }
        Matrix::pack_with_limit(t, &raw, 32 * STRIDE).unwrap()
    }

    fn indices(block: &[u8], dst: &mut [f32]) {
        assert!(!dst.is_empty() && dst.len() <= LIMIT && dst.len() % TILE == 0);
        assert_eq!(block.len(), dst.len() * STRIDE);
        for (tile, out) in block
            .chunks_exact(TILE * STRIDE)
            .zip(dst.chunks_exact_mut(TILE))
        {
            for (bytes, value) in tile.chunks_exact(2).zip(out) {
                assert_eq!(*value, -1.);
                *value = u16::from_le_bytes([bytes[0], bytes[1]]) as f32;
            }
        }
    }

    #[test]
    fn intersections_preserve_each_tile_even_on_uneven_splits() {
        for rows in [8, 16, 24, 32, 40, 64, 72, 88, 136, 392] {
            let matrix = fixture(rows);
            for width in [1, 2, 4] {
                let run = Run::new("rows", width, false).unwrap();
                let mut out = vec![-1.; rows];
                dispatch(
                    &matrix,
                    &run,
                    STRIDE,
                    LIMIT / TILE,
                    out.as_chunks_mut::<TILE>().0,
                    |_, b, d| {
                        indices(b, d.as_flattened_mut());
                        Ok(())
                    },
                )
                .unwrap();
                assert!(out.iter().copied().eq((0..rows).map(|i| i as f32)));
            }
        }
    }

    #[test]
    fn paired_and_quad_positions_keep_row_order_across_33_slabs() {
        use crate::qwen4::decoder::prefill::{gather, Tile};
        const ROWS: usize = 32 * 32 + 8;
        let matrix = fixture(ROWS);
        assert_eq!(matrix.slabs().len(), 33);
        for n in [2, 4] {
            let run = Run::new("rows", 4, false).unwrap();
            let mut out: Vec<Tile> = vec![[[f32::NAN; TILE]; 4]; ROWS / TILE];
            // Mirror the 2048-column pair/quad guard budgets with a smaller
            // matrix. Encode both axes in the answer to detect transposition.
            let limit = if n == 2 { 3 } else { 1 };
            dispatch(&matrix, &run, STRIDE, limit, &mut out, |_, block, tiles| {
                assert!(!tiles.is_empty() && tiles.len() <= limit);
                assert_eq!(block.len(), tiles.len() * STRIDE * TILE);
                for (packed, tile) in block.chunks_exact(STRIDE * TILE).zip(tiles) {
                    let mut values = [-1.; TILE];
                    indices(packed, &mut values);
                    for (p, slot) in tile[..n].iter_mut().enumerate() {
                        assert!(slot.iter().all(|v| v.is_nan()));
                        *slot = values.map(|v| v + (p * ROWS) as f32);
                    }
                }
                Ok(())
            })
            .unwrap();
            assert_eq!(run.stats().jobs, 1);
            let mut scores = vec![0.; ROWS];
            for p in 0..4 {
                gather(&out, p, &mut scores).unwrap();
                for (row, score) in scores.iter().enumerate() {
                    let expected = if p < n {
                        (p * ROWS + row) as f32
                    } else {
                        f32::NAN
                    };
                    assert_eq!(score.to_bits(), expected.to_bits());
                }
            }
        }
    }

    #[test]
    fn bad_extents_fail_before_any_dispatch() {
        let run = Run::new("rows", 4, false).unwrap();
        for rows in [32, 72] {
            let m = fixture(rows);
            for (n, stride, limit) in [
                (rows - TILE, STRIDE, LIMIT),
                (rows + TILE, STRIDE, LIMIT),
                (rows, STRIDE + 1, LIMIT),
                (rows, 0, LIMIT),
                (rows, usize::MAX, LIMIT),
                (rows, STRIDE, 0),
                (rows, STRIDE, 9),
                (rows, STRIDE, 512),
            ] {
                let mut out = vec![-1.; n];
                assert!(project(&m, &run, stride, limit, &mut out, indices).is_err());
                assert_eq!(run.stats().jobs, 0);
                assert!(out.iter().all(|&v| v == -1.));
            }
        }
    }

    #[test]
    fn one_dispatch_and_balanced_guards() {
        if !crate::qwen4::wide_available() {
            return;
        }
        for rows in [8, 32, 72, 392] {
            let run = Run::new("rows", 4, true).unwrap();
            let mut out = vec![-1.; rows];
            project(&fixture(rows), &run, STRIDE, LIMIT, &mut out, indices).unwrap();
            let stats = run.stats();
            assert_eq!(stats.jobs, usize::from(rows >= 4 * TILE));
            assert!(stats.entered[0] > 0);
            assert_eq!(stats.entered, stats.restored);
            assert_eq!(stats.work.iter().sum::<usize>(), rows / TILE);
            assert!(out.iter().copied().eq((0..rows).map(|i| i as f32)));
        }
    }
}
