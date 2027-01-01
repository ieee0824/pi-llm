//! Deterministic QSA rank check independent of the model and KV fixture.
use super::{parallel, Index, Result, DENSE, DIM, GROUP, HEADS, KEEP, MAX_CTX};

pub(in crate::qwen4::attention) fn check_qsa(run: &parallel::Run, len: usize) -> Result<u64> {
    if !(DENSE + 1..=MAX_CTX).contains(&len) {
        return Err("Q4 index probe length");
    }
    let count = len / GROUP;
    let mut index = Index::new();
    index.enabled = true;
    let mut state = 0xacd3_5b21_u32;
    let mut sample = || {
        state = state.wrapping_mul(1664525).wrapping_add(1013904223);
        ((state >> 8) as i32 - (1 << 23)) as f32 / 7_000_001.
    };
    let mut query = [0.; HEADS * DIM];
    query.fill_with(&mut sample);
    // Scores come in triples, with at most two extra zero scores. 512 is
    // not divisible by three, so even a positive cutoff splits a tie.
    for group in index.pooled[..count].chunks_exact_mut(3) {
        group[0].fill_with(&mut sample);
        group[1] = group[0];
        group[2] = group[0];
    }
    let start = parallel::ticks();
    index.rank(count, &query, Some(run))?;
    let elapsed = parallel::ticks().wrapping_sub(start);
    #[cfg(target_os = "uefi")]
    if elapsed == 0 {
        return Err("Q4 index probe clock");
    }
    // The heap only swaps rows. Its full permutation checks the score of
    // every key, including discarded ones, and the tie-breaking order.
    let rows = index.order.clone();
    let kept = index.keep[..count].to_vec();
    index.rank(count, &query, None)?;
    if rows.len() != count
        || index.order.len() != count
        || rows
            .iter()
            .zip(&index.order)
            .any(|(got, want)| got.1 != want.1 || got.0.to_bits() != want.0.to_bits())
        || kept != index.keep[..count]
        || kept.iter().filter(|&&v| v).count() != KEEP
        || !index.order[KEEP..]
            .iter()
            .any(|row| row.0 == index.order[0].0)
    {
        return Err("Q4 index probe mismatch");
    }
    Ok(elapsed)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn rank_at_split_guard_and_tie_boundaries() {
        let mut base = parallel::Run::new("kv", 4, false).unwrap();
        base.set_qsa(0).unwrap();
        assert!(check_qsa(&base, DENSE).is_err());
        assert!(check_qsa(&base, MAX_CTX + 1).is_err());
        check_qsa(&base, DENSE + 1).unwrap();
        assert_eq!(base.stats().work, [0; 4]);
        for width in [1, 2, 4] {
            let mut run = parallel::Run::new("kv", width, crate::qwen4::wide_available()).unwrap();
            run.set_qsa(1).unwrap();
            for len in [DENSE + 1, DENSE + 4, 4191, MAX_CTX] {
                check_qsa(&run, len).unwrap();
            }
            run.validate().unwrap();
            let stats = run.stats();
            assert!(stats.work[..width].iter().all(|&n| n > 0));
            if run.simd() {
                assert!(stats.entered[..width].iter().all(|&n| n > 1));
            }
        }
    }

    #[test]
    fn nonfinite_last_key_fails_after_worker_restore() {
        let mut run = parallel::Run::new("kv", 4, crate::qwen4::wide_available()).unwrap();
        run.set_qsa(1).unwrap();
        let mut index = Index::new();
        for bad in [f32::NAN, f32::NEG_INFINITY, f32::INFINITY] {
            index.pooled[KEEP][DIM - 1] = bad;
            let q = [1.; HEADS * DIM];
            assert_eq!(
                index.rank(KEEP + 1, &q, Some(&run)),
                Err("Q4 invalid index dot")
            );
            run.validate().unwrap();
        }
    }
}
