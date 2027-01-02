//! Opt-in, single-branch conversation state. Only the recurrent layers and
//! PLE need copying. K/V and the QSA index stay in their chronological slots.
//! A checkpoint always includes a complete index, even in the dense region.
//! The owner matches the complete token prefix, conversation and execution plan
//! before restoration. The decoder independently checks that the rows are live.
use super::{prefix, AttentionLayer, Decoder, Result, MAX_CTX};
use crate::qwen4::Runtime;
use alloc::vec::Vec;
use core::sync::atomic::{AtomicU64, Ordering};

pub(super) const ALIGN: usize = 16;
const FLOATS: usize = 30 * (32 * 128 * 128 + 8192 * 3) + 9 * 8192;

// Unique across decoders, including when an old decoder's storage is recycled.
// Only the owner of a particular decoder modifies its table of live tags.
static NEXT_TAG: AtomicU64 = AtomicU64::new(1);

pub struct Checkpoint {
    data: Vec<f32>,
    pos: usize,
    tag: u64,
    prev: [u32; 2],
    header: bool,
}

impl Checkpoint {
    pub const BYTES: usize = FLOATS * core::mem::size_of::<f32>();

    /// Body end is an exclusive count without the assistant control tokens.
    /// Keep at least one ordinary ID for BPE merges at the next turn. The
    /// returned boundaries are deepest first, with zero for unavailable slots.
    pub fn candidates(body_end: usize, slots: usize) -> [usize; 2] {
        if !(1..=MAX_CTX).contains(&body_end) || !(1..=2).contains(&slots) {
            return [0; 2];
        }
        let last = (body_end - 1) / ALIGN * ALIGN;
        core::array::from_fn(|i| {
            let pos = last.saturating_sub(i * ALIGN);
            if i < slots && pos > prefix::LEN {
                pos
            } else {
                0
            }
        })
    }

    pub fn new() -> Result<Self> {
        let mut data = Vec::new();
        data.try_reserve_exact(FLOATS)
            .map_err(|_| "Q4 session memory")?;
        data.resize(FLOATS, 0.);
        Ok(Self {
            data,
            pos: 0,
            tag: 0,
            prev: [0; 2],
            header: false,
        })
    }

    pub fn position(&self) -> usize {
        self.pos
    }

    pub fn capture(&mut self, rt: &mut Runtime, tokens: &[u32], pos: usize) -> Result<()> {
        self.save(&mut rt.decoder, tokens, pos)
    }

    pub fn restore(&mut self, rt: &mut Runtime, tokens: &[u32]) -> Result<()> {
        self.resume(&mut rt.decoder, tokens)
    }

    pub(super) fn save(&mut self, d: &mut Decoder, tokens: &[u32], pos: usize) -> Result<()> {
        self.pos = 0;
        if !d.valid
            || d.pos != pos
            || pos <= prefix::LEN
            || pos % ALIGN != 0
            || pos >= tokens.len()
            || tokens.len() > MAX_CTX
            || tokens.starts_with(&prefix::IDS) != d.is_header
        {
            return Err("Q4 session boundary");
        }
        self.header = d.is_header;
        self.prev = [tokens[pos - 1], tokens[pos - 2]];
        self.transfer(d, pos, false)?;
        let mark = &mut d.saved[pos / ALIGN];
        if *mark == 0 {
            *mark = NEXT_TAG
                .fetch_update(Ordering::Relaxed, Ordering::Relaxed, |tag| {
                    tag.checked_add(1)
                })
                .map_err(|_| "Q4 session tag")?;
        }
        self.tag = *mark;
        self.pos = pos;
        Ok(())
    }

    pub(super) fn resume(&mut self, d: &mut Decoder, tokens: &[u32]) -> Result<()> {
        let p = self.pos;
        if !d.valid
            || p == 0
            || p > d.pos
            || p >= tokens.len()
            || tokens.len() > MAX_CTX
            || self.tag == 0
            || d.saved[p / ALIGN] != self.tag
            || tokens.starts_with(&prefix::IDS) != self.header
            || [tokens[p - 1], tokens[p - 2]] != self.prev
        {
            return Err("Q4 stale session checkpoint");
        }
        for layer in &d.layers {
            if let AttentionLayer::Full(a) = layer {
                if !a.live_cursor(d.pos) {
                    return Err("Q4 stale session KV");
                }
            }
        }
        d.saved[p / ALIGN + 1..].fill(0);
        self.transfer(d, p, true)
    }

    fn transfer(&mut self, d: &mut Decoder, pos: usize, restoring: bool) -> Result<()> {
        d.valid = false;
        let mut copy = prefix::History {
            data: &mut self.data,
            offset: 0,
            restoring,
        };
        d.mixer.checkpoint(&mut copy, pos, self.prev)?;
        for layer in &mut d.layers {
            match layer {
                AttentionLayer::Linear(g) => g.template(&mut copy)?,
                AttentionLayer::Full(a) => a.checkpoint(pos, restoring)?,
            }
        }
        if copy.offset != FLOATS {
            return Err("Q4 session length");
        }
        d.pos = pos;
        d.is_header = self.header;
        d.valid = true;
        Ok(())
    }
}

impl Checkpoint {
    /// Model-free UEFI probe. Seed a long-context decoder at a completed
    /// tile, save it, overwrite transient states and verify a bitwise rewind.
    pub fn probe() -> Result<usize> {
        const P: usize = 2064;
        let mut t = Self::new()?;
        let mut d = Decoder::new();
        let mut ids = alloc::vec![88; P + 32];
        ids[P - 1] = 248_044; // EOS resets the PLE ID pair but not its history.
        if t.save(&mut d, &ids, P).is_ok() || t.resume(&mut d, &ids).is_ok() {
            return Err("Q4 early session");
        }
        let pattern = |i: usize| 0x3e80_0000 ^ i as u32;
        for (i, x) in t.data.iter_mut().enumerate() {
            *x = f32::from_bits(pattern(i));
        }
        d.enable_index();
        t.prev = [ids[P - 1], ids[P - 2]];
        t.transfer(&mut d, P, true)?;
        t.data.fill(0.);
        t.save(&mut d, &ids, P)?;
        if t.data
            .iter()
            .enumerate()
            .any(|(i, x)| x.to_bits() != pattern(i))
        {
            return Err("Q4 session capture");
        }
        for layer in &mut d.layers {
            if let AttentionLayer::Linear(g) = layer {
                g.reset();
            }
        }
        d.mixer.reset();
        // Losing even one layer's index must fail before changing any cursor.
        let AttentionLayer::Full(a) = &mut d.layers[3] else {
            return Err("Q4 session attention");
        };
        a.index.enabled = false;
        if t.resume(&mut d, &ids) != Err("Q4 stale session KV") {
            return Err("Q4 session index mismatch");
        }
        d.enable_index();
        t.resume(&mut d, &ids)?;
        t.data.fill(0.);
        t.save(&mut d, &ids, P)?;
        if t.data
            .iter()
            .enumerate()
            .any(|(i, x)| x.to_bits() != pattern(i))
        {
            return Err("Q4 session round trip");
        }
        d.reset();
        d.enable_index();
        t.transfer(&mut d, P, true)?;
        if t.resume(&mut d, &ids).is_ok() {
            return Err("Q4 stale session accepted");
        }
        Ok(Self::BYTES)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn session_snapshot_round_trip() {
        assert_eq!(Checkpoint::probe(), Ok(66_158_592));
    }

    #[test]
    fn checkpoints_strictly_before_body_end() {
        for end in [0, 1, 15, 16, 17, 31, 32, MAX_CTX + 1, usize::MAX] {
            assert_eq!(Checkpoint::candidates(end, 2), [0, 0]);
        }
        for end in 33..=MAX_CTX {
            let [a, b] = Checkpoint::candidates(end, 2);
            assert_eq!(a % 16, 0);
            assert!(a < end && end <= a + 16);
            assert_eq!(b, if a == 32 { 0 } else { a - 16 });
            assert_eq!(Checkpoint::candidates(end, 1), [a, 0]);
        }
        assert_eq!(Checkpoint::candidates(4059, 2), [4048, 4032]);
        assert_eq!(Checkpoint::candidates(4059, 3), [0, 0]);
        assert_eq!(Checkpoint::candidates(4059, 0), [0, 0]);
    }
}
