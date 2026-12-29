//! Small proposal matrices. The base model, model packing and the AP job
//! queue are untouched. Each guard covers at most one 256-row slice.
use super::{pack_rows, Format, Input};
use alloc::vec::Vec;

pub(crate) struct Small {
    packed: Vec<u8>,
    temp: Vec<Input>,
    pub(crate) failed: bool,
    pub(crate) check: bool,
    pub(crate) guards: usize,
}

impl Small {
    pub(crate) fn new(weights: &[u8], cols: usize, check: bool) -> Option<Self> {
        if !matches!(cols, 4096 | 6144 | 8192) || weights.len() != (cols + 1024) * 160 {
            return None;
        }
        let mut packed = Vec::new();
        packed.try_reserve_exact(weights.len()).ok()?;
        packed.resize(weights.len(), 0);
        let split = 160 * cols;
        pack_rows::<16>(
            Format::QW41,
            &weights[..split],
            256,
            cols,
            &mut packed[..split],
        );
        pack_rows::<16>(
            Format::QW41,
            &weights[split..],
            1024,
            256,
            &mut packed[split..],
        );
        let mut temp = Vec::new();
        temp.try_reserve_exact(cols / 32).ok()?;
        Some(Self {
            packed,
            temp,
            check,
            failed: false,
            guards: 0,
        })
    }

    #[cfg(target_arch = "x86_64")]
    fn apply(&mut self, input: &[f32], output: &mut [f32], offset: usize) -> bool {
        let cols = input.len();
        let size = (cols / 32) * 320;
        self.temp.clear();
        self.temp
            .extend(input.chunks_exact(32).map(Input::simultaneous));
        let groups = &self.temp;
        for (i, part) in output.chunks_exact_mut(256).enumerate() {
            let start = offset + i * 16 * size;
            let panels = &self.packed[start..start + 16 * size];
            if !super::with_wide_state(|| {
                for (src, dst) in panels.chunks_exact(size).zip(part.chunks_exact_mut(16)) {
                    // SAFETY: one full 16-row panel, one input, and 16 outputs.
                    // Wide guard verified AVX-512 VNNI on this CPU.
                    unsafe {
                        super::avx::tiny(src, groups, dst);
                    }
                }
            }) {
                return false;
            }
            self.guards += 1;
        }
        true
    }

    pub(crate) fn scores(
        &mut self,
        x: &[f32],
        mid: &mut [f32; 256],
        out: &mut [f32; 1024],
    ) -> bool {
        if self.failed || self.packed.len() != (x.len() + 1024) * 160 {
            return false;
        }
        #[cfg(target_arch = "x86_64")]
        if self.apply(x, mid, 0) {
            for v in mid.iter_mut() {
                *v = v.max(0.);
            }
            if self.apply(mid, out, x.len() * 160) {
                return true;
            }
        }
        #[cfg(not(target_arch = "x86_64"))]
        let _ = (&self.temp, mid, out);
        self.failed = true;
        false
    }
}

#[cfg(all(target_arch = "x86_64", any(test, target_os = "uefi")))]
pub(super) fn convert(dst: &mut Vec<Input>, x: &[f32], check: bool) -> Option<(usize, [usize; 2])> {
    if x.is_empty() || x.len() % 32 != 0 {
        return None;
    }
    dst.clear();
    dst.try_reserve_exact(x.len() / 32).ok()?;
    let mut guards = 0;
    let mut skipped = [0; 2];
    for part in x.chunks(128 * 32) {
        let old = dst.len();
        let n = part.len() / 32;
        let output = &mut dst.spare_capacity_mut()[..n];
        if !super::with_wide_state(|| {
            // SAFETY: wide guard checks F/BW. No allocation, I/O or AP work
            // while the BSP holds a non-firmware vector state.
            let counts = unsafe { super::quant512::convert(part, output) };
            skipped[0] += counts[0];
            skipped[1] += counts[1];
        }) {
            return None;
        }
        // SAFETY: convert initialized exactly the first n spare slots.
        unsafe { dst.set_len(old + n) };
        guards += 1;
    }
    if check {
        for (input, got) in x.chunks_exact(32).zip(&*dst) {
            let want = Input::simultaneous(input);
            if want.pairs != got.pairs
                || want.correction != got.correction
                || want.factor.to_bits() != got.factor.to_bits()
            {
                return None;
            }
        }
    }
    Some((guards, skipped))
}
