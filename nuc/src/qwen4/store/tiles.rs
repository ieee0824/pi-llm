//! Immutable eight-row panels, prepared on the BSP before any worker runs.
//! Preserve every GGUF bit, including both bytes of each scale. HC's four
//! extra rows stay in the source and are not counted in the packed size.
use super::{copy_bytes, Kind, Result, Source, Tensor};
use alloc::vec::Vec;

const ROWS: usize = 8;
const MAX_BYTES: usize = 16 << 20;
const OOM: &str = "Q4 panel memory";

pub(super) struct Matrix {
    slabs: Vec<Slab>,
}

pub(super) struct Slab {
    storage: Vec<u8>,
    skip: usize,
    rows: usize,
}

impl Slab {
    pub(super) fn new(rows: usize, stride: usize) -> Result<Self> {
        // The payload is bounded by MAX_BYTES. Reserve once, then never
        // grow the allocation or expose the padding to a kernel.
        let len = rows * stride;
        let mut storage = Vec::<u8>::new();
        storage.try_reserve_exact(len + 63).map_err(|_| OOM)?;
        let skip = storage.as_ptr().align_offset(64);
        if skip > 63 {
            return Err("Q4 panel alignment");
        }
        storage.resize(skip + len, 0);
        Ok(Self {
            storage,
            skip,
            rows,
        })
    }

    pub(super) fn bytes(&self) -> &[u8] {
        &self.storage[self.skip..]
    }

    pub(super) fn bytes_mut(&mut self) -> &mut [u8] {
        &mut self.storage[self.skip..]
    }

    pub(super) fn rows(&self) -> usize {
        self.rows
    }
}

impl Matrix {
    pub(super) fn pack(t: Tensor, src: &impl Source) -> Result<Self> {
        Self::pack_with_limit(t, src, MAX_BYTES)
    }

    pub(super) fn pack_with_limit(t: Tensor, src: &impl Source, limit: usize) -> Result<Self> {
        let rows = if t.rows == 260 { 256 } else { t.rows };
        if t.experts != 1
            || !matches!(t.kind, Kind::Q8 | Kind::Bf16)
            || !matches!(t.cols, 256 | 512 | 2048 | 4096 | 8192)
            || rows == 0
            || rows % ROWS != 0
        {
            return Err("Q4 panel dimensions");
        }
        let stride = t.bytes(t.cols)?;
        let tile = ROWS * stride;
        // Give all four lanes the same number of tiles on full slabs.
        let batch = limit.min(MAX_BYTES) / stride / 32 * 32;
        if batch == 0
            || rows
                .checked_mul(stride)
                .and_then(|n| t.start.checked_add(n))
                .is_none()
        {
            return Err("Q4 panel extent");
        }
        let mut slabs = Vec::new();
        slabs
            .try_reserve_exact(rows.div_ceil(batch))
            .map_err(|_| OOM)?;
        let mut crossing = Vec::new();
        let mut offset = t.start;
        for first in (0..rows).step_by(batch) {
            let mut slab = Slab::new(batch.min(rows - first), stride)?;
            for dst in slab.storage[slab.skip..].chunks_exact_mut(tile) {
                let input = match src.span(offset).and_then(|b| b.get(..tile)) {
                    Some(b) => b,
                    None => {
                        // Only a tile that straddles pages needs a copy.
                        // Reuse one buffer, even for a many-slab matrix.
                        if crossing.is_empty() {
                            crossing.try_reserve_exact(tile).map_err(|_| OOM)?;
                            crossing.resize(tile, 0);
                        }
                        copy_bytes(src, offset, &mut crossing)?;
                        &crossing
                    }
                };
                if t.kind == Kind::Q8 {
                    q8(input, stride, dst);
                } else {
                    bf16(input, stride, dst);
                }
                offset += tile;
            }
            slabs.push(slab);
        }
        Ok(Self { slabs })
    }

    /// Create another immutable view with exactly the original slab boundaries.
    pub(super) fn remap(
        &self,
        stride: usize,
        map: impl Fn(&[u8], &mut [u8]) -> Result<()>,
    ) -> Result<Self> {
        let mut slabs = Vec::new();
        slabs.try_reserve_exact(self.slabs.len()).map_err(|_| OOM)?;
        for old in &self.slabs {
            if old.rows().checked_mul(stride) != Some(old.bytes().len()) {
                return Err("Q4 remap tile layout");
            }
            let mut slab = Slab::new(old.rows(), stride)?;
            map(old.bytes(), slab.bytes_mut())?;
            slabs.push(slab);
        }
        Ok(Self { slabs })
    }

    pub(super) fn slabs(&self) -> &[Slab] {
        &self.slabs
    }

    pub(super) fn size(&self) -> usize {
        self.slabs.iter().map(|s| s.bytes().len()).sum()
    }
}

// For each 32-column block, produce one 16-byte scale vector and two
// 128-byte groups. Each group holds the same 16 columns from all eight rows.
fn q8(input: &[u8], stride: usize, dst: &mut [u8]) {
    const SIGN: u128 = u128::from_ne_bytes([0x80; 16]);
    let rows: [&[[u8; 34]]; ROWS] =
        core::array::from_fn(|r| input[r * stride..][..stride].as_chunks::<34>().0);
    let (scales, weights) = dst.split_at_mut(stride / 34 * 16);
    for (i, (s, w)) in scales
        .as_chunks_mut::<16>()
        .0
        .iter_mut()
        .zip(weights.as_chunks_mut::<256>().0)
        .enumerate()
    {
        let halves = w.as_chunks_mut::<16>().0;
        for (r, row) in rows.iter().enumerate() {
            let block = &row[i];
            s[2 * r..][..2].copy_from_slice(&block[..2]);
            let pair = block[2..].as_chunks::<16>().0;
            halves[r] = (u128::from_ne_bytes(pair[0]) ^ SIGN).to_ne_bytes();
            halves[r + ROWS] = (u128::from_ne_bytes(pair[1]) ^ SIGN).to_ne_bytes();
        }
    }
}

// Transpose eight columns at a time. Keep each BF16 as an opaque byte pair.
fn bf16(input: &[u8], stride: usize, dst: &mut [u8]) {
    let rows: [&[[u8; 16]]; ROWS] =
        core::array::from_fn(|r| input[r * stride..][..stride].as_chunks::<16>().0);
    for (i, tile) in dst.as_chunks_mut::<128>().0.iter_mut().enumerate() {
        for (r, row) in rows.iter().enumerate() {
            let values = row[i].as_chunks::<2>().0;
            for (column, v) in tile.as_chunks_mut::<16>().0.iter_mut().zip(values) {
                column[r * 2..][..2].copy_from_slice(v);
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::qwen4::CHUNK;
    use alloc::vec;

    struct Pages {
        start: usize,
        page: usize,
        data: Vec<u8>,
    }

    impl Source for Pages {
        fn span(&self, off: usize) -> Option<&[u8]> {
            // Unaligned input and absolute page ends, even on a retry.
            let b = self
                .data
                .get(off.checked_sub(self.start)?.checked_add(1)?..)?;
            Some(&b[..b.len().min(self.page - off % self.page)])
        }
    }

    fn fixture(kind: Kind, cols: usize, rows: usize) -> (Tensor, Pages) {
        // The first FP16 or BF16 itself straddles a 64 MiB boundary.
        let start = 2 * CHUNK - 1;
        let t = Tensor {
            kind,
            start,
            cols,
            rows,
            experts: 1,
        };
        let mut data = vec![0; 1 + t.bytes(cols * rows).unwrap()];
        let mut seed = 0x7843_u32;
        for a in &mut data {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            *a = (seed >> 24) as u8;
        }
        // Negative zero at the page split, then the two signed Q8 extrema.
        data[1..5].copy_from_slice(&[0, 0x80, 0x80, 0x7f]);
        (
            t,
            Pages {
                start,
                page: CHUNK,
                data,
            },
        )
    }

    // Independent scalar inverse by logical (row, column). Check all bits,
    // including scale payloads, signed zeros and both weight sign extremes.
    fn round_trip(m: &Matrix, t: Tensor, expected: &[u8]) {
        let stride = t.bytes(t.cols).unwrap();
        assert_eq!(m.size(), expected.len());
        let mut restored = Vec::new();
        for (i, s) in m.slabs().iter().enumerate() {
            assert_eq!(s.bytes().len(), s.rows() * stride);
            assert!(s.bytes().len() <= MAX_BYTES);
            if i + 1 < m.slabs().len() {
                assert_eq!(s.rows() % 32, 0);
            }
            for tile in s.bytes().chunks_exact(8 * stride) {
                assert_eq!(tile.as_ptr().align_offset(64), 0);
                for r in 0..8 {
                    if t.kind == Kind::Q8 {
                        for b in 0..t.cols / 32 {
                            let scale = 16 * b + 2 * r;
                            restored.extend_from_slice(&tile[scale..scale + 2]);
                            for c in 0..32 {
                                let off = t.cols / 2 + b * 256 + c / 16 * 128 + r * 16 + c % 16;
                                restored.push(tile[off] ^ 0x80);
                            }
                        }
                    } else {
                        for c in 0..t.cols {
                            let off = 16 * c + 2 * r;
                            restored.extend_from_slice(&tile[off..off + 2]);
                        }
                    }
                }
            }
        }
        assert!(restored == expected);
    }

    #[test]
    fn layouts_are_reversible_across_pages_and_tiles() {
        for kind in [Kind::Q8, Kind::Bf16] {
            for cols in [256, 512, 2048, 4096, 8192] {
                let (t, src) = fixture(kind, cols, 16);
                let m = Matrix::pack(t, &src).unwrap();
                round_trip(&m, t, &src.data[1..]);
            }
        }
    }

    #[test]
    fn slab_boundaries_and_missing_input() {
        for kind in [Kind::Q8, Kind::Bf16] {
            let (t, mut src) = fixture(kind, 256, 72);
            src.page = 97;
            let limit = t.bytes(t.cols).unwrap() * 47;
            let m = Matrix::pack_with_limit(t, &src, limit).unwrap();
            assert_eq!(
                m.slabs().iter().map(Slab::rows).collect::<Vec<_>>(),
                [32, 32, 8]
            );
            round_trip(&m, t, &src.data[1..]);
            src.data.pop();
            assert!(Matrix::pack_with_limit(t, &src, limit).is_err());
        }
    }

    #[test]
    fn hc_leaves_four_rows_in_the_original_source() {
        for kind in [Kind::Q8, Kind::Bf16] {
            let (t, mut src) = fixture(kind, 256, 260);
            src.data.truncate(1 + t.bytes(t.cols * 256).unwrap());
            let m = Matrix::pack(t, &src).unwrap();
            assert_eq!(m.slabs()[0].rows(), 256);
            round_trip(&m, t, &src.data[1..]);
        }
    }

    #[test]
    fn rejects_unsupported_shapes_and_overflow() {
        let (t, src) = fixture(Kind::Q8, 256, 16);
        for bad in [
            Tensor {
                kind: Kind::Q4,
                ..t
            },
            Tensor {
                kind: Kind::F32,
                ..t
            },
            Tensor { cols: 128, ..t },
            Tensor { rows: 0, ..t },
            Tensor { rows: 12, ..t },
            Tensor {
                rows: usize::MAX - 7,
                ..t
            },
            Tensor {
                start: usize::MAX,
                ..t
            },
            Tensor { experts: 2, ..t },
        ] {
            assert!(Matrix::pack(bad, &src).is_err());
        }
    }
}
