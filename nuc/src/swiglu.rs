//! Experimental 3B gate, after the original gate and up matrix products.
//! Only the BSP owns this state. A failed guard invalidates the whole request.
use crate::{net, panel, zeroed_box};
use alloc::{boxed::Box, format, string::String};
mod math;
mod micro;
use math::{Row, F};
pub use micro::bench;

const _: () = assert!(F == crate::coder3::shape::F);

#[derive(Clone, Copy, Default, Debug, PartialEq, Eq)]
#[repr(u8)]
enum Mode {
    #[default]
    Reference = 0, // the all-zero Engine is valid
    Sse,
    Wide,
}

#[derive(Clone, Copy, Default, Debug)]
pub(crate) struct Report {
    mode: Mode,
    check: bool,
    rows: usize,
    restores: usize,
    compared: usize,
    pub(crate) failed: bool,
}

impl Report {
    pub(crate) fn select(name: &str) -> Option<Self> {
        let (check, base) = name
            .strip_prefix("check-")
            .map_or((false, name), |s| (true, s));
        let mode = match base {
            "ref" if !check => Mode::Reference,
            "sse" => Mode::Sse,
            "wide" if panel::wide_available() => Mode::Wide,
            _ => return None,
        };
        Some(Self {
            mode,
            check,
            ..Self::default()
        })
    }

    pub(crate) fn enabled(&self) -> bool {
        self.mode != Mode::Reference
    }

    pub(crate) fn describe(&self) -> String {
        let base = match self.mode {
            Mode::Reference => "ref",
            Mode::Sse => "sse",
            Mode::Wide => "wide",
        };
        let prefix = if self.check { "check-" } else { "" };
        format!(
            "GLUSTATS {prefix}{base} {} {} {} {}",
            self.rows,
            self.restores,
            self.compared,
            u8::from(self.failed)
        )
    }
}

pub(crate) struct Trial {
    pub(crate) report: Report,
    expected: Option<Box<Row>>,
}

fn original(gate: &mut Row, up: &Row) {
    net::activate_slice(gate);
    net::combine::<true>(gate, up);
}

fn matches_reference(first: &Row, second: &Row) -> bool {
    first
        .iter()
        .zip(second)
        .all(|(x, y)| x.is_finite() && x.to_bits() == y.to_bits())
}

impl Trial {
    pub(crate) fn start(report: Report) -> Option<Self> {
        // SAFETY: one row contains only f32 values. Allocate it once,
        // before the first AVX-512 guard, and only when shadowing.
        let expected = if report.check {
            Some(unsafe { zeroed_box::<Row>() }?)
        } else {
            None
        };
        Some(Self { report, expected })
    }

    pub(crate) fn fused(&mut self, gate: &mut [f32], up: &[f32]) -> bool {
        if self.report.failed
            || gate.len() != up.len()
            || gate.is_empty()
            || gate.len() > crate::BATCH * F
            || gate.len() % F != 0
        {
            self.report.failed = true;
            return false;
        }
        for (dst, src) in gate
            .as_chunks_mut::<F>()
            .0
            .iter_mut()
            .zip(up.as_chunks::<F>().0)
        {
            if let Some(temp) = self.expected.as_deref_mut() {
                temp.copy_from_slice(dst);
                original(temp, src);
            }
            match self.report.mode {
                // Used only in microbenchmarks. In normal decoding ref keeps
                // the original activation loop and combine in the shared net.
                Mode::Reference => original(dst, src),
                Mode::Sse => math::narrow(dst, src),
                Mode::Wide => {
                    // SAFETY: a fixed row cannot exceed the checked slices.
                    // The CPU-local guard enables AVX-512 before the call.
                    if !panel::with_wide_state(|| unsafe { math::wide::<2>(dst, src) }) {
                        self.report.failed = true;
                        return false;
                    }
                    self.report.restores += 1;
                }
            }
            if let Some(temp) = self.expected.as_deref() {
                if !matches_reference(temp, dst) {
                    self.report.failed = true;
                    return false;
                }
                self.report.compared += F;
            }
            self.report.rows += 1;
        }
        true
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn accepts_only_exact_supported_shapes_and_commands() {
        for bad in [
            "check-ref",
            "check-check-sse",
            "wide ",
            "sse\nQUIT",
            "",
            "other",
        ] {
            assert!(Report::select(bad).is_none());
        }
        assert_eq!(Report::select("wide").is_some(), panel::wide_available());
        assert_eq!(Report::default().describe(), "GLUSTATS ref 0 0 0 0");
        assert!(!Report::default().enabled());
        let mut trial = Trial::start(Report::select("check-sse").unwrap()).unwrap();
        let mut dst = vec![0.; F];
        let up = vec![1.; F];
        assert!(trial.fused(&mut dst, &up));
        assert_eq!(trial.report.describe(), "GLUSTATS check-sse 1 0 11008 0");
        assert!(!trial.fused(&mut dst, &up[1..]));
        assert!(!trial.fused(&mut dst, &up));
        assert!(trial.report.failed);
        let mut invalid = Trial::start(Report::select("check-sse").unwrap()).unwrap();
        dst[1] = f32::NAN;
        assert!(!invalid.fused(&mut dst, &up));
        assert!(invalid.report.failed);
    }
}
