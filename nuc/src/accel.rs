//! QW41 C stores 16 rows together. Each 64-byte line contains 16 words,
//! one per row, with the low nibbles followed logically by the high nibbles.
use crate::net::{activate, F};
use crate::BATCH;

pub fn floats(bytes: &[u8]) -> &[f32] {
    // SAFETY: all bit patterns are valid; QW41 and the x64 guest are little-endian.
    let (before, words, after) = unsafe { bytes.align_to::<f32>() };
    assert!(before.is_empty() && after.is_empty());
    words
}

#[derive(Clone, Copy)]
pub struct Matrix<'a> {
    packed: &'a [u8],
    scales: &'a [f32],
    rows: usize,
    cols: usize,
}

impl<'a> Matrix<'a> {
    pub fn read(bytes: &mut &'a [u8], rows: usize, cols: usize) -> Self {
        assert!(rows.is_multiple_of(16) && cols.is_multiple_of(32));
        let (packed, tail) = bytes.split_at(rows * cols * 5 / 8);
        let scales = &packed[rows * cols / 2..];
        *bytes = tail;
        Self {
            packed,
            scales: floats(scales),
            rows,
            cols,
        }
    }

    fn decode(self, row: usize, dst: &mut [f32]) {
        let start = row / 16 * self.cols * 8 + row % 16 * 4;
        let off = row * (self.cols / 32);
        for (j, v) in dst.as_chunks_mut::<8>().0.iter_mut().enumerate() {
            let pos = start + j * 64;
            let scale = self.scales[off + j / 4];
            let w = &self.packed[pos..pos + 4];
            for i in 0..4 {
                v[i] = ((w[i] & 15) as i32 - 8) as f32 * scale;
                v[i + 4] = ((w[i] >> 4) as i32 - 8) as f32 * scale;
            }
        }
    }

    pub fn extract(self, row: usize, dst: &mut [f32]) {
        assert!(row < self.rows && dst.len() == self.cols);
        self.decode(row, dst);
    }

    pub fn apply(self, x: &[f32], out: &mut [f32]) {
        let n = x.len() / self.cols;
        assert!(n > 0 && n <= BATCH && n * self.cols == x.len() && n * self.rows == out.len());
        let mut w = [0f32; F];
        let w = &mut w[..self.cols];
        for row in 0..self.rows {
            self.decode(row, w);
            for (src, dst) in x
                .chunks_exact(self.cols)
                .zip(out.chunks_exact_mut(self.rows))
            {
                dst[row] = w
                    .iter()
                    .zip(src)
                    .fold(0f64, |s, (&a, &b)| s + a as f64 * b as f64)
                    as f32;
            }
        }
    }

    pub fn gate_up(
        self,
        up: Self,
        x: &[f32],
        gate: &mut [f32],
        out: &mut [f32],
        #[cfg(target_os = "uefi")] check: &mut crate::GateCheck<'_>,
    ) -> bool {
        self.apply(x, gate);
        #[cfg(target_os = "uefi")]
        if let Some(v) = check.verifier.as_mut() {
            check.result = v.check(self.packed, x, gate);
            if check.result.is_err() {
                return false;
            }
        }
        up.apply(x, out);
        activate(gate, 0, F);
        false
    }
}
