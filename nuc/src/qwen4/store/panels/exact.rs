//! Each original weight is nonzero normal BF16 with unbiased exponent
//! -35..=2. A checked power-of-two change makes the top FP64 exponent
//! bits constant. Originals are retained for prefill and exceptional inputs.
use super::{Cache, Kind, Matrix, Result};
use alloc::vec::Vec;
#[cfg(target_arch = "x86_64")]
use core::cell::RefCell;

const N: usize = 112;
pub(super) const BYTES: usize = 351_797_248;
const OOM: &str = "Q4 exact BF16 allocation";

pub(super) struct Exact {
    panels: Vec<Option<Matrix>>,
    #[cfg(target_arch = "x86_64")]
    input: RefCell<Vec<f64>>,
}

pub(in crate::qwen4::store) fn shift(src: &[u8], dst: &mut [u8]) -> Result<()> {
    if src.len() != dst.len() || src.len() % 2 != 0 {
        return Err("Q4 exact BF16 length");
    }
    for (w, d) in src.chunks_exact(2).zip(dst.chunks_exact_mut(2)) {
        let u = u16::from_le_bytes([w[0], w[1]]);
        if !(92..=129).contains(&((u >> 7) & 255)) {
            return Err("Q4 exact BF16 exponent");
        }
        d.copy_from_slice(&(u - (3 << 7)).to_le_bytes());
    }
    Ok(())
}

pub(in crate::qwen4::store) fn convert(x: &[f32], out: &mut [f64]) -> bool {
    if x.is_empty() || x.len() != out.len() {
        return false;
    }
    for (&v, y) in x.iter().zip(out) {
        let bits = v.to_bits() & 0x7fff_ffff;
        if bits != 0 && (bits & 0xffff != 0 || !(36..=251).contains(&(bits >> 23))) {
            return false;
        }
        *y = f64::from(v) * 8.;
    }
    true
}

impl Cache {
    // A one-matrix synthetic cache is constructed only by the pre-upload
    // self-test. It has no access to the resident decoder or its catalogue.
    #[cfg(target_arch = "x86_64")]
    pub(in crate::qwen4::store) fn exact_fixture(&mut self) -> Result<()> {
        let [(t, matrix)] = &self.matrices[..] else {
            return Err("Q4 HC fixture");
        };
        if t.kind != Kind::Bf16 || t.rows != 8 || !matches!(t.cols, 8192 | 256) {
            return Err("Q4 HC fixture shape");
        }
        self.exact = Some(Exact {
            panels: alloc::vec![Some(matrix.remap(t.cols * 2, shift)?)],
            input: RefCell::new(alloc::vec![0.; 4 * t.cols]),
        });
        Ok(())
    }

    pub(in crate::qwen4::store) fn prepare_exact(&mut self) -> Result<usize> {
        if self.exact.is_some() {
            return Ok(BYTES);
        }
        let mut panels = Vec::new();
        panels
            .try_reserve_exact(self.matrices.len())
            .map_err(|_| OOM)?;
        let (mut count, mut bytes) = (0, 0);
        for (t, m) in &self.matrices {
            if t.kind != Kind::Bf16 {
                panels.push(None);
                continue;
            }
            let shared = m.remap(2 * t.cols, shift)?;
            bytes += shared.size();
            count += 1;
            panels.push(Some(shared));
        }
        if count != N || bytes != BYTES {
            return Err("Q4 exact BF16 catalogue");
        }
        #[cfg(target_arch = "x86_64")]
        let input = {
            let mut scratch = Vec::new();
            scratch.try_reserve_exact(4 * 8192).map_err(|_| OOM)?;
            scratch.resize(4 * 8192, 0.);
            RefCell::new(scratch)
        };
        self.exact = Some(Exact {
            panels,
            #[cfg(target_arch = "x86_64")]
            input,
        });
        Ok(BYTES)
    }
    pub(in crate::qwen4::store) fn exact_size(&self) -> usize {
        self.exact
            .as_ref()
            .map_or(0, |e| e.panels.iter().flatten().map(Matrix::size).sum())
    }
}

#[cfg(target_arch = "x86_64")]
impl Exact {
    pub(super) fn batch<'a>(
        &'a self,
        index: usize,
        x: &[f32],
    ) -> Result<Option<(&'a Matrix, core::cell::RefMut<'a, [f64]>)>> {
        let matrix = self
            .panels
            .get(index)
            .and_then(Option::as_ref)
            .ok_or("Q4 exact BF16 panel")?;
        let slot = self
            .input
            .try_borrow_mut()
            .map_err(|_| "Q4 exact BF16 busy")?;
        let Ok(mut scaled) = core::cell::RefMut::filter_map(slot, |v| v.get_mut(..x.len())) else {
            return Err("Q4 exact BF16 batch width");
        };
        // If even one input is out of range use the original BF16 path
        // for the entire projection, including its original FP32 rounding.
        Ok(convert(x, &mut scaled).then_some((matrix, scaled)))
    }

    pub(super) fn project(
        &self,
        i: usize,
        run: &super::Run,
        x: &[f32],
        stride: usize,
        limit: usize,
        out: &mut [f32],
        bits: bool,
    ) -> Result<bool> {
        let matrix = self
            .panels
            .get(i)
            .and_then(Option::as_ref)
            .ok_or("Q4 exact BF16 panel")?;
        let mut slot = self
            .input
            .try_borrow_mut()
            .map_err(|_| "Q4 exact BF16 busy")?;
        let dst = slot.get_mut(..x.len()).ok_or("Q4 exact BF16 width")?;
        if !convert(x, dst) {
            return Ok(false);
        }
        let values: &[f64] = dst;
        Cache::project_tiles(matrix, run, stride, limit, out, |data, y| {
            // SAFETY: only shifted, range-checked data and scaled inputs.
            // project_tiles invokes this with the lane's state guard held.
            unsafe { crate::qwen4::dense::exact_panels(bits, values, data, y) }
        })?;
        Ok(true)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::vec;

    #[test]
    fn signed_words_exponents_and_exact_products() {
        let mut checked = 0;
        for w in 0..=u16::MAX {
            let mut s = [0; 2];
            let ok = shift(&w.to_le_bytes(), &mut s).is_ok();
            let exp = (w >> 7) & 255;
            assert_eq!(ok, (92..=129).contains(&exp));
            if !ok {
                continue;
            }
            checked += 1;
            let bits = i16::from_le_bytes(s) as i64 as u64;
            let widened =
                f64::from_bits(((bits << 45) & 0x87ff_ffff_ffff_ffff) | 0x3800_0000_0000_0000);
            let before = f32::from_bits((w as u32) << 16);
            assert_eq!(widened * 8., f64::from(before));
            for x in [
                0u16,
                0x8000,
                36 << 7,
                (251 << 7) | 127,
                0x8000 | (36 << 7) | 1,
                0x8000 | (251 << 7) | 127,
            ] {
                let a = f32::from_bits((x as u32) << 16);
                let mut input = [0.; 1];
                assert!(convert(&[a], &mut input));
                assert_eq!(
                    (widened * input[0]).to_bits(),
                    f64::from(before * a).to_bits()
                );
            }
        }
        assert_eq!(checked, 2 * 38 * 128);
    }

    #[test]
    fn exceptional_vectors_fall_back_as_a_whole() {
        for x in [
            1,
            1u32 << 16,
            35 << 23,
            252 << 23,
            0x7f800000,
            0xff800000,
            0x7fc01234,
            0x3f800001,
        ] {
            let mut dst = vec![0.; 3];
            assert!(!convert(&[0.25, f32::from_bits(x), 1.], &mut dst));
        }
        assert!(!convert(&[], &mut []));
        assert!(shift(&[0, 0], &mut [0; 1]).is_err());
        assert!(shift(&[1], &mut [0]).is_err());
    }
}

/// Exercise the two weight orientations and independent dependency chains.
pub(in crate::qwen4) fn probe(run: &super::Run, small: bool) -> Result<u64> {
    #[cfg(not(target_arch = "x86_64"))]
    {
        let _ = (run, small);
        Err("Q4 exact needs x86")
    }
    #[cfg(target_arch = "x86_64")]
    {
        use crate::qwen4::{
            dense,
            parallel::ticks,
            store::{decode_probe::check_bits, tiles::Slab},
        };
        use alloc::vec;
        let mut seed = 0xba18_4d3fu32;
        let mut count = 0u64;
        let reps = if small { 1 } else { 8 };
        for (cols, full) in [(256, 8192), (8192, 256), (2048, 64)] {
            let rows = if small { 32 } else { full };
            let stride = 2 * cols;
            let x: Vec<_> = (0..cols)
                .map(|i| {
                    // One extreme product is sufficient. Repeated near-maximum
                    // operands could overflow the final FP32 sum on both paths.
                    let e = if cols == 2048 && i == 1 {
                        251
                    } else {
                        [36, 129, 123, 126, 131, 125, 122, 124][i % 8]
                    };
                    let sign = ((i >> 2) & 1) as u32;
                    f32::from_bits((e << 23) | (sign << 31) | (((i * 43 % 128) as u32) << 16))
                })
                .collect();
            let mut scaled = vec![0.; cols];
            if !convert(&x, &mut scaled) {
                return Err("Q4 exact probe input");
            }
            let mut slab = Slab::new(rows, stride)?;
            let mut gold = Vec::new();
            for tile in slab.bytes_mut().chunks_exact_mut(8 * stride) {
                let mut sums = [0f64; 8];
                for (col, &v) in tile.chunks_exact_mut(16).zip(&x) {
                    for (word, sum) in col.chunks_exact_mut(2).zip(&mut sums) {
                        seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                        let bits = (((seed >> 17) as u16 & 0x7f) | ((seed as u16) & 0x8000))
                            | ((92 + ((seed >> 8) % 38) as u16) << 7);
                        word.copy_from_slice(&bits.to_le_bytes());
                        *sum += f64::from(f32::from_bits((bits as u32) << 16) * v);
                    }
                }
                gold.extend(sums.map(|s| (s as f32).to_bits()));
            }
            let mut adjusted = Slab::new(rows, stride)?;
            shift(slab.bytes(), adjusted.bytes_mut())?;
            let mut out = vec![f32::NAN; rows];
            let plan = run.exact_dense();
            let bytes = if plan.is_some() {
                adjusted.bytes()
            } else {
                slab.bytes()
            };
            for _ in 0..reps {
                let start = ticks();
                run.split(&mut out, 8, |lane, first, y| {
                    let data = &bytes[first * 8 * stride..][..y.len() * stride];
                    let limit = lane.single_rows(stride) / 8 * 8;
                    for (src, dst) in data.chunks(limit * stride).zip(y.chunks_mut(limit)) {
                        // SAFETY: guarded full, checked tiles in the requested layout.
                        lane.guard(|| unsafe {
                            match plan {
                                Some(bits) => dense::exact_panels(bits, &scaled, src, dst),
                                None => dense::panels_bf16(&x, src, dst),
                            }
                        })?;
                    }
                    Ok(())
                })?;
                run.record(2, start);
                run.record_total(start);
                check_bits(&out, &gold)?;
                count += rows as u64;
                out.fill(f32::NAN);
            }
        }
        Ok(count)
    }
}
