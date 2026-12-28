//! A small proposal-only MLP. A conditioned prediction sees the embedding
//! of each earlier guess but never any hidden state from its future rows.
use super::{proposal, CLASSES, LARGE_H, THREE_D};
use crate::{
    accel::Matrix,
    model::{Format, Kernel, Options},
    net::sqrt,
    panel,
    sfm::u32at,
};
use alloc::vec::Vec;

const IND2: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/ind2.bin"));
const IND3: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/ind3.bin"));
const DEP2: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/dep2.bin"));
const DEP3: &[u8] = include_bytes!(concat!(env!("OUT_DIR"), "/dep3.bin"));

#[derive(Clone, Copy, Default, Debug, PartialEq, Eq)]
#[repr(u8)]
enum Kind {
    #[default]
    Off = 0,
    Independent,
    Conditional,
}

// Engine's zeroed storage selects Off. The normal single-proposal mode
// never allocates a continuation model or evaluates one of its scores.
#[derive(Clone, Copy, Default, Debug, PartialEq, Eq)]
pub(crate) struct Rule {
    kind: Kind,
    thresholds: [u8; 3],
}

impl Rule {
    pub(crate) fn parse(name: &str, limit: u8) -> Option<Self> {
        if !(2..=3).contains(&limit) {
            return None;
        }
        let mut fields = name.split('-');
        let kind = match fields.next()? {
            "ind" => Kind::Independent,
            "dep" => Kind::Conditional,
            _ => return None,
        };
        let mut thresholds = [0; 3];
        for (k, cut) in thresholds[..limit as usize].iter_mut().enumerate() {
            let s = fields.next()?;
            if !s.bytes().all(|b| b.is_ascii_digit()) || (s.len() > 1 && s.starts_with('0')) {
                return None;
            }
            *cut = s.parse::<u8>().ok()?;
            if *cut > 100 || k > 0 && *cut == 0 {
                return None;
            }
        }
        fields.next().is_none().then_some(Self { kind, thresholds })
    }

    pub(crate) fn enabled(self) -> bool {
        self.kind != Kind::Off
    }

    pub(crate) fn available(self) -> bool {
        !self.enabled() || !DEP2.is_empty()
    }

    pub(crate) fn start(self, format: Format) -> Result<Option<Extension>, &'static str> {
        if !self.enabled() {
            return Ok(None);
        }
        if format != Format::QW41Coder3 || !self.available() {
            return Err("draft");
        }
        let conditional = self.kind == Kind::Conditional;
        let (bytes2, bytes3) = if conditional {
            (DEP2, DEP3)
        } else {
            (IND2, IND3)
        };
        let offset = usize::from(conditional);
        let second = Head::new(bytes2, offset).ok_or("memory")?;
        let third = if self.thresholds[2] > 0 {
            Some(Head::new(bytes3, offset * 2).ok_or("memory")?)
        } else {
            None
        };
        Ok(Some(Extension {
            conditional,
            thresholds: self.thresholds.map(|x| f32::from(x) / 100.),
            second,
            third,
        }))
    }
}

pub(crate) struct Extension {
    conditional: bool,
    thresholds: [f32; 3],
    second: Head,
    third: Option<Head>,
}

impl Extension {
    // guesses contains only the freestanding first proposal and empty
    // slots. Its length is already bounded by the request's remaining cap.
    pub(crate) fn extend(
        &mut self,
        last: &[f32],
        embed: Matrix<'_>,
        id: usize,
        confidence: f32,
        guesses: &mut [usize],
    ) -> usize {
        assert!(!guesses.is_empty() && guesses.len() <= 3);
        if guesses.len() == 1 || confidence < self.thresholds[0] {
            return 1;
        }
        let n = usize::from(self.conditional);
        let Some((candidate, score)) = self.second.predict(last, embed, id, &guesses[..n]) else {
            return 1;
        };
        if score < self.thresholds[1] {
            return 1;
        }
        guesses[1] = candidate;
        if guesses.len() == 3 {
            if let Some((third, score)) = self
                .third
                .as_mut()
                .and_then(|h| h.predict(last, embed, id, &guesses[..2 * n]))
            {
                if score >= self.thresholds[2] {
                    guesses[2] = third;
                    return 3;
                }
            }
        }
        2
    }
}

pub(crate) struct Head {
    weights: Vec<u8>,
    input: Vec<f32>,
}

impl Head {
    pub(crate) fn new(bytes: &[u8], guesses: usize) -> Option<Self> {
        if guesses > 2 {
            return None;
        }
        let cols = (guesses + 2) * THREE_D;
        let n = (cols + CLASSES) * LARGE_H * 5 / 8;
        if bytes.len() != n + 4 * CLASSES || u32at(bytes, n + 4 * (CLASSES - 1)) != u32::MAX {
            return None;
        }
        if (0..CLASSES - 1).any(|i| u32at(bytes, n + 4 * i) as usize >= crate::text::PIECES) {
            return None;
        }
        let mut weights = Vec::new();
        weights.try_reserve_exact(bytes.len()).ok()?;
        weights.resize(bytes.len(), 0);
        let mut pos = 0;
        for (rows, count) in [(LARGE_H, cols), (CLASSES, LARGE_H)] {
            let end = pos + rows * count * 5 / 8;
            panel::pack(
                Format::QW41,
                &bytes[pos..end],
                rows,
                count,
                &mut weights[pos..end],
            );
            pos = end;
        }
        weights[n..].copy_from_slice(&bytes[n..]);
        let mut input = Vec::new();
        input.try_reserve_exact(cols).ok()?;
        input.resize(cols, 0.);
        Some(Self { weights, input })
    }

    pub(crate) fn predict(
        &mut self,
        last: &[f32],
        embed: Matrix<'_>,
        id: usize,
        guesses: &[usize],
    ) -> Option<(usize, f32)> {
        let n = self.input.len();
        if last.len() != THREE_D
            || guesses.len() + 2 != n / THREE_D
            || id >= 151643
            || guesses.iter().any(|&i| i >= 151643)
        {
            return None;
        }
        self.input[..THREE_D].copy_from_slice(last);
        embed.extract(id, &mut self.input[THREE_D..2 * THREE_D]);
        for (chunk, &token) in self.input[2 * THREE_D..]
            .chunks_exact_mut(THREE_D)
            .zip(guesses)
        {
            embed.extract(token, chunk);
        }
        for chunk in self.input.chunks_exact_mut(THREE_D) {
            let sum = chunk
                .iter()
                .map(|&x| f64::from(x) * f64::from(x))
                .sum::<f64>();
            let inv = (1. / sqrt(sum / (THREE_D as f64) + 1e-12)) as f32;
            for x in chunk {
                *x *= inv;
            }
        }
        let mut data = self.weights.as_slice();
        let options = Options {
            format: Format::QW41,
            kernel: Kernel::Pi,
        };
        let w = Matrix::read_as(&mut data, LARGE_H, n, options);
        let h = Matrix::read_as(&mut data, CLASSES, LARGE_H, options);
        let mut mid = [0.; LARGE_H];
        let mut scores = [0.; CLASSES];
        w.apply(&self.input, &mut mid);
        for x in &mut mid {
            *x = x.max(0.);
        }
        h.apply(&mid, &mut scores);
        proposal::softmax(&mut scores)?;
        let mut k = 0;
        for i in 1..CLASSES {
            if scores[i] > scores[k] {
                k = i;
            }
        }
        let next = u32at(data, 4 * k) as usize;
        (k < CLASSES - 1 && next < 151643).then_some((next, scores[k]))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn limits_must_match_chain_and_every_threshold() {
        assert!(!Rule::default().enabled());
        assert!(Rule::default().start(Format::QW41Large).unwrap().is_none());
        for (limit, good) in [(2, "dep-0-70"), (3, "dep-50-40-30"), (2, "ind-100-1")] {
            let rule = Rule::parse(good, limit).unwrap();
            assert!(rule.enabled());
            assert!(rule.start(Format::QW41Large).is_err());
            assert_eq!(rule.start(Format::QW41Coder3).is_ok(), rule.available());
        }
        for (limit, bad) in [
            (1, "dep-0"),
            (4, "dep-0-1-1-1"),
            (2, "dep-0-0"),
            (2, "ind-0-1-1"),
            (3, "ind-1-1"),
            (2, "dep-00-1"),
            (2, "dep-0-1\n"),
            (2, "dep-0-+1"),
            (3, "dep-0-70-101"),
            (2, "xx-0-1"),
        ] {
            assert!(Rule::parse(bad, limit).is_none());
        }
    }

    #[test]
    fn head_requires_its_exact_width_and_abstention_id() {
        let mut bytes = vec![0u8; super::super::THREE_N];
        assert!(Head::new(&bytes, 0).is_none());
        let n = bytes.len() - 4;
        bytes[n..].copy_from_slice(&u32::MAX.to_le_bytes());
        assert!(Head::new(&bytes, 0).is_some());
        for i in [1, 2, 3, usize::MAX] {
            assert!(Head::new(&bytes, i).is_none());
        }
        bytes[n - 4..n].copy_from_slice(&u32::MAX.to_le_bytes());
        assert!(Head::new(&bytes, 0).is_none());
    }
}
