//! Exactly one cache boundary, after the fixed system and user headers.
//! The same pinned weights, layout and run configuration are required.
//! This template never contains user input. Separate, opt-in session
//! checkpoints keep their attention data in the running decoder.
use super::{AttentionLayer, Decoder, Result};
use crate::qwen4::{Run, Runtime};
use alloc::vec::Vec;

// Produced by reference.cpp with the pinned tokenizer. Textual equality
// would be insufficient when the first user character merges with '\n'.
pub(super) const IDS: [u32; 16] = [
    248045, 8678, 198, 24342, 286, 4879, 369, 716, 310, 974, 13, 248046, 198, 248045, 846, 198,
];
pub(in crate::qwen4) const LEN: usize = IDS.len();
const FLOATS: usize = 30 * (32 * 128 * 128 + 8192 * 3) + 10 * (2 * 512 * LEN) + 9 * 8192;

pub struct Template {
    data: Vec<f32>,
}

pub(in crate::qwen4) struct History<'a> {
    pub(super) data: &'a mut [f32],
    pub(super) offset: usize,
    pub(in crate::qwen4) restoring: bool,
}

impl History<'_> {
    pub(in crate::qwen4) fn block(&mut self, values: &mut [f32]) -> Result<()> {
        let end = self.offset + values.len();
        let part = self
            .data
            .get_mut(self.offset..end)
            .ok_or("Q4 template size")?;
        if self.restoring {
            values.copy_from_slice(part);
        } else {
            part.copy_from_slice(values);
        }
        self.offset = end;
        Ok(())
    }
}

impl Template {
    pub const POSITIONS: usize = LEN;
    pub const BYTES: usize = FLOATS * core::mem::size_of::<f32>();

    pub fn eligible(tokens: &[u32], run: &Run) -> bool {
        run.kv() && tokens.len() > LEN && tokens.starts_with(&IDS)
    }

    fn blank() -> Result<Self> {
        let mut data = Vec::new();
        data.try_reserve_exact(FLOATS)
            .map_err(|_| "Q4 template memory")?;
        data.resize(FLOATS, 0.);
        Ok(Self { data })
    }

    pub fn capture(rt: &mut Runtime) -> Result<Self> {
        let mut t = Self::blank()?;
        t.transfer(&mut rt.decoder, false)?;
        Ok(t)
    }

    pub fn restore(&mut self, rt: &mut Runtime) -> Result<()> {
        self.transfer(&mut rt.decoder, true)
    }

    fn transfer(&mut self, d: &mut Decoder, restoring: bool) -> Result<()> {
        if self.data.len() != FLOATS || (!restoring && (!d.valid || d.pos != LEN || !d.is_header)) {
            return Err("Q4 template boundary");
        }
        d.valid = false;
        if restoring {
            d.saved.fill(0);
        }
        let mut copy = History {
            data: &mut self.data,
            offset: 0,
            restoring,
        };
        d.mixer
            .checkpoint(&mut copy, LEN, [IDS[LEN - 1], IDS[LEN - 2]])?;
        for layer in &mut d.layers {
            match layer {
                AttentionLayer::Linear(g) => g.template(&mut copy)?,
                AttentionLayer::Full(a) => a.template(&mut copy)?,
            }
        }
        if copy.offset != FLOATS {
            return Err("Q4 template length");
        }
        d.pos = LEN;
        d.is_header = true;
        d.valid = true;
        Ok(())
    }

    /// Exercise both directions without a model. An index-specific pattern
    /// also catches shifted offsets, short copies and stale scratch buffers.
    pub fn probe() -> Result<usize> {
        let pattern = |i: usize| 0x3e80_0000 ^ i as u32;
        let mut t = Self::blank()?;
        let mut d = Decoder::new();
        if t.transfer(&mut d, false).is_ok() {
            return Err("Q4 early snapshot");
        }
        for (i, x) in t.data.iter_mut().enumerate() {
            *x = f32::from_bits(pattern(i));
        }
        t.transfer(&mut d, true)?;
        t.data.fill(0.);
        t.transfer(&mut d, false)?;
        if t.data
            .iter()
            .enumerate()
            .any(|(i, x)| x.to_bits() != pattern(i))
        {
            return Err("Q4 template round trip");
        }
        d.is_header = false;
        if t.transfer(&mut d, false).is_ok() {
            return Err("Q4 unexpected header");
        }
        d.reset();
        t.data.pop();
        if t.transfer(&mut d, true).is_ok() || d.pos != 0 {
            return Err("Q4 short template");
        }
        Ok(Self::BYTES)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn template_state_round_trip() {
        assert_eq!(Template::probe(), Ok(66_813_952));
    }

    #[test]
    fn exact_ids_require_one_more_token_and_tiled_kv() {
        let plain = Run::new("base", 1, false).unwrap();
        let tiled = Run::new("experts", 4, false).unwrap();
        let mut ids = IDS.to_vec();
        assert!(!Template::eligible(&ids, &tiled));
        ids.push(9);
        assert!(Template::eligible(&ids, &tiled));
        assert!(!Template::eligible(&ids, &plain));
        for i in 0..LEN {
            ids[i] ^= 1;
            assert!(!Template::eligible(&ids, &tiled));
            ids[i] ^= 1;
        }
    }
}
