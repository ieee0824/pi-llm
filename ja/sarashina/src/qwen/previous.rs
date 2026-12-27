// Search only the prefix of this request. Prefer longer contexts,
// then the most recent follower. Never treat a lookup as an output.
pub(crate) fn previous(hist: &[usize]) -> Option<usize> {
    if hist.len() < 4 {
        return None;
    }
    let last = *hist.last()?;
    let mut best = 2;
    let mut found = None;
    for i in (2..hist.len() - 1).rev() {
        if hist[i] != last {
            continue;
        }
        let mut n = 1;
        while n <= i && n < 12 && hist[i - n] == hist[hist.len() - 1 - n] {
            n += 1
        }
        if n > best {
            best = n;
            found = Some(hist[i + 1]);
            if n == 12 {
                break;
            }
        }
    }
    found
}
