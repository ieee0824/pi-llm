//! Qwen4-35B-A3B, pinned text-only GGUF, one active sequence.
//! The host tokenizes the input and decodes token pieces. This module owns
//! every layer, the recurrent states, the KV cache and greedy selection.
use alloc::{vec, vec::Vec};
mod attention;
mod decoder;
mod gdn;
mod hc;
mod math;
mod moe;
mod portable;
mod quant;
mod rounding;
mod store;

pub use store::Source;
type Result<T> = core::result::Result<T, &'static str>;
const D: usize = 2048;
pub const VOCAB: usize = 248320;
const LAYERS: usize = 40;
pub const MAX_CTX: usize = 2048;
pub const FILES: [usize; 3] = [10948032, 27989660224, 4897230240];
pub const TOTAL: usize = FILES[0] + FILES[1] + FILES[2];
pub const CHUNK: usize = 64 << 20;
pub const COUNT: usize = TOTAL.div_ceil(CHUNK);

pub fn page_len(i: usize) -> Option<usize> {
    (i < COUNT).then(|| CHUNK.min(TOTAL - i * CHUNK))
}

trait Weights {
    fn mv(
        &mut self,
        layer: usize,
        name: &str,
        expert: usize,
        input: &[f32],
        output: &mut [f32],
    ) -> Result<()>;
    /// Offsets count tensor elements, not bytes. Global tensors use layer 40.
    fn read(&self, layer: usize, name: &str, offset: usize, output: &mut [f32]) -> Result<()>;
    fn trace(&self, _layer: usize, _label: &str, _values: &[f32]) {}
}

pub struct Runtime {
    decoder: decoder::Decoder,
    scratch: store::Scratch,
}

pub struct Prediction<'a> {
    pub ids: [u32; 2],
    pub logits: &'a [f32],
}

impl Runtime {
    pub fn new(wide: bool) -> Result<Self> {
        let scratch = store::Scratch::new(wide)?;
        Ok(Self {
            decoder: decoder::Decoder::new(),
            scratch,
        })
    }
    pub fn reset(&mut self) {
        self.decoder.reset();
    }
    pub fn vector_calls(&self) -> usize {
        self.scratch.calls()
    }

    pub fn forward(
        &mut self,
        src: &impl Source,
        token: u32,
        project: bool,
    ) -> Result<Option<Prediction<'_>>> {
        let scores = self
            .decoder
            .step(&mut self.scratch.bind(src), token, project)?;
        if project {
            Ok(Some(Prediction {
                ids: decoder::best_two(scores)?,
                logits: scores,
            }))
        } else {
            Ok(None)
        }
    }
}

/// Synthetic blocks exercise signed bytes, scales, minima and cross-lane
/// reductions before the host sends a large model. No data is supplied by
/// the peer. Hardware compares the guarded VNNI path with scalar FP32.
pub fn check(wide: bool) -> Result<usize> {
    let mut scratch = store::Scratch::new(wide)?;
    let mut x = vec![0.0f32; 8192];
    let mut data = vec![0u8; 8192 / 32 * 34 * 8];
    let mut seed = 0x9345_72b1u32;
    let mut next = || {
        seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
        (seed >> 24) as u8
    };
    let mut checked = 0;
    for k in [false, true] {
        for width in [256, 512, 2048, 4096, 8192] {
            for v in &mut x[..width] {
                *v = (next() as i8) as f32 / 37.;
            }
            let (block, bytes) = if k { (256, 144) } else { (32, 34) };
            let stride = width / block * bytes;
            let batch = &mut data[..stride * 8];
            for b in batch.chunks_exact_mut(bytes) {
                for a in &mut *b {
                    *a = next();
                }
                b[1] = 0x28 + (b[1] & 15);
                if k {
                    b[3] = 0x20 + (b[3] & 15);
                }
            }
            checked += scratch.compare(k, &x[..width], batch, stride)?;
        }
    }
    Ok(checked)
}

#[derive(Debug, PartialEq)]
pub struct Question {
    pub tokens: Vec<u32>,
    pub limit: usize,
    pub scores: bool,
}

impl Question {
    /// Parse the part after Q4 ASK. Never allocate by an untrusted count.
    pub fn parse(s: &str) -> Option<Self> {
        let mut args = s.split(' ');
        let limit = args.next()?.parse::<usize>().ok()?;
        if !(1..=128).contains(&limit) {
            return None;
        }
        let scores = match args.next()? {
            "0" => false,
            "1" => true,
            _ => return None,
        };
        let mut tokens = Vec::new();
        for v in args {
            let piece = v.parse::<u32>().ok()?;
            if piece as usize >= VOCAB || tokens.len() + limit > MAX_CTX {
                return None;
            }
            tokens.push(piece);
        }
        (!tokens.is_empty()).then_some(Self {
            tokens,
            limit,
            scores,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn whole_file_accounting_and_prompt_limits() {
        assert_eq!(
            (0..COUNT).map(|i| page_len(i).unwrap()).sum::<usize>(),
            32897838496
        );
        assert_eq!(page_len(64), Some(CHUNK));
        assert_eq!(page_len(COUNT), None);
        assert_eq!(page_len(usize::MAX), None);
        for bad in [
            "",
            "0 1 5",
            "129 0 5",
            "2 0",
            "2 1 248320",
            "2 2 5",
            "1 0 0  5",
            "8 0 -1",
            "1 1 4294967296",
        ] {
            assert!(Question::parse(bad).is_none());
        }
        let q = Question::parse("1 1 0 248319").unwrap();
        assert!(q.scores && q.tokens == [0, 248319]);
        let full = " 1".repeat(MAX_CTX);
        assert!(Question::parse(&format!("1 1{full}")).is_some());
        assert!(Question::parse(&format!("2 1{full}")).is_none());
        assert_eq!(check(false), Ok(80));
        if store::supported() {
            assert_eq!(check(true), Ok(80));
        }
    }
}

pub fn wide_available() -> bool {
    store::supported()
}
pub fn end_token(id: u32) -> bool {
    matches!(id, 248044 | 248046 | 248063..=248065)
}
