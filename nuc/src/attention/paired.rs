//! Coder3 has exactly two independent GQA groups. Publish all positions
//! of one group at once. Neither worker sees a future key or value, even
//! when an earlier speculative branch left other rows in the cache.
use super::State;
use crate::{BATCH, CTX};

pub(crate) trait Fork {
    fn fork(&self, ap: impl FnOnce() + Send, bsp: impl FnOnce()) -> bool;
}

#[cfg(target_os = "uefi")]
impl Fork for crate::panel::Workers {
    fn fork(&self, ap: impl FnOnce() + Send, bsp: impl FnOnce()) -> bool {
        self.fork_gqa(ap, bsp)
    }
}

// The borrow of every output row is split before the fork. Only the first
// n references in each array are live. No allocation or raw pointers.
type Dest<'a> = [&'a mut [f32]; BATCH];

fn halves(y: &mut [f32]) -> [Dest<'_>; 2] {
    let mut dest: [Dest<'_>; 2] =
        core::array::from_fn(|_| core::array::from_fn(|_| &mut [] as &mut [f32]));
    for (i, row) in y.chunks_exact_mut(2048).enumerate() {
        (dest[0][i], dest[1][i]) = row.split_at_mut(1024);
    }
    dest
}

fn group<const H: usize, const R: usize>(
    state: &mut State,
    past: usize,
    head: usize,
    qkv: &[f32],
    keys: &mut [[u16; H]],
    values: &mut [[u16; H]],
    dest: Dest<'_>,
    scores: &mut [[f32; CTX]; R],
    bf: fn(f32) -> u16,
) {
    let start = head * H * R;
    for (i, (row, y)) in qkv.chunks_exact(2560).zip(dest).enumerate() {
        let pos = past + i;
        let k = 2048 + head * H;
        for j in 0..H {
            keys[pos][j] = bf(row[k + j]);
            values[pos][j] = bf(row[k + 256 + j]);
        }
        state.apply(
            &keys[..=pos],
            &values[..=pos],
            row[start..start + H * R].as_chunks::<H>().0,
            y.as_chunks_mut::<H>().0,
            scores,
        );
        if state.failed {
            break;
        }
    }
}

impl State {
    /// Called after bias and RoPE. The FFN up buffer has no live values
    /// until the next gate projection. Borrow it for the AP's attention
    /// scores instead of allocating another 128 KiB per request.
    pub(crate) fn pair<const H: usize, const R: usize>(
        &mut self,
        workers: &impl Fork,
        past: usize,
        qkv: &[f32],
        keys: &mut [[[u16; H]; CTX]],
        values: &mut [[[u16; H]; CTX]],
        y: &mut [f32],
        scores: &mut [[f32; CTX]; R],
        up: &mut [f32],
        bf: fn(f32) -> u16,
    ) -> bool {
        let n = qkv.len() / 2560;
        if self.failed
            || !self.enabled()
            || H != 128
            || R != 8
            || !(1..=BATCH).contains(&n)
            || past > CTX - n
            || qkv.len() != n * 2560
            || y.len() != n * 2048
            || keys.len() != 2
            || values.len() != 2
            || up.len() < CTX * R
        {
            self.failed = true;
            return false;
        }
        let ap_scores: &mut [[f32; CTX]; R] =
            up[..CTX * R].as_chunks_mut::<CTX>().0.try_into().unwrap();
        let [left, right] = halves(y);
        let (k0, k1) = keys.split_at_mut(1);
        let (v0, v1) = values.split_at_mut(1);
        let mut remote = Self {
            mode: self.mode,
            ..Self::default()
        };
        let before = self.groups;
        let joined = workers.fork(
            || {
                group(
                    &mut remote,
                    past,
                    1,
                    qkv,
                    &mut k1[0],
                    &mut v1[0],
                    right,
                    ap_scores,
                    bf,
                )
            },
            || group(self, past, 0, qkv, &mut k0[0], &mut v0[0], left, scores, bf),
        );
        if !joined
            || self.failed
            || remote.failed
            || remote.groups != n
            || self.groups != before + n
        {
            self.failed = true;
            return false;
        }
        self.groups += remote.groups;
        self.keys += remote.keys;
        self.restored += remote.restored;
        true
    }
}

#[cfg(target_arch = "x86_64")]
mod check {
    use super::*;
    use crate::{coder3::net::Attn, zeroed_box};

    const MEMORY: &str = "ERROR gqa memory";
    const MATCH: &str = "ERROR gqa mismatch";

    struct Inline;
    impl Fork for Inline {
        fn fork(&self, ap: impl FnOnce() + Send, bsp: impl FnOnce()) -> bool {
            // For the one-CPU emulator. Check the AP side first, so a
            // dependence on the order of the two groups is visible.
            ap();
            bsp();
            true
        }
    }

    fn round(x: f32) -> u16 {
        let a = x.to_bits();
        ((a + 0x7fff + ((a >> 16) & 1)) >> 16) as u16
    }

    type Cache = [[[u16; 128]; CTX]; 2];
    fn compare(workers: &impl Fork, mut state: State, long: bool) -> Result<usize, &'static str> {
        // SAFETY: numeric arrays and the default (reference) state of
        // Attn have a valid all-zero representation. No firmware calls
        // or allocations inside a worker callback.
        let mut k = unsafe { zeroed_box::<Cache>() }.ok_or(MEMORY)?;
        let mut v = unsafe { zeroed_box::<Cache>() }.ok_or(MEMORY)?;
        let mut oracle = unsafe { zeroed_box::<Attn>() }.ok_or(MEMORY)?;
        let mut scores = unsafe { zeroed_box::<[[f32; CTX]; 8]>() }.ok_or(MEMORY)?;
        let mut ap = unsafe { zeroed_box::<[f32; CTX * 8]>() }.ok_or(MEMORY)?;
        let mut qkv = unsafe { zeroed_box::<[f32; BATCH * 2560]>() }.ok_or(MEMORY)?;
        let mut out = unsafe { zeroed_box::<[f32; BATCH * 2048]>() }.ok_or(MEMORY)?;
        let mut checked = 0;
        let mut keys = 0;
        // Deliberately reject tails and rewrite them with different data.
        for (trial, (past, n)) in [(0, 16), (16, 4), (17, 3), (19, 2), (20, 1), (CTX - 1, 1)]
            .into_iter()
            .enumerate()
        {
            if !long && past == CTX - 1 {
                break;
            }
            let input = &mut qkv[..n * 2560];
            for (i, x) in input.iter_mut().enumerate() {
                *x = (((i * 337 + trial * 43) % 1021) as i32 - 510) as f32 / 1024.;
            }
            let y = &mut out[..n * 2048];
            y.fill(f32::NAN);
            if !state.pair(
                workers,
                past,
                input,
                &mut *k,
                &mut *v,
                y,
                &mut *scores,
                &mut *ap,
                round,
            ) {
                return Err("ERROR gqa dispatch");
            }
            for (i, row) in input.chunks_exact(2560).enumerate() {
                for h in 0..2 {
                    let pos = past + i;
                    let a = h * 1024;
                    let b = 2048 + h * 128;
                    if !(0..128).all(|j| {
                        k[h][pos][j] == round(row[b + j]) && v[h][pos][j] == round(row[b + 256 + j])
                    }) {
                        return Err("ERROR gqa cache");
                    }
                    let mut expect = [[0.; 128]; 8];
                    oracle.cpu_group(
                        &k[h][..=pos],
                        &v[h][..=pos],
                        row[a..a + 1024].as_chunks::<128>().0,
                        &mut expect,
                    );
                    let actual = &y[i * 2048 + a..][..1024];
                    if !actual
                        .iter()
                        .zip(expect.as_flattened())
                        .all(|(x, e)| x.is_finite() && x.to_bits() == e.to_bits())
                    {
                        return Err(MATCH);
                    }
                    checked += 1024;
                    keys += pos + 1;
                }
            }
        }
        if state.failed
            || state.keys != keys
            || state.groups * 1024 != checked
            || (state.soft() && state.restored != state.groups)
        {
            return Err(MATCH);
        }
        Ok(checked)
    }

    #[cfg(target_os = "uefi")]
    pub(crate) fn run(name: &str) -> Result<alloc::string::String, &'static str> {
        let state = State::select("soft").ok_or("ERROR gqa unavailable")?;
        let count = match name {
            "inline" => compare(&Inline, state, false)?,
            "cores" | "sibling" => {
                let mut w = crate::panel::Workers::new(crate::model::Kernel::PiBlockGuidePool4)
                    .ok_or("ERROR gqa pool")?;
                w.aux = crate::aux::Plan::parse(
                    if name == "cores" {
                        "plain+cores"
                    } else {
                        "plain+sibling"
                    },
                    false,
                )
                .ok_or("ERROR gqa plan")?;
                compare(&w, state, true)?
            }
            _ => return Err("ERROR gqa check"),
        };
        Ok(alloc::format!("GQACHECK {name} {count}"))
    }

    #[cfg(test)]
    #[test]
    fn genuine_two_thread_gqa_rewrites_speculative_rows() {
        struct Scoped;
        impl Fork for Scoped {
            fn fork(&self, ap: impl FnOnce() + Send, bsp: impl FnOnce()) -> bool {
                std::thread::scope(|s| {
                    let h = s.spawn(ap);
                    bsp();
                    h.join().is_ok()
                })
            }
        }
        let state = State::select("sse").unwrap();
        assert_eq!(compare(&Inline, state, false), Ok(26 * 2048));
        assert_eq!(compare(&Scoped, state, true), Ok(27 * 2048));
    }
}

#[cfg(all(target_os = "uefi", target_arch = "x86_64"))]
pub(super) use check::run;

#[cfg(test)]
mod tests {
    use super::*;

    struct Reject;
    impl Fork for Reject {
        fn fork(&self, _ap: impl FnOnce() + Send, _bsp: impl FnOnce()) -> bool {
            false
        }
    }

    #[test]
    fn rejected_fork_and_invalid_bounds_fail_closed() {
        type Cache = [[[u16; 128]; CTX]; 2];
        let mut k = unsafe { crate::zeroed_box::<Cache>() }.unwrap();
        let mut v = unsafe { crate::zeroed_box::<Cache>() }.unwrap();
        let mut scores = unsafe { crate::zeroed_box::<[[f32; CTX]; 8]>() }.unwrap();
        let mut y = [5.; 2048];
        let mut ap = vec![0.; CTX * 8];
        for (pos, room) in [(CTX, CTX * 8), (0, CTX * 8 - 1), (0, CTX * 8)] {
            let mut state = State {
                mode: super::super::Mode::Soft,
                ..State::default()
            };
            assert!(!state.pair(
                &Reject,
                pos,
                &[0.; 2560],
                &mut *k,
                &mut *v,
                &mut y,
                &mut *scores,
                &mut ap[..room],
                |_| 0
            ));
            assert!(state.failed);
            assert_eq!(state.groups, 0);
            assert_eq!(y, [5.; 2048]);
        }
    }
}
