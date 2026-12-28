//! Host lab adapter for the 3B output projection. It shares the production
//! panel packer, activation quantizer and CPU reference; no OpenCL in the EFI.
use super::*;

pub const ROWS: usize = crate::net::VOCAB;
pub const COLS: usize = crate::coder3::shape::D;
pub const GROUPS: usize = COLS / 32;
pub const FFN: usize = crate::coder3::shape::F;
pub const LAYERS: usize = crate::coder3::shape::LAYERS;
pub const GATE_BYTES: usize = FFN * GROUPS * 20;
pub const BYTES: usize = ROWS * GROUPS * 20;
pub const PIECES: usize = crate::text::PIECES;
pub const INPUT_BYTES: usize = 72 * GROUPS;

const _: () = {
    assert!(core::mem::size_of::<Input>() == 72);
    assert!(core::mem::offset_of!(Input, pairs) == 0);
    assert!(core::mem::offset_of!(Input, correction) == 64);
    assert!(core::mem::offset_of!(Input, factor) == 68);
    assert!(ROWS == 151936 && GROUPS == 64 && cfg!(target_endian = "little"));
};

/// Only accept the specific model used for the archived measurements.
pub fn weights(model: &[u8]) -> Result<Vec<u8>, &'static str> {
    let f = Format::QW41Coder3;
    f.validate(model)?;
    if crate::model::crc32(0, model) != 0x1ef377ed {
        return Err("unexpected 3B model");
    }
    let mut dst = vec![0; BYTES];
    pack_rows::<16>(f, &model[64..64 + BYTES], ROWS, COLS, &mut dst);
    Ok(dst)
}

/// Gate and up are consecutive F-by-D matrices. Use the validated raw model
/// iterator, then keep the same offsets into the packed image.
pub fn gate_offsets(model: &[u8]) -> Result<Vec<usize>, &'static str> {
    let mut offsets = Vec::new();
    Format::QW41Coder3.walk(model, |at, r, c, _| {
        if r == FFN && c == COLS {
            offsets.push(at);
        }
    })?;
    if offsets.len() != 2 * LAYERS || offsets.chunks_exact(2).any(|p| p[0] + GATE_BYTES != p[1]) {
        return Err("gate layout");
    }
    Ok(offsets.into_iter().step_by(2).collect())
}

/// The non-x86 software reference uses four-row panels for its CPU side.
pub fn gate_panel(raw: &[u8], dst: &mut [u8]) {
    assert_eq!(raw.len(), GATE_BYTES);
    assert_eq!(dst.len(), GATE_BYTES);
    pack_rows::<16>(Format::QW41Coder3, raw, FFN, COLS, dst);
}

pub(super) fn as_bytes(input: &[Input]) -> &[u8] {
    // SAFETY: repr(C), no padding (asserted above), shared borrow, little endian.
    unsafe { core::slice::from_raw_parts(input.as_ptr().cast(), core::mem::size_of_val(input)) }
}

pub struct Inputs(Vec<Input>);

impl Inputs {
    pub fn quantize(x: &[f32]) -> Option<Self> {
        if x.len() % COLS != 0
            || !(1..=4).contains(&(x.len() / COLS))
            || !x.iter().all(|v| v.is_finite())
        {
            return None;
        }
        Some(Self(x.chunks_exact(32).map(Input::new).collect()))
    }

    pub fn positions(&self) -> usize {
        self.0.len() / GROUPS
    }

    pub fn bytes(&self) -> &[u8] {
        as_bytes(&self.0)
    }

    pub fn reference(&self, panels: &[u8], result: &mut [f32]) {
        assert!(panels.len() > 0 && panels.len() % (16 * 20 * GROUPS) == 0);
        let rows = panels.len() / (20 * GROUPS);
        assert_eq!(result.len(), rows * self.positions());
        for (x, out) in self
            .0
            .chunks_exact(GROUPS)
            .zip(result.chunks_exact_mut(rows))
        {
            for (p, block) in panels
                .chunks_exact(16 * 20 * GROUPS)
                .zip(out.chunks_exact_mut(16))
            {
                for (lane, four) in block.chunks_exact_mut(4).enumerate() {
                    #[cfg(target_arch = "x86_64")]
                    let [v] = product::<1, false, 16>(p, 320, x, GROUPS, &[], 4 * lane);
                    #[cfg(not(target_arch = "x86_64"))]
                    let [v] = scalar::<1>(p, 320, x, GROUPS, 16, 4 * lane);
                    four.copy_from_slice(&v);
                }
            }
        }
    }
}

pub fn prediction(scores: &[f32]) -> [u32; 4] {
    assert_eq!(scores.len(), ROWS);
    let p = crate::net::Prediction::reference(&scores[..PIECES]);
    [
        p.best as u32,
        p.second as u32,
        p.score.to_bits(),
        p.runner.to_bits(),
    ]
}

mod lab;
pub(super) use lab::accelerate;
#[cfg(nuc_gpu_lab)]
pub use lab::Cpu;
pub use lab::{Offload, Prefill, Request};

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn gate_failure_or_missing_cpu_half_invalidates_request() {
        struct Broken(bool);
        impl Prefill for Broken {
            fn gate(
                &self,
                packed: &[u8],
                x: &[u8],
                out: &mut [f32],
                _up: &mut dyn FnMut(),
                _reference: &mut dyn FnMut(&mut [f32]),
            ) -> Result<(), String> {
                assert_eq!(
                    (packed.len(), x.len(), out.len()),
                    (GATE_BYTES, 16 * INPUT_BYTES, 16 * FFN)
                );
                out.fill(1.);
                if self.0 {
                    Err("dispatch failed".into())
                } else {
                    Ok(())
                }
            }
        }
        let panel = vec![0; GATE_BYTES];
        let x = vec![0.; 16 * COLS];
        for fail in [true, false] {
            let mut w = Workers::new(Kernel::Pi).unwrap();
            w.offload = Some(Request {
                gates: Some(std::rc::Rc::new(Broken(fail))),
                ..Request::default()
            });
            let mut out = vec![3.; 16 * FFN];
            let mut up = vec![2.; 16 * FFN];
            apply(
                Format::QW41Coder3,
                &panel,
                FFN,
                COLS,
                &x,
                &mut out,
                Some(&w),
                Kernel::Pi,
                Some((&panel, &mut up)),
            );
            assert_eq!(w.failures.get(), 1);
            assert!(out.iter().all(|x| x.is_nan()));
        }
    }

    #[test]
    fn fixed_shape_and_activation_layout() {
        assert!(Inputs::quantize(&[]).is_none());
        assert!(Inputs::quantize(&[0.; COLS - 1]).is_none());
        assert!(Inputs::quantize(&[0.; COLS * 5]).is_none());
        assert!(Inputs::quantize(&[f32::NAN; COLS]).is_none());
        let mut src = [0.; COLS];
        src[..4].copy_from_slice(&[-1., 1., 0.5, -0.5]);
        let xs = Inputs::quantize(&src).unwrap();
        assert_eq!(xs.positions(), 1);
        let b = xs.bytes();
        assert_eq!(b.len(), INPUT_BYTES);
        assert_eq!(&b[..8], &[1, 128, 255, 127, 0, 64, 0, 192]);
        assert_eq!(&b[64..68], &[0; 4]);
        assert_eq!(&b[68..72], &(1f32 / 32767.).to_le_bytes());
        assert!(b[72..].iter().all(|&v| v == 0));
    }
}
