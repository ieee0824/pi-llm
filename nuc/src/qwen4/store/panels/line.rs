//! Adjacent pairs of 8-row Q8 panels. Each pair of K blocks occupies
//! exactly 17 cache lines: 1 of scales, then 16 of biased weights.
//! The original tiles stay available to the grouped prefill kernels.
use super::{Cache, Kind, Matrix, Result, Scratch, Tensor};
use alloc::vec::Vec;

const BYTES: usize = 2_233_794_560;
const STRIPE: usize = 1088;

pub(super) fn validate(t: Tensor, m: &Matrix) -> Result<()> {
    let rows = t.rows / 8 * 8;
    if t.kind != Kind::Q8
        || t.experts != 1
        || !matches!(t.cols, 256 | 512 | 2048 | 4096 | 8192)
        || rows == 0
        || rows % 64 != 0
        || m.size() != t.bytes(rows * t.cols)?
        || m.slabs().iter().any(|s| s.rows() % 64 != 0)
    {
        return Err("Q4 line tile extent");
    }
    Ok(())
}

fn pack(cols: usize, src: &[u8], dst: &mut [u8]) -> Result<()> {
    let blocks = cols / 32;
    let tile = blocks * 272;
    let sc = blocks * 16;
    if !matches!(cols, 256 | 512 | 2048 | 4096 | 8192)
        || src.len() != dst.len()
        || src.is_empty()
        || src.len() % (2 * tile) != 0
    {
        return Err("Q4 line pack extent");
    }
    for (pair, out) in src
        .chunks_exact(2 * tile)
        .zip(dst.chunks_exact_mut(2 * tile))
    {
        let (a, b) = pair.split_at(tile);
        for (i, group) in out.chunks_exact_mut(STRIPE).enumerate() {
            // Even A, even B, odd A, odd B. The input is shared within a parity.
            for (j, old) in [a, b, a, b].into_iter().enumerate() {
                let k = 2 * i + j / 2;
                group[16 * j..][..16].copy_from_slice(&old[k * 16..][..16]);
                group[64 + 256 * j..][..256].copy_from_slice(&old[sc + 256 * k..][..256]);
            }
        }
    }
    Ok(())
}

impl Cache {
    pub(in crate::qwen4::store) fn make_lines(&mut self, single: bool) -> Result<usize> {
        if self.line.is_some() {
            return Ok(self.line_bytes());
        }
        let mut lines = Vec::new();
        lines
            .try_reserve_exact(self.matrices.len())
            .map_err(|_| "Q4 line memory")?;
        let (mut count, mut size) = (0, 0);
        for (t, m) in &self.matrices {
            if t.kind != Kind::Q8 {
                lines.push(None);
                continue;
            }
            validate(*t, m)?;
            let new = m.remap(t.bytes(t.cols)?, |a, b| pack(t.cols, a, b))?;
            size += new.size();
            count += 1;
            lines.push(Some(new));
        }
        if (single && (count != 1 || lines.len() != 1))
            || (!single && (count != 303 || size != BYTES))
        {
            return Err("Q4 line catalogue");
        }
        self.line = Some(lines);
        Ok(size)
    }
    fn line_bytes(&self) -> usize {
        self.line
            .as_ref()
            .map_or(0, |all| all.iter().flatten().map(Matrix::size).sum())
    }
    pub(in crate::qwen4::store) fn probe_matrix(&self, line: bool) -> Result<&Matrix> {
        if self.matrices.len() != 1 {
            return Err("Q4 line fixture count");
        }
        if line {
            self.line_matrix(0)
        } else {
            Ok(&self.matrices[0].1)
        }
    }
    pub(super) fn line_matrix(&self, index: usize) -> Result<&Matrix> {
        self.line
            .as_ref()
            .and_then(|v| v.get(index))
            .and_then(Option::as_ref)
            .ok_or("Q4 line not prepared")
    }
}

impl Scratch {
    pub(in crate::qwen4) fn prepare_line(&mut self) -> Result<usize> {
        self.panels
            .as_mut()
            .ok_or("Q4 panels not prepared")?
            .make_lines(false)
    }
    pub(in crate::qwen4) fn line_bytes(&self) -> usize {
        self.panels.as_ref().map_or(0, Cache::line_bytes)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::vec;
    #[test]
    fn aligned_layout_is_a_permutation_of_both_panels() {
        let mut z = 0x7aed75c3u32;
        for width in [256, 512, 2048, 4096, 8192] {
            let n = width / 32;
            let size = 4 * n * 272;
            let old: Vec<_> = (0..size)
                .map(|_| {
                    z = z.wrapping_mul(1664525).wrapping_add(1013904223);
                    (z >> 24) as u8
                })
                .collect();
            let mut new = vec![0; size];
            pack(width, &old, &mut new).unwrap();
            // Decode independently by logical tile, block and byte.
            for (j, source) in old.chunks_exact(272 * n).enumerate() {
                for k in 0..n {
                    let start = ((j / 2) * n / 2 + k / 2) * STRIPE;
                    let slot = (k % 2) * 2 + j % 2;
                    let s = start + 16 * slot;
                    let w = start + 64 + 256 * slot;
                    assert_eq!(new[s..s + 16], source[16 * k..][..16]);
                    assert_eq!(new[w..w + 256], source[16 * n + 256 * k..][..256]);
                }
            }
            assert!(pack(width, &old[..size - 1], &mut new[..size - 1]).is_err());
            assert!(pack(width, &old, &mut new[..size - 1]).is_err());
        }
    }

    #[test]
    fn every_real_slab_has_whole_pairs_per_worker() {
        let mut size = 0;
        let mut count = 0;
        for t in super::super::catalogue().filter(|t| t.kind == Kind::Q8) {
            let stride = t.bytes(t.cols).unwrap();
            let cap = (16 << 20) / stride / 32 * 32;
            let mut rows = t.rows / 8 * 8;
            while rows > 0 {
                let part = rows.min(cap);
                assert_eq!(part % 64, 0);
                assert!(part > 0);
                size += part * stride;
                rows -= part;
            }
            count += 1;
        }
        assert_eq!((count, size), (303, BYTES));
    }
}
