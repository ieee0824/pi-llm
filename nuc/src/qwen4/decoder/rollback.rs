//! Preserve all *intermediate* causal states of a two- or four-position
//! verification pass. Position zero always commits. The last state already
//! lives in the decoder, so a complete match needs no data movement.
use super::{AttentionLayer, Decoder, Result, LAYERS, MAX_CTX};
use crate::qwen4::{attention, gdn, hc};
use alloc::vec::Vec;

const FULL: usize = LAYERS / 4;
const LINEAR: usize = LAYERS - FULL;
const EXTRA: usize = 3;

pub(super) struct Rollback {
    linear: Vec<gdn::Rewind>,
    full: Vec<attention::Rewind>,
    ple: Vec<hc::Rewind>,
    width: usize,
    steps: usize,
    lexical: usize,
}

fn slots<T>(count: usize, init: impl Fn() -> Result<T>) -> Result<Vec<T>> {
    let mut slots = Vec::new();
    slots
        .try_reserve_exact(count)
        .map_err(|_| "Q4 verification memory")?;
    for _ in 0..count {
        slots.push(init()?);
    }
    Ok(slots)
}

impl Rollback {
    pub(super) fn new() -> Result<Self> {
        Ok(Self {
            linear: slots(EXTRA * LINEAR, gdn::Rewind::new)?,
            full: slots(EXTRA * FULL, || Ok(attention::Rewind::default()))?,
            ple: slots(EXTRA, hc::Rewind::new)?,
            width: 0,
            steps: 0,
            lexical: 0,
        })
    }

    pub(super) fn before_ple(&mut self, i: usize, mixer: &hc::Hc) -> Result<()> {
        // PLE runs once per position between the first and second layers.
        if self.steps != self.width || self.lexical != i || i >= self.width {
            return Err("Q4 verification PLE order");
        }
        if i > 0 {
            self.ple[i - 1].before(mixer);
        }
        self.lexical += 1;
        Ok(())
    }

    /// Called immediately after each projected attention step, including
    /// the last one. Only the grouped GDN path guarantees a state swap.
    pub(super) fn after(
        &mut self,
        i: usize,
        n: usize,
        l: usize,
        layer: &AttentionLayer,
        proposal: &mut gdn::State,
    ) -> Result<()> {
        if l == 0 && i == 0 && matches!(n, 2 | 4) {
            self.width = n;
            self.steps = 0;
            self.lexical = 0;
        }
        if n != self.width || l >= LAYERS || i >= n || self.steps != l * n + i {
            return Err("Q4 verification traversal");
        }
        match layer {
            AttentionLayer::Linear(g) if l % 4 != 3 => {
                let j = l - l / 4;
                if i > 0 {
                    self.linear[(i - 1) * LINEAR + j].take_previous(proposal);
                }
                if i + 1 < n {
                    self.linear[i * LINEAR + j].save_window(g);
                }
            }
            AttentionLayer::Full(a) if l % 4 == 3 => {
                if i + 1 < n {
                    self.full[i * FULL + l / 4].save(a);
                }
            }
            _ => return Err("Q4 verification layer"),
        }
        self.steps += 1;
        Ok(())
    }

    /// The caller commits positions, header and traces only *after* this
    /// succeeds. Never expose a partial traversal or reuse a consumed slot.
    pub(super) fn restore(&mut self, d: &mut Decoder, committed: usize, n: usize) -> Result<()> {
        if !matches!(n, 2 | 4)
            || self.width != n
            || self.steps != LAYERS * n
            || self.lexical != n
            || !(1..=n).contains(&committed)
            || d.pos > MAX_CTX - n
        {
            return Err("Q4 verification boundary");
        }
        self.width = 0;
        if committed == n {
            return Ok(());
        }
        for i in (committed..n).rev() {
            self.ple[i - 1].restore(&mut d.mixer, d.pos + i)?;
        }
        let slot = committed - 1;
        for (l, layer) in d.layers.iter_mut().enumerate() {
            match layer {
                AttentionLayer::Linear(g) => self.linear[slot * LINEAR + l - l / 4].restore(g),
                AttentionLayer::Full(a) => {
                    self.full[slot * FULL + l / 4].restore(a, d.pos + committed, d.pos + n)?
                }
            }
        }
        Ok(())
    }
}
