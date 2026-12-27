//! Select a compiled network once per request. Each KV cache stays in its
//! own allocation. Only the immediately preceding prompt can be reused.
use crate::{accel::Matrix, coder3, large, model::Format, net};
use alloc::boxed::Box;

pub(super) struct Networks {
    small: Option<Box<net::Network>>,
    large: Option<Box<large::net::Network>>,
    coder3: Option<Box<coder3::net::Network>>,
}

pub(super) enum Target<'a> {
    Small(&'a mut net::Network),
    Large(&'a mut large::net::Network),
    Coder3(&'a mut coder3::net::Network),
}

impl Networks {
    pub fn select(&mut self, format: Format) -> Option<Target<'_>> {
        // SAFETY: all networks consist exclusively of numeric arrays and
        // counters. Avoid stack temporaries of tens of MiB on the EFI stack.
        if format.is_coder3() {
            if self.coder3.is_none() {
                self.coder3 = unsafe { super::zeroed_box() };
            }
            self.coder3.as_deref_mut().map(Target::Coder3)
        } else if format.is_large() {
            if self.large.is_none() {
                self.large = unsafe { super::zeroed_box() };
            }
            self.large.as_deref_mut().map(Target::Large)
        } else {
            if self.small.is_none() {
                self.small = unsafe { super::zeroed_box() };
            }
            self.small.as_deref_mut().map(Target::Small)
        }
    }
}

impl From<large::net::Prediction> for net::Prediction {
    fn from(p: large::net::Prediction) -> Self {
        Self {
            best: p.best,
            score: p.score,
            second: p.second,
            runner: p.runner,
        }
    }
}

impl From<coder3::net::Prediction> for net::Prediction {
    fn from(p: coder3::net::Prediction) -> Self {
        Self {
            best: p.best,
            score: p.score,
            second: p.second,
            runner: p.runner,
        }
    }
}

impl Target<'_> {
    /// Selection rejects incompatible learned kernels before this is called.
    pub fn draft_target(&mut self) -> &mut net::Network {
        match self {
            Self::Small(n) => n,
            Self::Large(_) | Self::Coder3(_) => unreachable!("the trained draft requires 0.5B"),
        }
    }

    pub fn head_row(&self, row: usize) -> &[f32] {
        match self {
            Self::Small(n) => n.head_row(row),
            Self::Large(n) => n.head_row(row),
            Self::Coder3(n) => n.head_row(row),
        }
    }

    pub fn score_rows(&mut self, embed: Matrix<'_>, norm: &[f32], scores: &mut [f32]) {
        match self {
            Self::Small(n) => n.score_rows(embed, norm, scores),
            Self::Large(n) => n.score_rows(embed, norm, scores),
            Self::Coder3(n) => n.score_rows(embed, norm, scores),
        }
    }

    pub fn predict(
        &mut self,
        embed: Matrix<'_>,
        norm: &[f32],
        row: usize,
    ) -> Option<net::Prediction> {
        match self {
            Self::Small(n) => n.predict(embed, norm, row),
            Self::Large(n) => n.predict(embed, norm, row).map(Into::into),
            Self::Coder3(n) => n.predict(embed, norm, row).map(Into::into),
        }
    }

    pub fn advance_with<'file>(
        &mut self,
        file: &'file [u8],
        past: usize,
        ids: &[usize],
        last: bool,
        progress: impl FnMut(usize),
        matrix: impl Fn(&mut &'file [u8], usize, usize) -> Matrix<'file>,
        #[cfg(target_os = "uefi")] check: &mut crate::GateCheck<'_>,
    ) -> Option<net::Prediction> {
        match self {
            Self::Small(n) => n.advance_with(
                file,
                past,
                ids,
                last,
                progress,
                matrix,
                #[cfg(target_os = "uefi")]
                check,
            ),
            Self::Large(n) => n
                .advance_with(
                    file,
                    past,
                    ids,
                    last,
                    progress,
                    matrix,
                    #[cfg(target_os = "uefi")]
                    check,
                )
                .map(Into::into),
            Self::Coder3(n) => n
                .advance_with(
                    file,
                    past,
                    ids,
                    last,
                    progress,
                    matrix,
                    #[cfg(target_os = "uefi")]
                    check,
                )
                .map(Into::into),
        }
    }
}
