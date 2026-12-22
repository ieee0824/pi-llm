//! At most one explicitly opted-in prompt. The K/V buffers already belong
//! to Network. Only the input IDs (never the generated suffix) live here.
use crate::CTX;

pub struct Prefix {
    ids: [usize; CTX],
    length: usize,
    session: u64,
    mode: u8,
}

pub fn parse(num: &str) -> Result<(u64, &str), &'static str> {
    let Some(raw) = num.strip_prefix('@') else {
        return Ok((0, num));
    };
    let key = raw.get(..16).ok_or("session")?;
    if !key.as_bytes().iter().all(u8::is_ascii_hexdigit) {
        return Err("session");
    }
    let session = u64::from_str_radix(key, 16).map_err(|_| "session")?;
    if session == 0 {
        return Err("session");
    }
    Ok((session, &raw[16..]))
}

impl Prefix {
    // Take the old length before validating a new request. Every error,
    // diagnostic or cancellation leaves the history ineligible for reuse.
    pub fn begin(&mut self) -> usize {
        core::mem::take(&mut self.length)
    }

    pub fn common(&self, old: usize, session: u64, mode: u8, input: &[usize]) -> usize {
        if session == 0 || session != self.session || mode != self.mode {
            return 0;
        }
        // Recompute at least the last hidden state for the output head.
        // The first token alone is the chat marker, not user content.
        let max = old.min(input.len().saturating_sub(1));
        let n = self.ids[..max]
            .iter()
            .zip(input)
            .take_while(|(a, b)| a == b)
            .count();
        if n < 2 {
            0
        } else {
            n
        }
    }

    pub fn commit(&mut self, session: u64, mode: u8, input: &[usize]) {
        if session != 0 {
            self.ids[..input.len()].copy_from_slice(input);
            self.length = input.len();
            self.session = session;
            self.mode = mode;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn prefix_protocol() {
        assert_eq!(parse("X24"), Ok((0, "X24")));
        assert_eq!(parse("@123456789abcdef0F8"), Ok((0x123456789abcdef0, "F8")));
        for bad in [
            "@",
            "@12345",
            "@0000000000000000F8",
            "@+123456789abcdefX1",
            "@123456789abcdefあ",
        ] {
            assert!(parse(bad).is_err(), "{bad}");
        }
    }
    #[test]
    fn only_the_previous_input_of_the_same_session_and_mode() {
        let mut p = Prefix {
            ids: [0; CTX],
            length: 0,
            session: 0,
            mode: 0,
        };
        const X: u8 = b'X';
        let x = [9, 77, 42, 16, 2, 8];
        assert_eq!(p.begin(), 0);
        p.commit(1, X, &x);
        let n = p.begin();
        assert_eq!(p.common(n, 1, X, &x), 5);
        assert_eq!(p.common(n, 1, X, &[9, 77, 42, 18, 2, 8]), 3);
        assert_eq!(p.common(n, 1, X, &[9, 77, 42]), 2);
        assert_eq!(p.common(n, 1, X, &[9, 77, 42, 16, 2, 8, 94]), 6);
        assert_eq!(p.common(n, 1, X, &[9, 12, 2, 8]), 0);
        assert_eq!(p.common(n, 1, b'F', &x), 0);
        assert_eq!(p.common(n, 2, X, &x), 0);
        assert_eq!(p.common(n, 0, X, &x), 0);
        // A failure between begin and commit must not resurrect the row.
        assert_eq!(p.begin(), 0);
        p.commit(2, X, &[7; CTX]);
        let n = p.begin();
        assert_eq!(p.common(n, 2, X, &[7; CTX]), CTX - 1);
        p.commit(2, X, &[7; 4]);
        let n = p.begin();
        assert_eq!(p.common(n, 2, X, &[7; CTX]), 4);
    }
}
