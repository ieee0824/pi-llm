//! A single immutable weight placement shared by both PPGTT variants.
//! Only addresses returned by PCI_IO.Map participate, never CPU pointers.
use super::*;

#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub(in crate::igpu) enum Policy {
    #[default]
    Base,
    Huge,
    Direct,
    DirectHuge,
    Cache,
    CacheHuge,
    Llc,
    LlcHuge,
}

impl Policy {
    const ALL: [Self; 8] = [
        Self::Base,
        Self::Huge,
        Self::Direct,
        Self::DirectHuge,
        Self::Cache,
        Self::CacheHuge,
        Self::Llc,
        Self::LlcHuge,
    ];
    pub(in crate::igpu) fn named(s: &str) -> Option<Self> {
        Self::ALL.into_iter().find(|p| p.name() == s)
    }
    pub(in crate::igpu) fn name(self) -> &'static str {
        match self {
            Self::Base => "base",
            Self::Huge => "huge",
            Self::Direct => "direct",
            Self::DirectHuge => "directhuge",
            Self::Cache => "cache",
            Self::CacheHuge => "cachehuge",
            Self::Llc => "llc",
            Self::LlcHuge => "llchuge",
        }
    }
    pub(in crate::igpu) fn large(self) -> bool {
        matches!(
            self,
            Self::Huge | Self::DirectHuge | Self::CacheHuge | Self::LlcHuge
        )
    }
    pub(in crate::igpu) fn direct(self) -> bool {
        matches!(self, Self::Direct | Self::DirectHuge)
    }
    pub(in crate::igpu) fn index(self) -> u32 {
        match self {
            Self::Cache | Self::CacheHuge => 2,
            Self::Llc | Self::LlcHuge => 5,
            _ => 0,
        }
    }
}

// TGL PRM vol. 6 pp.14–21. Firmware may not have installed an OS MOCS
// table. Read only the three specific pairs and the default PPGTT PAT.
// Never program a global table or admit an arbitrary selector.
// Read-only diagnostics. The request can differ from the sampled clock.
// Gen12: GEN6_RP_STATE_CAP, GEN10_FREQ_INFO_REC, RPNSWREQ, RP_CONTROL.
pub(in crate::igpu) const RPS: [u64; 4] = [0x145998, 0x145ef0, 0xa008, 0xa024];
pub(in crate::igpu) const REGS: [u64; 7] = [0x4000, 0x4008, 0x4014, 0xb020, 0xb024, 0xb028, 0x4800];
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub(in crate::igpu) struct Cache(pub [u32; 7]);

impl Cache {
    pub(in crate::igpu) fn sample(bus: &mut impl Bus) -> Self {
        Self(REGS.map(|reg| bus.reg(reg).unwrap_or(u32::MAX)))
    }
    pub(in crate::igpu) fn supports(self, policy: Policy) -> bool {
        let [_, g2, g5, _, l2, l5, pat] = self.0;
        match policy.index() {
            0 => true,
            2 => g2 == 0x37 && l2 & 0xffff == 0x30 && pat == 3,
            5 => g5 == 0x37 && l5 >> 16 == 0x10 && pat == 3,
            _ => false,
        }
    }
}

// Same result as the independent IGA 12p1 round-trip in weight-access.
// The sole change is descriptor bit 1 (instruction bit 82) on the exact
// three weight messages. No activation, store, fence or EOT is touched.
const fn direct<const N: usize>(mut v: [u32; N]) -> [u32; N] {
    let mut n = 0;
    let mut i = 0;
    while i < N {
        if v[i] == 0x00049031 && v[i + 1] == 0x14240000 && v[i + 2] == 0xa9fe500c
            || v[i] == 0x00049131 && v[i + 1] == 0x18240000 && v[i + 2] == 0xa9fe510c
            || v[i] == 0x00049231 && v[i + 1] == 0x1c140000 && v[i + 2] == 0xa7fe520c
        {
            assert!(n < 3 && v[i] == 0x00049031 + (n << 8) && v[i + 3] == 0x02000000);
            v[i + 2] ^= 1 << 18;
            n += 1;
        }
        i += 4;
    }
    assert!(n == 3);
    v
}

pub(super) const DIRECT: [&[u32]; 4] = [
    &direct(speed_words::BLOCK16),
    &direct(reuse_words::BATCH2),
    &direct(reuse_words::BATCH3),
    &direct(reuse_words::BATCH4),
];

// Split at most once per CommonBuffer. Each span is owned by exactly
// one mapping, including any inaccessible padding after the last weight.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(in crate::igpu) struct Span {
    pub owner: usize,
    pub offset: usize,
    pub len: usize,
    logical: usize,
}

impl Span {
    pub(in crate::igpu) fn data<'a>(&self, packed: &'a [u8]) -> &'a [u8] {
        &packed[self.logical.min(packed.len())..(self.logical + self.len).min(packed.len())]
    }
}

impl Layout {
    pub(in crate::igpu) fn placed(control: u64, devices: &[u64]) -> Result<Self> {
        // First validate the *original* intervals, including every guard,
        // control, output and the leaf table backing allocation.
        let mut map = Self::new(control, devices)?;
        let mut owners: Vec<_> = (0..WEIGHT_CHUNKS).collect();
        owners.sort_unstable_by_key(|&i| devices[i]);
        let mut tails = Vec::new();
        for (j, &i) in owners.iter().enumerate() {
            let base = devices[i];
            let split = (base.wrapping_neg() as usize) & (CHUNK - 1);
            let before = j > 0 && devices[owners[j - 1]] + CHUNK as u64 == base;
            let after = owners
                .get(j + 1)
                .is_some_and(|&k| devices[k] == base + CHUNK as u64);
            // If a 2 MiB interval straddles two allocations, keep both
            // pieces together only when there is no hole in device space.
            for (offset, len, full) in [
                (0, split, before),
                (split, CHUNK - split, split == 0 || after),
            ] {
                if len > 0 {
                    let dst = if full { &mut map.spans } else { &mut tails };
                    dst.push(Span {
                        owner: i,
                        offset,
                        len,
                        logical: 0,
                    });
                }
            }
        }
        map.spans.append(&mut tails);
        let mut logical = 0;
        for span in &mut map.spans {
            span.logical = logical;
            for offset in (0..span.len).step_by(PAGE) {
                if logical < PACKED {
                    let dma = devices[span.owner] + (span.offset + offset) as u64;
                    set_entry(
                        &mut map.pages,
                        logical / CHUNK,
                        logical % CHUNK / PAGE,
                        dma | 1,
                    );
                }
                logical += PAGE;
            }
        }
        if logical != WEIGHT_CHUNKS * CHUNK {
            return Err("stream-length");
        }
        Ok(map)
    }

    // GEN8_PDE_PS_2M (bit 7). Never infer continuity from the first
    // address alone. Check every 4 KiB leaf, including the read-only flag.
    pub(super) fn large_pde(&self, i: usize) -> Option<u64> {
        if i >= PACKED / CHUNK {
            return None;
        }
        let words = &self.pages[i * PAGE_WORDS..(i + 1) * PAGE_WORDS];
        let entry = |a: &[u32]| u64::from(a[0]) | (u64::from(a[1]) << 32);
        let base = entry(words) & !(CHUNK as u64 - 1);
        if base == 0 || base > (1u64 << 39) - CHUNK as u64 {
            return None;
        }
        words
            .chunks_exact(2)
            .enumerate()
            .all(|(j, a)| entry(a) == (base + (j * PAGE) as u64) | 1)
            .then_some(base | (1 << 7) | 1)
    }

    pub(in crate::igpu) fn eligible(&self) -> usize {
        (0..PACKED / CHUNK)
            .filter(|&i| self.large_pde(i).is_some())
            .count()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    const CTL: u64 = 0x3010_0000;
    fn devices(shift: usize, gap: usize) -> Vec<u64> {
        (0..CHUNKS)
            .rev()
            .map(|i| 0x40_0000_0000 + ((CHUNK + gap) * i + shift) as u64)
            .collect()
    }
    fn entry(words: &[u32], idx: usize) -> u64 {
        u64::from(words[2 * idx]) | (u64::from(words[2 * idx + 1]) << 32)
    }
    #[test]
    fn placement_covers_each_owned_page_and_only_mapped_bytes() {
        for (shift, gap, expected) in [
            (0, 0, 92),
            (PAGE, 0, 92),
            (CHUNK - PAGE, 0, 92),
            (PAGE, PAGE, 0),
            (0, CHUNK, 92),
        ] {
            let devices = devices(shift, gap);
            let map = Layout::placed(CTL, &devices).unwrap();
            let ordinary = Layout::new(CTL, &devices).unwrap();
            assert_eq!(
                ordinary.pages[WEIGHT_CHUNKS * PAGE_WORDS..],
                map.pages[WEIGHT_CHUNKS * PAGE_WORDS..]
            );
            let mut seen = vec![false; WEIGHT_CHUNKS * 512];
            let mut logical = 0;
            for span in &map.spans {
                assert_eq!(logical, span.logical);
                assert!(span.owner < WEIGHT_CHUNKS);
                assert!(span.offset + span.len <= CHUNK);
                assert!(span.len > 0);
                for offset in (span.offset..span.offset + span.len).step_by(PAGE) {
                    let id = span.owner * 512 + offset / PAGE;
                    assert!(!seen[id]);
                    seen[id] = true;
                    let want = if logical < PACKED {
                        devices[span.owner] + offset as u64 + 1
                    } else {
                        0
                    };
                    assert_eq!(entry(&map.pages, logical / PAGE), want);
                    logical += PAGE;
                }
            }
            assert!(seen.iter().all(|&q| q));
            assert_eq!(logical, WEIGHT_CHUNKS * CHUNK);
            assert_eq!(map.eligible(), expected);
            assert_eq!(
                map.spans,
                Layout::placed(CTL + BYTES as u64, &devices).unwrap().spans
            );
        }
        let span = Span {
            owner: 0,
            offset: 0,
            len: 16,
            logical: 12,
        };
        assert_eq!(span.data(&[4; 20]), &[4; 8]);
        assert!(span.data(&[4; 8]).is_empty());
    }

    #[test]
    fn only_complete_immutable_weight_pdes_can_change() {
        let devices = devices(167 * PAGE, 0);
        let mut map = Layout::placed(CTL, &devices).unwrap();
        let image = |policy| {
            let mut im = Image::new(Window(STRIP), CTL).unwrap();
            im.session_limit(336).unwrap();
            im.policy = policy;
            im.enable_head(&map).unwrap();
            im
        };
        let a = image(Policy::Base);
        let b = image(Policy::Huge);
        assert_eq!(a.tail, b.tail);
        let mut changed = 0;
        for i in 0..a.words.len() / 2 {
            let x = entry(&a.words, i);
            let y = entry(&b.words, i);
            if x == y {
                continue;
            }
            let j = i - (PML4 + 2) * 512 - WEIGHT_PDE;
            assert!(j < PACKED / CHUNK);
            assert_eq!(x, map.table + (j * PAGE) as u64 + 3);
            assert_eq!(y & ((CHUNK - 1) as u64), 129);
            for k in 0..512 {
                assert_eq!(entry(&map.pages, j * 512 + k), y - 128 + (k * PAGE) as u64);
            }
            changed += 1;
        }
        assert_eq!(changed, 92);
        for i in PACKED / CHUNK..CHUNKS {
            assert!(map.large_pde(i).is_none());
        }
        for j in [0, 1, 117, 511] {
            for bad in [1, 2, 4, 128, 4096, 0x8000_0000] {
                map.pages[j * 2] ^= bad;
                assert!(map.large_pde(0).is_none());
                map.pages[j * 2] ^= bad;
            }
        }
    }
    #[test]
    fn policies_change_only_permitted_dwords() {
        let map = Layout::placed(CTL, &devices(PAGE, 0)).unwrap();
        let image = |policy| {
            let mut im = Image::new(Window(STRIP), CTL).unwrap();
            im.session_limit(336).unwrap();
            im.policy = policy;
            im.enable_head(&map).unwrap();
            assert_eq!(
                im.tail,
                if cfg!(feature = "native-generate") {
                    0x2240
                } else {
                    0x3200
                }
            );
            im
        };
        for mode in Policy::ALL {
            assert_eq!(Policy::named(mode.name()), Some(mode));
            let original = image(if mode.large() {
                Policy::Huge
            } else {
                Policy::Base
            });
            let test = image(mode);
            let sba = original
                .words
                .iter()
                .position(|&x| x == 0x6101_0014)
                .unwrap();
            assert_eq!(&test.words[sba - 2..sba], &[0x6105_0000, 0x0018_0010]);
            assert_eq!(test.words[sba - 9], 0x6904_0300);
            assert_eq!(test.words[sba - 8], 0x7a00_0204);
            assert_ne!(test.words[sba - 7] & (1 << 20), 0);
            assert_eq!(test.words[sba + 3], mode.index() << 17);
            let mut seen = [0_usize; 4];
            for (j, (&x, &y)) in original.words.iter().zip(&test.words).enumerate() {
                if x == y || j == sba + 3 {
                    continue;
                }
                assert!(mode.direct());
                let code = j - (STATE + 3) * PAGE_WORDS;
                assert_eq!(code % 4, 2);
                assert_eq!(x ^ y, 1 << 18);
                assert!(matches!(x, 0xa9fe500c | 0xa9fe510c | 0xa7fe520c));
                seen[code / PAGE_WORDS] += 1;
            }
            assert_eq!(seen, [if mode.direct() { 3 } else { 0 }; 4]);
        }
    }
    #[test]
    fn only_fully_recognized_cache_tables_allow_an_override() {
        let mut cache = Cache([0, 0x37, 0x37, 0, 0x30, 0x0010_0000, 3]);
        assert!(cache.supports(Policy::Cache));
        assert!(cache.supports(Policy::LlcHuge));
        for i in [1, 2, 4, 5, 6] {
            let old = cache.0[i];
            for v in [0, 0x15, 0xffff_ffff] {
                cache.0[i] = v;
                assert!(cache.supports(Policy::Base));
                assert!(cache.supports(Policy::DirectHuge));
                assert_eq!(cache.supports(Policy::CacheHuge), ![1, 4, 6].contains(&i));
                assert_eq!(cache.supports(Policy::Llc), ![2, 5, 6].contains(&i));
            }
            cache.0[i] = old;
        }
    }
    #[test]
    #[ignore = "requires NUC_CODER3 and NUC_DEV_FEATURES"]
    fn hardware_page_walk_roundtrips_the_projection() {
        use crate::panel::eu_head;
        let packed = eu_head::prepare(&eu_head::tests::projection_fixture(), || 0)
            .unwrap()
            .packed;
        // Reverse-ordered allocations with a 9-page gap every 19 buffers.
        // Even aligned pages often span two owners. Do not use the span
        // permutation or the large-PDE helper when walking the image.
        let mut dev = devices(127 * PAGE, 0);
        for (i, dma) in dev.iter_mut().rev().enumerate() {
            *dma += (i / 19 * 9 * PAGE) as u64;
        }
        let map = Layout::placed(CTL, &dev).unwrap();
        let mut memory = vec![0u8; WEIGHT_CHUNKS * CHUNK];
        for s in &map.spans {
            let start = s.owner * CHUNK + s.offset;
            let src = s.data(&packed);
            memory[start..start + src.len()].copy_from_slice(src);
        }
        for policy in [Policy::Base, Policy::DirectHuge] {
            let mut im = Image::new(Window(STRIP), CTL).unwrap();
            im.policy = policy;
            im.session_limit(336).unwrap();
            im.enable_head(&map).unwrap();
            let mut seen = vec![false; memory.len() / PAGE];
            let mut huge = 0;
            for offset in (0..WEIGHT_CHUNKS * CHUNK).step_by(PAGE) {
                let va = 0x0400_0000 + offset;
                let dir = entry(&im.words, (PML4 + 2) * 512 + va / CHUNK);
                let addr = if dir & 128 != 0 {
                    assert_eq!(dir & ((CHUNK - 1) as u64), 129);
                    assert!(offset < PACKED);
                    huge += 1;
                    dir - 129 + (va % CHUNK) as u64
                } else {
                    assert_eq!(dir & 4095, 3);
                    let table = (dir - 3 - dev[AUX]) as usize / PAGE;
                    let leaf = entry(&map.pages, table * 512 + va / PAGE % 512);
                    if offset >= PACKED {
                        assert_eq!(leaf, 0);
                        continue;
                    }
                    assert_eq!(leaf & 4095, 1);
                    leaf - 1
                };
                let owner = dev[..WEIGHT_CHUNKS]
                    .iter()
                    .position(|&d| d <= addr && addr < d + CHUNK as u64)
                    .unwrap();
                let at = owner * CHUNK + (addr - dev[owner]) as usize;
                assert!(!seen[at / PAGE]);
                seen[at / PAGE] = true;
                assert!(memory[at..at + PAGE] == packed[offset..offset + PAGE]);
            }
            let pages = seen.iter().filter(|&&v| v).count();
            assert_eq!(pages * PAGE, PACKED);
            assert_eq!(huge % 512, 0);
            assert_eq!(huge > 0, policy.large());
            assert!(huge / 512 < PACKED / CHUNK);
            for (used, chunk) in seen.iter().zip(memory.chunks_exact(PAGE)) {
                if !used {
                    assert!(chunk.iter().all(|&v| v == 0));
                }
            }
            std::println!(
                "policy={} bytes={} large={} small={} guards={}",
                policy.name(),
                PACKED,
                huge / 512,
                pages - huge,
                seen.len() - pages
            );
        }
    }

    #[test]
    fn placement_never_reorders_before_alias_checks() {
        let mut dev = devices(PAGE, 0);
        assert!(Layout::placed(dev[9], &dev).is_err());
        dev[4] = dev[AUX];
        assert!(Layout::placed(CTL, &dev).is_err());
        assert!(Policy::named("huge ").is_none());
        assert_eq!(Policy::named("huge").unwrap().name(), "huge");
    }
}
