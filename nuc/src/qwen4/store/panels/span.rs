//! Split a projection once, letting each lane advance across slab boundaries.
//! The packed data, 8-row tile order and per-guard limits stay unchanged.
use super::{Cache, Matrix, Result, Run};

const TILE: usize = 8;

pub(super) fn project(
    matrix: &Matrix,
    run: &Run,
    stride: usize,
    limit: usize,
    output: &mut [f32],
    kernel: impl Fn(&[u8], &mut [f32]) + Sync,
) -> Result<()> {
    if stride == 0 || limit == 0 || limit % TILE != 0 || limit > run.local().single_rows(stride) {
        return Err("Q4 span guard");
    }
    // Check every slab on the BSP before allowing any lane to write.
    let mut remaining = output.len();
    for slab in matrix.slabs() {
        let n = slab.rows();
        if n == 0
            || n % TILE != 0
            || n > remaining
            || n.checked_mul(stride) != Some(slab.bytes().len())
        {
            return Err("Q4 slab length");
        }
        remaining -= n;
    }
    if remaining != 0 || output.is_empty() {
        return Err("Q4 uncovered rows");
    }
    if matrix.slabs().len() == 1 {
        return Cache::project_tiles(matrix, run, stride, limit, output, kernel);
    }
    run.split(output, TILE, |lane, first, dst| {
        visit(matrix, first, stride, limit, dst, |block, y| {
            lane.guard(|| kernel(block, y))
        })
    })
}

// 'first' is a tile index in the whole matrix. No slice or guard may
// straddle two allocations, even when the lane covers both of them.
fn visit(
    matrix: &Matrix,
    first: usize,
    stride: usize,
    limit: usize,
    mut dst: &mut [f32],
    mut apply: impl FnMut(&[u8], &mut [f32]) -> Result<()>,
) -> Result<()> {
    let mut skip = first * TILE;
    for slab in matrix.slabs() {
        if skip >= slab.rows() {
            skip -= slab.rows();
            continue;
        }
        let rows = dst.len().min(slab.rows() - skip);
        let block = &slab.bytes()[skip * stride..][..rows * stride];
        let (here, rest) = dst.split_at_mut(rows);
        for (b, y) in block.chunks(limit * stride).zip(here.chunks_mut(limit)) {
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
                run.split(&mut out, TILE, |_, first, y| {
                    visit(&matrix, first, STRIDE, LIMIT, y, |b, d| {
                        indices(b, d);
                        Ok(())
                    })
                })
                .unwrap();
                assert!(out.iter().copied().eq((0..rows).map(|i| i as f32)));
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
