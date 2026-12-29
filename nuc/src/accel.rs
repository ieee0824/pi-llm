//! QW41 C stores 16 rows together. Each 64-byte line contains 16 words,
//! one per row, with the low nibbles followed logically by the high nibbles.
use crate::model::{Format, Kernel, Options};
use crate::panel::{self, Workers};
use crate::BATCH;
use crate::{coder3, net::activate_slice};

pub fn floats(bytes: &[u8]) -> &[f32] {
    // SAFETY: all bit patterns are valid; QW41 and the x64 guest are little-endian.
    let (before, words, after) = unsafe { bytes.align_to::<f32>() };
    assert!(before.is_empty() && after.is_empty());
    words
}

#[derive(Clone, Copy)]
enum Scales<'a> {
    F32(&'a [f32]),
    BF16(&'a [u16]),
    Panel(Format),
}

impl Scales<'_> {
    #[inline(always)]
    fn get(self, i: usize) -> f32 {
        match self {
            Self::F32(s) => s[i],
            Self::BF16(s) => f32::from_bits(u32::from(s[i]) << 16),
            Self::Panel(_) => unreachable!("panel scales are interleaved with codes"),
        }
    }
}

#[derive(Clone, Copy)]
pub struct Matrix<'a> {
    packed: &'a [u8],
    scales: Scales<'a>,
    kernel: Kernel,
    workers: Option<&'a Workers>,
    rows: usize,
    cols: usize,
}

// Decode a group once for up to BATCH inputs. Vectorize along independent
// rows, preserving the scalar evaluation order along the columns.
macro_rules! tiled {
    ($name:ident, $acc:ty) => {
        fn $name(self, x: &[f32], out: &mut [f32]) {
            let n = x.len() / self.cols;
            let groups = self.cols / 32;
            let mut w = [[0f32; 16]; 32];
            for base in (0..self.rows).step_by(16) {
                let mut sum = [[0 as $acc; 16]; BATCH];
                for group in 0..groups {
                    let off = base * self.cols / 2 + group * 256;
                    let block = &self.packed[off..off + 256];
                    let mut scales = [0f32; 16];
                    for (row, v) in scales.iter_mut().enumerate() {
                        *v = self.scales.get((base + row) * groups + group);
                    }
                    for (line, cols) in block.chunks_exact(64).zip(w.as_chunks_mut::<8>().0) {
                        for (row, code) in line.as_chunks::<4>().0.iter().enumerate() {
                            for j in 0..4 {
                                cols[j][row] = ((code[j] & 15) as i32 - 8) as f32 * scales[row];
                                cols[j + 4][row] = ((code[j] >> 4) as i32 - 8) as f32 * scales[row];
                            }
                        }
                    }
                    for (src, dst) in x.chunks_exact(self.cols).zip(sum.iter_mut()) {
                        let src = &src[group * 32..group * 32 + 32];
                        for (col, &v) in w.iter().zip(src) {
                            for lane in 0..16 {
                                dst[lane] += col[lane] as $acc * v as $acc;
                            }
                        }
                    }
                }
                for (dst, row) in out.chunks_exact_mut(self.rows).zip(&sum[..n]) {
                    for (v, &s) in dst[base..base + 16].iter_mut().zip(row) {
                        *v = s as f32;
                    }
                }
            }
        }
    };
}

impl<'a> Matrix<'a> {
    tiled!(tile64, f64);
    tiled!(tile32, f32);

    pub fn read(bytes: &mut &'a [u8], rows: usize, cols: usize) -> Self {
        Self::read_as(bytes, rows, cols, Options::default())
    }

    pub fn read_as(bytes: &mut &'a [u8], rows: usize, cols: usize, options: Options) -> Self {
        assert!(rows.is_multiple_of(16) && cols.is_multiple_of(32));
        let size = rows * cols / 2 + rows * cols / 32 * options.format.scale_size();
        let (packed, tail) = bytes.split_at(size);
        let scales = &packed[rows * cols / 2..];
        *bytes = tail;
        let scales = if options.kernel.uses_panels() {
            Scales::Panel(options.format)
        } else {
            match options.format {
                Format::QW41 | Format::QW41Large | Format::QW41Coder3 => {
                    Scales::F32(floats(scales))
                }
                Format::QW4B | Format::QW4BLarge | Format::QW4BCoder3 => {
                    // SAFETY: QW4B is little endian and every matrix is 64-byte aligned.
                    let (before, s, after) = unsafe { scales.align_to::<u16>() };
                    assert!(before.is_empty() && after.is_empty());
                    Scales::BF16(s)
                }
            }
        };
        Self {
            packed,
            scales,
            kernel: options.kernel,
            workers: None,
            rows,
            cols,
        }
    }

    /// A guarded input conversion must never expose a stale destination.
    #[cfg(target_os = "uefi")]
    pub(crate) fn aux_failed(self) -> bool {
        self.workers
            .is_some_and(|w| w.aux.enabled() && w.failures.get() != 0)
    }

    #[cfg(target_os = "uefi")]
    pub(crate) fn attention_workers(self) -> Option<&'a Workers> {
        self.workers.filter(|w| w.aux.enabled())
    }

    pub fn with_workers(mut self, workers: &'a Workers) -> Self {
        self.workers = Some(workers);
        self
    }

    fn decode(self, row: usize, dst: &mut [f32]) {
        let start = row / 16 * self.cols * 8 + row % 16 * 4;
        let off = row * (self.cols / 32);
        for (j, v) in dst.as_chunks_mut::<8>().0.iter_mut().enumerate() {
            let pos = start + j * 64;
            let scale = self.scales.get(off + j / 4);
            let w = &self.packed[pos..pos + 4];
            for i in 0..4 {
                v[i] = ((w[i] & 15) as i32 - 8) as f32 * scale;
                v[i + 4] = ((w[i] >> 4) as i32 - 8) as f32 * scale;
            }
        }
    }

    pub fn extract(self, row: usize, dst: &mut [f32]) {
        assert!(row < self.rows && dst.len() == self.cols);
        if let Scales::Panel(format) = self.scales {
            let port = self
                .workers
                .and_then(|w| w.trial.as_ref())
                .map(|t| t.port)
                .unwrap_or_default();
            return panel::extract(format, self.packed, row, dst, port.lanes(self.kernel));
        }
        self.decode(row, dst);
    }

    pub fn apply(self, x: &[f32], out: &mut [f32]) {
        let n = x.len() / self.cols;
        assert!(n > 0 && n <= BATCH && n * self.cols == x.len() && n * self.rows == out.len());
        match self.kernel {
            Kernel::Tile => return self.tile64(x, out),
            Kernel::Fast => return self.tile32(x, out),
            Kernel::Scalar => {}
            _ => {
                let Scales::Panel(format) = self.scales else {
                    unreachable!()
                };
                return panel::apply(
                    format,
                    self.packed,
                    self.rows,
                    self.cols,
                    x,
                    out,
                    self.workers,
                    self.kernel,
                    None,
                );
            }
        }
        let mut w = [0f32; coder3::shape::F];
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
        #[cfg(target_os = "uefi")]
        let audit = check.verifier.is_some();
        #[cfg(not(target_os = "uefi"))]
        let audit = false;
        let shared = self.kernel.shared_ffn();
        #[cfg(all(feature = "host-gpu", not(target_os = "uefi")))]
        let shared = shared
            || self
                .workers
                .and_then(|w| w.offload.as_ref())
                .is_some_and(|r| r.gates.is_some());
        if shared && !audit {
            let Scales::Panel(format) = self.scales else {
                unreachable!()
            };
            assert!(self.rows == up.rows && self.cols == up.cols && self.kernel == up.kernel);
            panel::apply(
                format,
                self.packed,
                self.rows,
                self.cols,
                x,
                gate,
                self.workers,
                self.kernel,
                Some((up.packed, out)),
            );
        } else {
            self.apply(x, gate);
            #[cfg(target_os = "uefi")]
            if self.aux_failed() {
                check.result = Err("ERROR aux matrix");
                return false;
            }
            #[cfg(target_os = "uefi")]
            if let Some(v) = check.verifier.as_mut() {
                check.result = v.check(self.packed, x, gate);
                if check.result.is_err() {
                    return false;
                }
            }
            up.apply(x, out);
        }
        #[cfg(target_os = "uefi")]
        if self.aux_failed() {
            check.result = Err("ERROR aux matrix");
            return false;
        }
        #[cfg(target_os = "uefi")]
        if check.gate.report.enabled() {
            // PORT is restricted to Coder 3B. The completion flag also tells
            // the shared network not to multiply by up a second time.
            if !check.gate.fused(gate, out) {
                check.result = Err("ERROR swiglu check");
            }
            return true;
        }
        #[cfg(nuc_gpu_lab)]
        if let Some(trial) = self.workers.and_then(|w| w.gate.as_ref()) {
            // Both lab arms use the same wide SwiGLU. Failure is sticky and
            // invalidates the request before any prediction can be returned.
            trial.borrow_mut().fused(gate, out);
            return true;
        }
        // All fixed widths are multiples of four. Use the actual FFN stride.
        for row in gate.chunks_exact_mut(self.rows) {
            activate_slice(row);
        }
        false
    }
}

#[test]
fn tiled_matches_explicit_column_order() {
    const R: usize = 48;
    const C: usize = 96;
    for format in [Format::QW41, Format::QW4B] {
        let mut bytes: Vec<u8> = (0..R * C / 2)
            .map(|i| ((i * 113 + i / 71) % 256) as u8)
            .collect();
        let mut scales = Vec::new();
        for i in 0..R * C / 32 {
            let mut scale = ((i * 37 % 203) as f32 - 101.0) / 1157.0;
            let bits = scale.to_bits();
            if format == Format::QW4B {
                bytes.extend_from_slice(&(bits >> 16).to_le_bytes()[..2]);
                scale = f32::from_bits(bits & 0xffff0000);
            } else {
                bytes.extend_from_slice(&bits.to_le_bytes());
            }
            scales.push(scale);
        }
        for n in [1, 3, BATCH] {
            let x: Vec<f32> = (0..n * C)
                .map(|i| ((i * 71 % 183) as f32 - 91.0) / 12.57)
                .collect();
            let mut precise = vec![0f32; n * R];
            let mut fast = vec![0f32; n * R];
            for k in 0..n {
                for r in 0..R {
                    let (mut a, mut b) = (0f64, 0f32);
                    for c in 0..C {
                        let code = bytes[(r / 16 * C / 8 + c / 8) * 64 + r % 16 * 4 + c % 4];
                        let v = if c % 8 < 4 { code & 15 } else { code >> 4 };
                        let w = ((v as i32) - 8) as f32 * scales[(r * C + c) / 32];
                        a += w as f64 * x[k * C + c] as f64;
                        b += w * x[k * C + c];
                    }
                    precise[k * R + r] = a as f32;
                    fast[k * R + r] = b;
                }
            }
            for kernel in [Kernel::Scalar, Kernel::Tile, Kernel::Fast] {
                let mut src = &bytes[..];
                let m = Matrix::read_as(&mut src, R, C, Options { format, kernel });
                assert!(src.is_empty());
                let mut out = vec![f32::NAN; R * n];
                m.apply(&x, &mut out);
                let expected = if kernel == Kernel::Fast {
                    &fast
                } else {
                    &precise
                };
                for (&v, &e) in out.iter().zip(expected) {
                    assert_eq!(v.to_bits(), e.to_bits(), "{format:?} {kernel:?} n={n}");
                }
            }
        }
    }
}
