//! Count whole, contiguous FAT32 clusters. Never include a cluster on
//! the strength of its physical address alone: consult its predecessor.
pub const BYTES: usize = 8192;
pub const MAX: usize = if cfg!(feature = "sd-8") {
    8
} else if cfg!(feature = "sd-4") {
    4
} else {
    1
};

pub fn count(
    first: u32,
    clusters: u32,
    remaining: usize,
    limit: usize,
    mut next: impl FnMut(u32) -> Result<u32, &'static str>,
) -> Result<usize, &'static str> {
    let cap = (remaining / BYTES).min(limit);
    if cap == 0 || cap > 8 || first < 2 || first - 2 >= clusters {
        return Err("cluster");
    }
    let mut n = 1;
    let mut end = first;
    while n < cap {
        let link = next(end)?;
        if end.checked_add(1) != Some(link) {
            break;
        }
        if link - 2 >= clusters {
            return Err("cluster");
        }
        end = link;
        n += 1;
    }
    Ok(n)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn stop_at_first_gap_or_requested_byte_limit() {
        for limit in [1, 4, 8] {
            for gap in 1..=10 {
                for full in 1..=10 {
                    let mut calls = 0;
                    let n = count(3, 40, full * BYTES + BYTES - 1, limit, |c| {
                        calls += 1;
                        assert!(calls <= gap);
                        Ok(if calls == gap { c + 2 } else { c + 1 })
                    })
                    .unwrap();
                    assert_eq!(n, limit.min(gap).min(full));
                    assert_eq!(calls, gap.min(limit.min(full) - 1));
                }
            }
        }
    }

    #[test]
    fn never_expand_on_invalid_tail_or_disagreeing_fats() {
        for first in [0, 1, 102, u32::MAX] {
            assert_eq!(
                count(first, 100, 2 * BYTES, 8, |_| unreachable!()),
                Err("cluster")
            );
        }
        assert_eq!(
            count(3, 100, BYTES - 1, 4, |_| unreachable!()),
            Err("cluster")
        );
        assert_eq!(count(101, 100, 8 * BYTES, 8, |_| Ok(102)), Err("cluster"));
        assert_eq!(
            count(3, 100, 8 * BYTES, 8, |c| if c == 4 {
                Err("fat")
            } else {
                Ok(c + 1)
            }),
            Err("fat")
        );
        for tail in [0, 1, 2, 3, 0x0fff_fff7, 0x0fff_fff8, 0x0fff_ffff] {
            assert_eq!(count(3, 100, 8 * BYTES, 8, |_| Ok(tail)), Ok(1));
        }
    }
}
