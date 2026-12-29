//! Tiger Lake RCS0 logical context. Intel PRM vol. 9, pp. 58–59.
//! Only the restore-inhibit bootstrap subset is consumed on first submission.
//! The entire image is built in ordinary CPU memory, outside the DMA window.
use super::*;

pub(in crate::igpu) struct Image {
    pub(in crate::igpu) window: Window,
    #[cfg(feature = "native-eu")]
    pub(super) eu: Option<eu::Expected>,
    #[cfg(feature = "native-head")]
    pub(in crate::igpu) full: bool,
    #[cfg(feature = "native-session")]
    pub(super) thread_limit: Option<u32>,
    #[cfg(feature = "native-stream")]
    pub(in crate::igpu) policy: head::weights::Policy,
    #[cfg(feature = "native-share")]
    pub(in crate::igpu) sharing: head::share::Mode,
    dma: u64,
    prior: [u64; PAGES + 2],
    pub(in crate::igpu) words: Vec<u32>,
    pub(in crate::igpu) tail: u32,
    pub(in crate::igpu) expected: [i64; 3],
}
pub(super) fn at(g: usize) -> usize {
    (OUTPUT + g) * PAGE_WORDS + stream::OFFSET as usize / 4
}

fn load(state: &mut [u32], index: usize, header: u32, pairs: &[(u32, u32)]) {
    state[index] = header;
    for (slot, &(address, value)) in state[index + 1..].chunks_exact_mut(2).zip(pairs) {
        slot.copy_from_slice(&[address, value]);
    }
}

fn vectors(group: usize) -> ([u8; 32], [i16; 32]) {
    let codes = core::array::from_fn(|i| (i % 16) as u8);
    let x = core::array::from_fn(|i| match group {
        0 | 1 => {
            if (i ^ group) & 1 == 0 {
                i16::MIN
            } else {
                i16::MAX
            }
        }
        _ => {
            let k = 997 * (i % 16) as i16;
            if i < 16 {
                k
            } else {
                -k
            }
        }
    });
    (codes, x)
}

impl Image {
    pub(in crate::igpu) fn new(window: Window, dma: u64) -> Result<Self> {
        if !(WINDOWS.contains(&window.0) || cfg!(feature = "native-surface") && window.0 == STRIP)
            || dma == 0
            || dma % PAGE as u64 != 0
            || dma > (1u64 << 39) - BYTES as u64
        {
            return Err("dma-range");
        }
        let mut words = vec![GUARD; BYTES / 4];
        for (first, end) in [
            (HWSP, HWSP + 1),
            (CONTEXT, CONTEXT + 64),
            (COMMANDS, OUTPUT),
            (PML4, PML4 + 1),
        ] {
            words[first * PAGE_WORDS..end * PAGE_WORDS].fill(0);
        }
        let mut cursor = COMMANDS * PAGE_WORDS;
        let mut expected = [0; 3];
        for (g, result) in expected.iter_mut().enumerate() {
            let (codes, x) = vectors(g);
            let out = stream::Output::new(window.page(OUTPUT + g)).ok_or("output-address")?;
            let packet = stream::encode(&codes, &x, out).ok_or("bad-packet")?;
            let end = cursor + packet.len();
            if end + 32 > OUTPUT * PAGE_WORDS {
                return Err("ring-full");
            }
            words[cursor..end].copy_from_slice(&packet);
            cursor = end;
            // The reference is deliberately never copied to the DMA image.
            *result = codes
                .iter()
                .zip(x)
                .map(|(&q, a)| (i64::from(q) - 8) * i64::from(a))
                .sum();
        }
        let tail = ((cursor - COMMANDS * PAGE_WORDS) * 4) as u32;
        let root = dma + (PML4 * PAGE) as u64;
        let state = &mut words[(CONTEXT + 1) * PAGE_WORDS..(CONTEXT + 2) * PAGE_WORDS];
        // RING_HEAD, RING_TAIL, RING_START and RING_CTL are in the LRCA
        // restore image. No CPU writes to the live ring registers.
        load(
            state,
            1,
            0x1108_1019,
            &[
                (0x2244, 0x0009_0009),
                (0x2034, 0),
                (0x2030, tail),
                (0x2038, window.page(COMMANDS)),
                (0x203c, 0x3001),
                (0x2168, 0),
                (0x2140, 0),
                (0x2110, 1 << 5),
                (0x21c0, 0),
                (0x21c4, 0),
                (0x21c8, 0),
                (0x2180, 0),
                (0x22b4, 0),
            ],
        );
        // Empty private PML4. All memory commands in this probe use GGTT.
        load(
            state,
            0x21,
            0x1108_1011,
            &[
                (0x23a8, 0),
                (0x228c, 0),
                (0x2288, 0),
                (0x2284, 0),
                (0x2280, 0),
                (0x227c, 0),
                (0x2278, 0),
                (0x2274, (root >> 32) as u32),
                (0x2270, root as u32),
            ],
        );
        load(
            state,
            0x34,
            0x1108_1005,
            &[(0x21b0, 0), (0x25a8, 0), (0x25ac, 0)],
        );
        load(state, 0x41, 0x1108_0001, &[(0x20c8, 0)]);
        Ok(Self {
            window,
            prior: [0; PAGES + 2],
            #[cfg(feature = "native-eu")]
            eu: None,
            #[cfg(feature = "native-head")]
            full: false,
            #[cfg(feature = "native-session")]
            thread_limit: None,
            #[cfg(feature = "native-stream")]
            policy: head::weights::Policy::default(),
            #[cfg(feature = "native-share")]
            sharing: head::share::Mode::default(),
            dma,
            words,
            tail,
            expected,
        })
    }
    #[cfg(feature = "native-surface")]
    pub(in crate::igpu) fn from_plan(plan: &scan::Plan, dma: u64) -> Result<Self> {
        plan.validate(dma)?;
        let mut im = Self::new(plan.window, dma)?;
        im.prior = plan.saved;
        Ok(im)
    }
    pub(super) fn unchanged(&self, bus: &mut impl Bus) -> Result<bool> {
        for (i, &old) in self.prior.iter().enumerate() {
            if bus.pte(self.window.pte(0) - 8 + i as u64 * 8)? != old {
                return Ok(false);
            }
        }
        Ok(true)
    }
    pub(super) fn original(&self, i: usize) -> u64 {
        self.prior[i + 1]
    }
    pub(super) fn pte(&self, i: usize) -> u64 {
        (self.dma + (i * PAGE) as u64) | 1
    }
    pub(super) fn descriptor(&self) -> u64 {
        // RCS0, software context 1, 48-bit private address space, Valid.
        (1u64 << 37) | u64::from(self.window.page(CONTEXT)) | 0x119
    }
    pub(super) fn check(&self, buf: &impl Buffer, executed: bool) -> Result<()> {
        for (i, &original) in self.words.iter().enumerate() {
            let page = i / PAGE_WORDS;
            if executed && (page == HWSP || (CONTEXT..CONTEXT + 64).contains(&page)) {
                continue;
            }
            let mut want = original;
            if executed && (OUTPUT..OUTPUT + 3).contains(&page) {
                let g = page - OUTPUT;
                want = match i.checked_sub(at(g)) {
                    Some(0) => self.expected[g] as u32,
                    Some(1) => (self.expected[g] >> 32) as u32,
                    Some(2) => stream::TAG,
                    _ => original,
                };
            }
            #[cfg(feature = "native-eu")]
            if executed {
                if let Some(ref expected) = self.eu {
                    if let Some(v) = expected.value(i) {
                        want = v;
                    }
                }
            }
            #[cfg(feature = "native-head")]
            if executed && self.full {
                if head::timestamp_word(i) {
                    continue;
                }
                if let Some(v) = head::expected(i) {
                    want = v;
                }
            }
            if buf.word(i) != want {
                return Err(if want == original {
                    "buffer-changed"
                } else {
                    "arithmetic-mismatch"
                });
            }
        }
        Ok(())
    }
}
