//! Request-local, greedy repetition penalties. Keep two independent masks:
//! the second may see the proposed ID, the first must never see it.
use crate::text::PIECES;

#[derive(Clone, Copy, Debug, PartialEq)]
pub(crate) struct Rule {
    pub order: u8,
    pub hundredths: u16,
}

impl Rule {
    pub const OFF: Self = Self {
        order: 1,
        hundredths: 100,
    };

    // %NPPP, e.g. %1105 or %4120, followed immediately by the length.
    pub fn parse(s: &str) -> Result<(Self, &str), &'static str> {
        let Some(raw) = s.strip_prefix('%') else {
            return Ok((Self::OFF, s));
        };
        let spec = raw.get(..4).ok_or("penalty")?;
        if !spec.as_bytes().iter().all(u8::is_ascii_digit) {
            return Err("penalty");
        }
        let order = spec.as_bytes()[0] - b'0';
        let hundredths = spec[1..].parse::<u16>().map_err(|_| "penalty")?;
        if !matches!(order, 1 | 4) || !(100..=200).contains(&hundredths) {
            return Err("penalty");
        }
        Ok((Self { order, hundredths }, &raw[4..]))
    }
}

// Zero-initialized with the network, never allocated on the ARM stack.
pub(crate) struct Mask {
    bits: [u32; PIECES.div_ceil(32)],
    factor: f32,
}

impl Mask {
    fn mark(&mut self, id: usize, factor: f32) {
        self.bits[id / 32] |= 1 << (id % 32);
        self.factor = factor;
    }

    // No pointer to the request or the speculative KV survives this call.
    // The virtual last ID participates in both the suffix and the windows.
    pub fn prepare(&mut self, rule: Rule, output: &[usize], proposal: Option<usize>) {
        if self.factor != 0. {
            self.bits.fill(0);
            self.factor = 0.;
        }
        if rule.hundredths <= 100 {
            return;
        }
        let factor = rule.hundredths as f32 / 100.;
        if rule.order == 1 {
            for &id in output {
                self.mark(id, factor);
            }
            if let Some(id) = proposal {
                self.mark(id, factor);
            }
            return;
        }
        let n = output.len();
        if n + usize::from(proposal.is_some()) < 4 {
            return;
        }
        let key = match proposal {
            Some(id) => [output[n - 2], output[n - 1], id],
            None => [output[n - 3], output[n - 2], output[n - 1]],
        };
        for w in output.windows(4) {
            if w[0] == key[0] && w[1] == key[1] && w[2] == key[2] {
                self.mark(w[3], factor)
            }
        }
        if let Some(id) = proposal {
            if output[n - 3..] == key {
                self.mark(id, factor)
            }
        }
    }

    #[inline]
    pub(crate) fn hit(&self, id: usize) -> bool {
        self.bits[id / 32] & (1 << (id % 32)) != 0
    }

    #[inline]
    pub fn score(&self, id: usize, v: f32) -> f32 {
        if self.hit(id) {
            discount(v, self.factor)
        } else {
            v
        }
    }

    pub fn indexed(&self, ids: &[u32], scores: &mut [f32]) {
        if self.factor == 0. {
            return;
        }
        for (&id, s) in ids.iter().zip(scores) {
            *s = self.score(id as usize, *s);
        }
    }

    pub fn dense(&self, offset: usize, scores: &mut [f32]) {
        if self.factor == 0. {
            return;
        }
        // Both the full vocabulary and the rescue tail start on a word.
        assert!(offset % 32 == 0 && offset + scores.len() <= PIECES);
        for (block, &mask) in scores.chunks_mut(32).zip(&self.bits[offset / 32..]) {
            let mut word = mask;
            while word != 0 {
                let i = word.trailing_zeros() as usize;
                if i < block.len() {
                    block[i] = discount(block[i], self.factor);
                }
                word &= word - 1;
            }
        }
    }

    // A penalty cannot promote another ID past two unaffected winners.
    // If either is touched, two scores alone are insufficient: a previously
    // third-ranked ID could win. Re-evaluate the entire vocabulary then.
    pub fn needs_dense(&self, top: &super::Prediction) -> bool {
        self.factor != 0. && (self.hit(top.best) || self.hit(top.second))
    }
}

#[inline]
fn discount(v: f32, k: f32) -> f32 {
    if v < 0. {
        v * k
    } else {
        v / k
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::net::Prediction;

    fn mask() -> Mask {
        Mask {
            bits: [0; PIECES.div_ceil(32)],
            factor: 0.,
        }
    }
    #[test]
    fn wire_boundaries() {
        assert_eq!(Rule::parse("256").unwrap(), (Rule::OFF, "256"));
        assert_eq!(
            Rule::parse("%1105256").unwrap(),
            (
                Rule {
                    order: 1,
                    hundredths: 105
                },
                "256"
            )
        );
        assert_eq!(Rule::parse("%42004").unwrap().1, "4");
        for v in [
            "%", "%1", "%1+10", "%21ab", "%2105", "%1201", "%4099", "%あい",
        ] {
            assert!(Rule::parse(v).is_err(), "{v}")
        }
    }
    #[test]
    fn output_only_once_and_rerank() {
        let mut m = mask();
        let rule = Rule {
            order: 1,
            hundredths: 120,
        };
        m.prepare(rule, &[0, 1, 0, 3, PIECES - 1], None);
        let mut s = [11., 10.9, 10., -2., -1.];
        assert!(m.needs_dense(&Prediction::ranked(&s)));
        m.dense(0, &mut s);
        assert_eq!(s, [11. / 1.2, 10.9 / 1.2, 10., -2. * 1.2, -1.]);
        assert_eq!(Prediction::ranked(&s).best, 2);
        let mut compact = [10., -2., 11., 2.];
        m.indexed(&[2, 3, 0, (PIECES - 1) as u32], &mut compact);
        assert_eq!(compact, [s[2], s[3], s[0], 2. / 1.2]);
        let mut tail = [3.; PIECES % 32];
        m.dense(PIECES / 32 * 32, &mut tail);
        assert_eq!(*tail.last().unwrap(), 3. / 1.2);
        m.prepare(Rule::OFF, &[1], Some(2));
        assert_eq!(m.score(1, 3.), 3.);
        assert!(!m.needs_dense(&Prediction::ranked(&s)));
    }
    #[test]
    fn speculative_mask_equals_committed_prefix() {
        let mut a = mask();
        let mut b = mask();
        for order in [1, 4] {
            let r = Rule {
                order,
                hundredths: 110,
            };
            let mut out = Vec::new();
            for x in [
                3, 3, 3, 3, 3, 5, 3, 3, 3, 4, 3, 3, 3, 5, 0, 1, 2, 0, 1, 2, 0,
            ] {
                a.prepare(r, &out, None);
                b.prepare(r, &out, Some(x));
                for id in 0..6 {
                    let mut seq = out.clone();
                    seq.push(id);
                    let n = order as usize;
                    let expected =
                        seq.len() > n && out.windows(n).any(|w| w == &seq[seq.len() - n..]);
                    assert_eq!(a.hit(id), expected, "{order} {out:?} {id}");
                }
                out.push(x);
                a.prepare(r, &out, None);
                assert_eq!(a.bits, b.bits);
                assert_eq!(a.factor, b.factor);
            }
        }
    }
}
