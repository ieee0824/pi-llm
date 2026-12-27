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
