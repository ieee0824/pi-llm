//! Reuse the Pi's trained draft and decision policy. No proposal, score
//! or runner-up from the draft can become an answer without verification.
use crate::{
    accel::Matrix,
    model::{Format, Kernel, Options},
    net::{Network, Prediction, D, VOCAB},
    panel,
    text::PIECES,
};
#[path = "../../ja/sarashina/src/qwen/proposal.rs"]
mod proposal;
#[allow(unexpected_cfgs)]
#[path = "../../ja/sarashina/src/qwen/route.rs"]
mod route;

const ROUTE_COEFS: &[u8; 88] =
    include_bytes!("../../experiments/2026-12-25-qwen-10tps/assets/route.bin");
const HIDDEN: usize = 512;
const CLASSES: usize = 1024;
const WEIGHTS: usize = (D * 2 + CLASSES) * HIDDEN * 5 / 8;
const N: usize = WEIGHTS + 4 * CLASSES;
const GUIDE: &[u8; N] =
    include_bytes!("../../experiments/2026-12-25-qwen-10tps/assets/search-draft.bin");

// Engine allocates this structure zeroed, once per connection. All fields
// accept zero bits. The draft uses its own fixed QW41 scales even for QW4B.
pub(crate) struct Trio {
    guide: [u8; N],
    prepared: bool,
    recent: route::Recent,
    scores: [f32; 2 * VOCAB],
}

impl Trio {
    pub fn begin(&mut self) {
        self.recent.reset();
        if !self.prepared {
            let mut cursor = 0;
            for (rows, cols) in [(HIDDEN, 2 * D), (CLASSES, HIDDEN)] {
                let end = cursor + rows * cols * 5 / 8;
                panel::pack(
                    Format::QW41,
                    &GUIDE[cursor..end],
                    rows,
                    cols,
                    &mut self.guide[cursor..end],
                );
                cursor = end;
            }
            assert_eq!(cursor, WEIGHTS);
            self.guide[cursor..].copy_from_slice(&GUIDE[cursor..]);
            self.prepared = true;
        }
    }

    // Observe every committed position, including the one after a hit.
    // The history and runner always belong to this one greedy request.
    pub fn propose(
        &mut self,
        last: &[f32],
        embed: Matrix<'_>,
        ids: &[usize],
        runner: usize,
        eligible: bool,
    ) -> Option<usize> {
        let near = self.recent.observe(ids, last);
        if !eligible {
            return None;
        }
        let mut scores = [0.; CLASSES];
        let table = proposal::classify::<HIDDEN>(
            last,
            embed,
            *ids.last()?,
            &mut scores,
            &self.guide,
            |bytes, rows, cols| {
                Matrix::read_as(
                    bytes,
                    rows,
                    cols,
                    Options {
                        format: Format::QW41,
                        kernel: Kernel::Pi,
                    },
                )
            },
        )?;
        proposal::softmax(&mut scores)?;
        route::select(ids, runner, near, table, &scores)
    }

    pub fn pair(
        &mut self,
        net: &mut Network,
        embed: Matrix<'_>,
        norm: &[f32],
        candidate: usize,
    ) -> (Prediction, Option<Prediction>) {
        net.score_pair(embed, norm, &mut self.scores);
        // Score the entire vocabulary. Exclude the reserved padding and do
        // not read the second row if its input ID was not selected.
        let first = Prediction::reference(&self.scores[..PIECES]);
        let extra = (first.best == candidate)
            .then(|| Prediction::reference(&self.scores[VOCAB..VOCAB + PIECES]));
        (first, extra)
    }
}

#[test]
fn draft_table_excludes_padding_and_has_unique_classes() {
    let mut seen = std::collections::BTreeSet::new();
    let ids = &GUIDE[WEIGHTS..];
    for i in 0..CLASSES - 1 {
        let id = crate::sfm::u32at(ids, 4 * i) as usize;
        assert!(id < PIECES && seen.insert(id));
    }
    assert_eq!(crate::sfm::u32at(ids, 4 * (CLASSES - 1)), u32::MAX);
}

// Larger profiles each get a proposal network. Only the target has access to
// the answer path. This table has an explicit abstain class.
const LARGE_D: usize = crate::large::shape::D;
const LARGE_H: usize = 256;
const LARGE_N: usize = (2 * LARGE_D + CLASSES) * LARGE_H * 5 / 8 + 4 * CLASSES;
const LARGE_GUIDE: &[u8; LARGE_N] =
    include_bytes!("../../experiments/2026-12-27-nuc-15-exact/guide.bin");

const THREE_D: usize = crate::coder3::shape::D;
const THREE_N: usize = (2 * THREE_D + CLASSES) * LARGE_H * 5 / 8 + 4 * CLASSES;
const THREE_GUIDE: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/guide-3b.bin"));
pub(super) const HAS_GUIDE3: bool = !THREE_GUIDE.is_empty();
const _: () = assert!(!HAS_GUIDE3 || THREE_GUIDE.len() == THREE_N);

pub(super) struct Guide {
    weights: [u8; THREE_N],
    input: [f32; 2 * THREE_D],
    width: usize,
}

impl Guide {
    pub fn new(format: Format) -> Option<alloc::boxed::Box<Self>> {
        let src: &[u8] = match format {
            Format::QW41Large | Format::QW4BLarge => LARGE_GUIDE,
            Format::QW41Coder3 | Format::QW4BCoder3 if HAS_GUIDE3 => THREE_GUIDE,
            _ => return None,
        };
        // SAFETY: only byte/f32 arrays and a width. No firmware stack temporary.
        let mut g: alloc::boxed::Box<Self> = unsafe { crate::zeroed_box()? };
        g.width = format.width();
        let mut start = 0;
        for (rows, cols) in [(LARGE_H, 2 * g.width), (CLASSES, LARGE_H)] {
            let end = start + rows * cols * 5 / 8;
            panel::pack(
                Format::QW41,
                &src[start..end],
                rows,
                cols,
                &mut g.weights[start..end],
            );
            start = end;
        }
        g.weights[start..src.len()].copy_from_slice(&src[start..]);
        Some(g)
    }

    pub fn width(&self) -> usize {
        self.width
    }

    pub fn candidate(
        &mut self,
        last: &[f32],
        embed: Matrix<'_>,
        id: usize,
        threshold: f32,
    ) -> Option<usize> {
        let mut scores = [0.; CLASSES];
        let ids = proposal::classify_into::<LARGE_H>(
            last,
            embed,
            id,
            &mut scores,
            &self.weights,
            |bytes, rows, cols| {
                Matrix::read_as(
                    bytes,
                    rows,
                    cols,
                    Options {
                        format: Format::QW41,
                        kernel: Kernel::Pi,
                    },
                )
            },
            &mut self.input[..2 * self.width],
        )?;
        proposal::softmax(&mut scores)?;
        // Include abstention when selecting the maximum. Never pass an
        // EOS or a table sentinel to an embedding read.
        let mut k = 0;
        for i in 1..CLASSES {
            if scores[i] > scores[k] {
                k = i;
            }
        }
        if k == CLASSES - 1 || scores[k] < threshold {
            return None;
        }
        let candidate = crate::sfm::u32at(ids, 4 * k) as usize;
        (candidate < 151643).then_some(candidate)
    }
}

#[test]
fn large_guide_has_its_own_embedding_width_and_abstain_class() {
    let guide = Guide::new(Format::QW41Large).unwrap();
    assert_eq!(guide.width(), 1536);
    let other = Guide::new(Format::QW41Coder3);
    assert_eq!(
        other.as_deref().map(Guide::width),
        HAS_GUIDE3.then_some(2048)
    );
    let ids = &guide.weights[LARGE_N - 4 * CLASSES..LARGE_N];
    let mut seen = std::collections::BTreeSet::new();
    for i in 0..CLASSES - 1 {
        let id = crate::sfm::u32at(ids, 4 * i) as usize;
        assert!(id < PIECES && seen.insert(id));
    }
    assert_eq!(crate::sfm::u32at(ids, 4 * (CLASSES - 1)), u32::MAX);
}
