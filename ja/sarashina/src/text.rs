//! SentencePiece unigram for this specific identity-normalized vocabulary.
use crate::{sfm::u32at, CTX, MAX_PIECE, UNK};

const NAMES: &[u8] = include_bytes!(concat!(env!("SARA_ASSETS"), "/names.bin"));
const OFFSETS: &[u8] = include_bytes!(concat!(env!("SARA_ASSETS"), "/offsets.bin"));
const SCORES: &[u8] = include_bytes!(concat!(env!("SARA_ASSETS"), "/scores.bin"));
const HASHES: &[u8] = include_bytes!(concat!(env!("SARA_ASSETS"), "/hashes.bin"));
#[cfg(all(target_os = "none", feature = "dev-fast"))]
pub(crate) const TABLES: [&[u8]; 4] = [NAMES, OFFSETS, SCORES, HASHES];
const SPACE: &str = "▁";
pub const INPUT: usize = if cfg!(feature = "kv-k8v7") {
    16384
} else {
    4096
};
const BUFFER: usize = 3 * INPUT;
const _: () = assert!(BUFFER <= u16::MAX as usize);

fn name(id: usize) -> &'static [u8] {
    let start = u32at(OFFSETS, id * 4) as usize;
    let end = u32at(OFFSETS, (id + 1) * 4) as usize;
    &NAMES[start..end]
}

fn find(key: &[u8]) -> Option<usize> {
    let mut h = 2166136261u32;
    for &b in key {
        h = (h ^ u32::from(b)).wrapping_mul(16777619);
    }
    let mask = HASHES.len() / 4 - 1;
    let mut at = h as usize & mask;
    loop {
        let id = u32at(HASHES, 4 * at) as usize;
        if id == 0 {
            return None;
        }
        if name(id) == key {
            return Some(id);
        }
        at = (at + 1) & mask;
    }
}

pub struct Tokenizer {
    raw: [u8; BUFFER],
    best: [f32; BUFFER + 1],
    prev: [u16; BUFFER + 1],
    edge: [u32; BUFFER + 1],
}

impl Tokenizer {
    pub fn encode(&mut self, prompt: &str, ids: &mut [usize; CTX]) -> Result<usize, &'static str> {
        if prompt.is_empty() || prompt.len() > INPUT || prompt.contains(SPACE) {
            return Err("prompt");
        }
        let mut n = 0;
        for b in prompt.bytes() {
            if b == b' ' {
                self.raw[n..n + 3].copy_from_slice(SPACE.as_bytes());
                n += 3;
            } else {
                self.raw[n] = b;
                n += 1;
            }
        }
        let s = core::str::from_utf8(&self.raw[..n]).unwrap();
        self.best[0] = 0.0;
        self.best[1..=n].fill(f32::NEG_INFINITY);
        for (i, ch) in s.char_indices() {
            let end = i + ch.len_utf8();
            let mut single = false;
            for j in end..=n.min(i + MAX_PIECE) {
                if let Some(id) = find(&self.raw[i..j]) {
                    single |= j == end;
                    let score = self.best[i] + f32::from_bits(u32at(SCORES, 4 * id));
                    if score > self.best[j] {
                        self.best[j] = score;
                        self.prev[j] = i as u16;
                        self.edge[j] = id as u32;
                    }
                }
            }
            if !single && self.best[i] + UNK > self.best[end] {
                self.best[end] = self.best[i] + UNK;
                self.prev[end] = i as u16;
                self.edge[end] = 0;
            }
        }
        // Backtrack into the output, reserving three IDs for a chat turn.
        ids[0] = 9;
        let mut next = 1;
        let mut j = n;
        while j > 0 {
            let i = self.prev[j] as usize;
            let id = self.edge[j] as usize;
            let width = if id == 0 { j - i } else { 1 };
            if next + width + 2 > CTX {
                return Err("context");
            }
            if id == 0 {
                for &b in self.raw[i..j].iter().rev() {
                    ids[next] = 15 + usize::from(b);
                    next += 1;
                }
            } else {
                ids[next] = id;
                next += 1;
            }
            j = i;
        }
        ids[1..next].reverse();
        ids[next] = 2;
        ids[next + 1] = 8;
        Ok(next + 2)
    }
}

// No serial framing here. The caller escapes control bytes if necessary.
pub fn emit(ids: &[usize], mut send: impl FnMut(u8)) {
    for &id in ids {
        if (15..271).contains(&id) {
            send((id - 15) as u8);
        } else {
            let mut s = name(id);
            while !s.is_empty() {
                if let Some(rest) = s.strip_prefix(SPACE.as_bytes()) {
                    send(b' ');
                    s = rest;
                } else {
                    send(s[0]);
                    s = &s[1..];
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn utf8_and_fallback_round_trip() {
        let mut tok = unsafe { Box::<Tokenizer>::new_zeroed().assume_init() };
        let mut ids = [0; CTX];
        for s in ["日本語でテスト", "  東京 A\u{10ffff}  ", "🍣\t。"] {
            let n = tok.encode(s, &mut ids).unwrap();
            assert_eq!(ids[0], 9);
            assert_eq!(ids[n - 2..n], [2, 8]);
            let mut out = Vec::new();
            emit(&ids[1..n - 2], |b| out.push(b));
            assert_eq!(out, s.as_bytes());
        }
        assert_eq!(tok.encode("▁", &mut ids), Err("prompt"));
        #[cfg(feature = "kv-k8v7")]
        {
            let long = "猫。".repeat(1022);
            assert!(long.len() > 4096);
            assert_eq!(tok.encode(&long, &mut ids), Ok(2047));
            assert_eq!(tok.encode(&(long + "猫。"), &mut ids), Err("context"));
            assert_eq!(tok.encode(&" ".repeat(INPUT), &mut ids), Err("context"));
            assert_eq!(tok.encode(&" ".repeat(INPUT + 1), &mut ids), Err("prompt"));
        }
        // U+10FFFF falls back to four byte IDs. A chat turn reserves
        // three more IDs. Exercise both sides of the configured limit.
        let prefix = "\u{10ffff}".repeat((CTX - 3) / 4);
        assert_eq!(tok.encode(&prefix, &mut ids), Ok(prefix.len() + 3));
        assert_eq!(
            tok.encode(&(prefix + "\u{10ffff}"), &mut ids),
            Err("context")
        );
    }
}
