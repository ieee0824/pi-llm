//! Use the inactive second decoder's code array to hold frequently
//! exposed FP32 scales. The direct path never decodes a matrix into it.
use super::{pack, Decoder, Frame, CODE_CAP, FRAMES};
use crate::EMB_FRAMES;

const CAP: usize = CODE_CAP / 4;
const UNUSED: usize = usize::MAX;
const N: usize = FRAMES.len();

// Scores are fixed from an earlier run, not fitted to the test prompts.
// Count work on the previous matrix only (skip norm frames). A stable
// order by frame index breaks ties. Plan offsets are in FP32 elements.
const fn plan(frames: &[Frame; N], critical: bool) -> [usize; N] {
    allocate(frames, critical, &[UNUSED; N], 0)
}
const fn allocate(
    frames: &[Frame; N],
    critical: bool,
    taken: &[usize; N],
    start: usize,
) -> [usize; N] {
    let mut scores = [0usize; N];
    let mut count = [0usize; N];
    let mut offsets = [UNUSED; N];
    let mut i = EMB_FRAMES;
    let mut previous = 0;
    while i < N {
        let f = &frames[i];
        if f.g != 0 {
            let group = if f.g < 0 { f.k } else { f.g as usize };
            let n = f.m * f.k.div_ceil(group);
            scores[i] = if taken[i] != UNUSED {
                0
            } else if critical {
                (2000 * n).saturating_sub(46 * previous)
            } else {
                n
            };
            count[i] = n;
            previous = f.k * f.m;
        }
        i += 1;
    }
    let mut used = start;
    while used < CAP {
        let mut best = 0;
        let mut j = EMB_FRAMES;
        while j < N {
            if count[j] <= CAP - used && scores[j] > scores[best] {
                best = j;
            }
            j += 1;
        }
        if best == 0 {
            break;
        }
        offsets[best] = used;
        used += count[best].next_multiple_of(16);
        scores[best] = 0;
    }
    offsets
}
static OFFSETS: [usize; N] = plan(&FRAMES, cfg!(feature = "scale-critical"));

fn slot(f: &Frame) -> Option<core::ops::Range<usize>> {
    let pos = OFFSETS[pack::frame_index(f)];
    if pos == UNUSED {
        None
    } else {
        Some(pos..pos + f.m * f.stride())
    }
}

fn words(dec: &mut Decoder) -> &mut [f32] {
    // Decoder is repr(C, align(64)); the code array follows a 16 KiB table.
    // All f32 bit patterns are valid. Return a single exclusive view so
    // Rust cannot give out the old decoder while these words are in use.
    let (start, buf, tail) = unsafe { dec.codes.align_to_mut::<f32>() };
    assert!(
        start.is_empty() && tail.is_empty() && buf.len() == CAP && buf.as_ptr() as usize % 64 == 0
    );
    buf
}

pub fn save<'a>(dec: &'a mut Decoder, f: &Frame, scales: &[f32]) -> Option<&'a [f32]> {
    let dst = &mut words(dec)[slot(f)?];
    dst.copy_from_slice(&scales[..dst.len()]);
    Some(dst)
}

pub fn read<'a>(bank: Option<&'a [f32]>, f: &Frame) -> Option<&'a [f32]> {
    Some(&bank?[slot(f)?])
}

// A row-index lookup writes exactly the first D bytes of the main code
// array. A full-frame load may write all of it. Publish this part only
// after the last full-frame reference check, invalidate before any other
// path reuses the decoder. The second decoder's assignments stay unchanged.
#[cfg(feature = "scale-banks")]
pub(crate) mod extra {
    use super::*;

    const START: usize = crate::D / 4;
    const _: () = assert!(crate::D % 64 == 0 && START < CAP);
    static ADDITIONAL: [usize; N] = allocate(
        &FRAMES,
        cfg!(feature = "scale-banks-critical"),
        &OFFSETS,
        START,
    );

    pub fn slot(f: &Frame) -> Option<core::ops::Range<usize>> {
        let at = ADDITIONAL[pack::frame_index(f)];
        (at != UNUSED).then(|| at..at + f.m * f.stride())
    }

    pub fn save(dec: &mut Decoder, f: &Frame, scales: &[f32]) {
        let r = slot(f).unwrap();
        assert!(r.start >= START);
        let dst = &mut words(dec)[r];
        dst.copy_from_slice(&scales[..dst.len()]);
    }

    pub fn read<'a>(dec: &'a Decoder, f: &Frame) -> Option<&'a [f32]> {
        let r = slot(f)?;
        // Same representation and alignment as words(), shared while
        // the QPU is reading. No mutable references survive save().
        let (head, data, tail) = unsafe { dec.codes.align_to::<f32>() };
        assert!(head.is_empty() && tail.is_empty() && r.start >= START);
        Some(&data[r])
    }
}

// The decoder is either available to the classic pipeline or borrowed
// as an immutable bank for the whole projection. Never expose both.
#[derive(Default)]
pub struct State {
    ready: bool,
}
impl State {
    pub fn invalidate(&mut self) {
        self.ready = false;
    }
    pub fn verified(&mut self) {
        self.ready = true;
    }
    pub fn split<'a>(
        &mut self,
        dec: &'a mut Decoder,
        direct: bool,
    ) -> (Option<&'a [f32]>, Option<&'a mut Decoder>) {
        if !direct {
            self.invalidate();
        }
        if self.ready {
            (Some(words(dec)), None)
        } else {
            (None, Some(dec))
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    #[cfg(feature = "scale-banks")]
    fn both_banks_preserve_embedding_row() {
        let mut dec = Box::<Decoder>::new_uninit();
        unsafe { dec.as_mut_ptr().write_bytes(0, 1) };
        let mut dec = unsafe { dec.assume_init() };
        let mut used = vec![false; CAP];
        used[..crate::D / 4].fill(true);
        let mut selected = vec![];
        for (i, f) in FRAMES.iter().enumerate() {
            if let Some(range) = extra::slot(f) {
                assert!(i >= EMB_FRAMES && f.g != 0 && range.start % 16 == 0);
                assert!(slot(f).is_none());
                assert!(used[range.clone()].iter().all(|&v| !v));
                used[range.clone()].fill(true);
                let scales = vec![i as f32; range.len()];
                extra::save(&mut dec, f, &scales);
                selected.push(i);
            }
        }
        assert!(dec.codes[..crate::D].iter().all(|&x| x == 0));
        dec.codes[..crate::D].fill(0xa5);
        for &i in &selected {
            let a = extra::read(&dec, &FRAMES[i]).unwrap();
            assert_eq!(a.as_ptr() as usize % 64, 0);
            assert!(a.iter().all(|&x| x == i as f32));
        }
        println!(
            "additional slots={} bytes={} frames={selected:?}",
            selected.len(),
            4 * used.iter().filter(|&&v| v).count() - crate::D
        );
    }
    #[test]
    fn complete_disjoint_ranges() {
        for priority in [false, true] {
            let p = plan(&FRAMES, priority);
            let mut assigned = vec![false; CAP];
            let mut selected = vec![];
            for (i, &at) in p.iter().enumerate() {
                if at == UNUSED {
                    continue;
                }
                let f = &FRAMES[i];
                assert!(i >= EMB_FRAMES && f.g != 0 && at % 16 == 0);
                for a in &mut assigned[at..at + f.m * f.stride()] {
                    assert!(!*a);
                    *a = true;
                }
                selected.push(i);
            }
            assert!(!selected.is_empty());
            println!(
                "critical={priority} slots={} bytes={} capacity={} frames={selected:?}",
                selected.len(),
                4 * assigned.iter().filter(|&&b| b).count(),
                CODE_CAP
            );
        }
    }
    #[test]
    fn other_decoder_role_prevents_stale_reuse() {
        let mut buf = Box::<Decoder>::new_uninit();
        unsafe {
            buf.as_mut_ptr().write_bytes(0, 1);
        }
        let mut dec = unsafe { buf.assume_init() };
        let mut state = State::default();
        assert!(state.split(&mut dec, true).0.is_none());
        for f in FRAMES.iter().skip(EMB_FRAMES).filter(|f| f.g != 0) {
            if let Some(r) = slot(f) {
                let scales = vec![f.pos as f32; r.len()];
                assert_eq!(save(&mut dec, f, &scales), Some(scales.as_slice()));
            }
        }
        state.verified();
        let (bank, other) = state.split(&mut dec, true);
        assert!(other.is_none());
        for f in FRAMES.iter().skip(EMB_FRAMES).filter(|f| f.g != 0) {
            if let Some(data) = read(bank, f) {
                assert!(data.iter().all(|&x| x == f.pos as f32));
            }
        }
        assert!(state.split(&mut dec, false).1.is_some());
        assert!(state.split(&mut dec, true).0.is_none());
        state.verified();
        state.invalidate();
        assert!(state.split(&mut dec, true).0.is_none());
    }
}
