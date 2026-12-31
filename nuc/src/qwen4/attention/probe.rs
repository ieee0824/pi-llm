//! Deterministic one-layer fixture for the UEFI check and host tests.
use super::{parallel, tiled, Attention, Result, HEAD, HEADS, KV, MAX_CTX};

fn prepare(a: &mut Attention, len: usize, blocked: bool) {
    // Regenerate identical logical rows in the selected layout, without
    // allocating a second complete cache. Poison all inactive tail lanes.
    let stride = len.next_multiple_of(16);
    a.values[..stride * KV].fill(f32::NAN);
    a.dots[..HEADS * stride].fill(f32::NAN);
    a.pooled.fill(f32::NAN);
    let mut state = 0x9538_e6b5_u32;
    let mut fill = |v: &mut [f32]| {
        for x in v {
            state = state.wrapping_mul(1664525).wrapping_add(1013904223);
            *x = ((state >> 8) as i32 - (1 << 23)) as f32 / 7_000_001.;
        }
    };
    fill(&mut a.qg);
    let mut row = [0.; KV];
    for pos in 0..len {
        fill(&mut a.keys[pos * KV..][..KV]);
        fill(&mut row);
        if !blocked {
            a.values[pos * KV..][..KV].copy_from_slice(&row);
        } else if pos + 1 == len {
            a.pooled[..KV].copy_from_slice(&row);
        } else {
            tiled::scatter(&mut a.values, pos, &row);
        }
    }
}

fn exact(expected: &[f32], got: &[f32]) -> bool {
    expected.len() == got.len()
        && expected
            .iter()
            .zip(got)
            .all(|(a, b)| a.is_finite() && a.to_bits() == b.to_bits())
}

pub(super) fn check(run: &parallel::Run, len: usize) -> Result<u64> {
    if !(1..=MAX_CTX).contains(&len) {
        return Err("attention probe length");
    }
    let pos = len - 1;
    let q: [f32; HEAD] = core::array::from_fn(|i| 0.75 + (i % 37) as f32 / 83.);
    let k: [f32; HEAD] = core::array::from_fn(|i| 1.25 - (i % 29) as f32 / 73.);
    let mut a = Attention::new();
    a.index.fixture(len)?;
    prepare(&mut a, len, run.kv());
    let t0 = parallel::ticks();
    a.attend(Some(run), pos, &q, &k, |_| {})?;
    let elapsed = parallel::ticks().wrapping_sub(t0);
    // Run the oracle after timing, so its access pattern cannot warm
    // one of the two layouts preferentially.
    let got = a.pooled.clone();
    let key = a.keys[pos * KV..][..KV].to_vec();
    prepare(&mut a, len, false);
    a.attend(None, pos, &q, &k, |_| {})?;
    if !exact(&a.pooled, &got) || !exact(&a.keys[pos * KV..][..KV], &key) {
        return Err("attention probe mismatch");
    }
    Ok(elapsed)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bounds_group_sharing_and_tail_masks() {
        let base = parallel::Run::new("base", 1, false).unwrap();
        assert!(check(&base, 0).is_err());
        assert!(check(&base, MAX_CTX + 1).is_err());
        check(&base, 40).unwrap();
        for len in [2051, 2052, 2053, 4095, 4096] {
            let run = parallel::Run::new("kv", 4, false).unwrap();
            check(&run, len).unwrap();
            run.validate().unwrap();
        }
        for width in [1, 2, 4] {
            let run = parallel::Run::new("kv", width, false).unwrap();
            for len in [1, 3, 4, 5, 15, 16, 17, 31, 32, 33, 40, 63, 64, 65] {
                check(&run, len).unwrap();
            }
            run.validate().unwrap();
            assert!(run.stats().work[..width].iter().all(|&n| n > 0));
        }
        let run = parallel::Run::new("kv", 4, false).unwrap();
        check(&run, MAX_CTX).unwrap();
    }

    #[test]
    fn guarded_fma_at_block_and_guard_boundaries() {
        if !super::super::super::wide_available() {
            return;
        }
        let run = parallel::Run::new("kv", 4, true).unwrap();
        for len in [
            1,
            15,
            16,
            17,
            40,
            63,
            64,
            65,
            256,
            768,
            MAX_CTX - 1,
            MAX_CTX,
        ] {
            check(&run, len).unwrap();
        }
        run.validate().unwrap();
        assert!(run.stats().entered.iter().all(|&n| n > 0));
    }
}
