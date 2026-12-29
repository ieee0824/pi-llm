//! Optional prompt lookup for simple Python declarations. Only the prompt
//! and committed output are read. The regular verifier owns every KV commit.
use crate::text;

const MAX_TOKENS: usize = 40;
const MAX_BYTES: usize = 160;
const DEF: [usize; 2] = [750, 707];
const CLOSE: usize = 982;

#[derive(PartialEq, Eq, Debug)]
pub(crate) struct Declaration {
    tokens: [usize; MAX_TOKENS],
    len: usize,
}

fn word(s: &[u8]) -> bool {
    s.first()
        .is_some_and(|b| b.is_ascii_alphabetic() || *b == b'_')
        && s.iter().all(|b| b.is_ascii_alphanumeric() || *b == b'_')
}

fn simple(s: &[u8]) -> bool {
    let Some(rest) = s.strip_prefix(b" ") else {
        return false;
    };
    let Some(i) = rest.iter().position(|&x| x == b'(') else {
        return false;
    };
    word(&rest[..i])
        && rest[i + 1..]
            .split(|&b| b == b',')
            .enumerate()
            .all(|(j, arg)| {
                word(if j == 0 {
                    arg
                } else {
                    arg.strip_prefix(b" ").unwrap_or(arg)
                })
            })
}

fn candidate(ids: &[usize]) -> Option<Declaration> {
    let mut bytes = [0; MAX_BYTES];
    let mut n = 0;
    for (j, &id) in ids.iter().take(MAX_TOKENS).enumerate() {
        if id >= 151643 {
            return None;
        }
        let start = n;
        text::emit(&[id], |b| {
            if n < MAX_BYTES {
                bytes[n] = b;
            }
            n += 1;
        });
        if n == start || n > MAX_BYTES || bytes[0] != b' ' {
            return None;
        }
        let piece = &bytes[start..n];
        if !piece.contains(&b')') {
            continue;
        }
        if !matches!(piece, b")" | b")." | b"):" | b"),") || !simple(&bytes[..start]) {
            return None;
        }
        let mut tokens = [0; MAX_TOKENS];
        tokens[..j].copy_from_slice(&ids[..j]);
        tokens[j] = CLOSE;
        return Some(Declaration { tokens, len: j + 1 });
    }
    None
}

impl Declaration {
    pub(crate) fn find(prompt: &[usize]) -> Option<Self> {
        let mut found = None;
        for at in 0..prompt.len() {
            if let Some(c) = candidate(&prompt[at..]) {
                if found.as_ref().is_some_and(|p| p != &c) {
                    return None;
                }
                found = Some(c);
            }
        }
        found
    }

    pub(crate) fn suggest(&self, committed: &[usize], dst: &mut [usize]) -> Option<usize> {
        let used = committed
            .iter()
            .rev()
            .take(self.len)
            .position(|t| DEF.contains(t))?;
        if !committed.ends_with(&self.tokens[..used]) {
            return None;
        }
        let n = dst.len().min(self.len - used);
        dst[..n].copy_from_slice(&self.tokens[used..used + n]);
        Some(n)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use alloc::vec::Vec;

    fn bytes(ids: &[usize]) -> Vec<u8> {
        let mut v = Vec::new();
        text::emit(ids, |b| v.push(b));
        v
    }

    #[test]
    fn restrict_to_simple_unambiguous_declarations() {
        assert_eq!(bytes(&[DEF[0], DEF[1], CLOSE]), b"def def):\n");
        let src = [15175, 16333, 62, 18, 17, 21, 36915, 8]; // " stable_tags_326(labels)"
        assert_eq!(bytes(&src), b" stable_tags_326(labels)");
        let Some(t) = Declaration::find(&src) else {
            panic!()
        };
        assert_eq!(Declaration::find(&[src, src].concat()), Some(t));
        let t = Declaration::find(&src).unwrap();
        let mut other = src;
        other[0] = 12327;
        assert!(Declaration::find(&[src, other].concat()).is_none());
        assert!(Declaration::find(&src[..7]).is_none());
        assert!(Declaration::find(&[151644, 151645, 198]).is_none());
        assert!(simple(b" run_test(alpha, beta"));
        for s in [
            b" 9bad(a".as_slice(),
            b" run(a,,b",
            b" f(x=1",
            b" f(a,  b",
            b" f( a",
            b" f(",
            b" f(x:int",
        ] {
            assert!(!simple(s));
        }
        let mut dst = [99; 3];
        assert_eq!(t.suggest(&[750], &mut dst), Some(3));
        assert_eq!(dst, src[..3]);
        assert_eq!(t.suggest(&[707, src[0], src[1]], &mut dst[..1]), Some(1));
        assert_eq!(dst[0], src[2]);
        assert_eq!(t.suggest(&[750, other[0]], &mut dst), None);
        let mut committed = alloc::vec![750];
        committed.extend_from_slice(&src[..7]);
        assert_eq!(t.suggest(&committed, &mut dst), Some(1));
        assert_eq!(dst[0], CLOSE);
        committed.push(CLOSE);
        assert_eq!(t.suggest(&committed, &mut dst), None);
    }
}
