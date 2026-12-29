//! Read-only classification. Present aliases, including apparently repeated
//! scratch pages, are never a source of free virtual addresses. The only
//! exception for a live mapping is a specifically requested GOP strip.
use super::*;
const ADDRESS: u64 = (1 << 39) - 4096;
const N: usize = PAGES + 2;

#[derive(Default, Debug, Copy, Clone)]
pub(in crate::igpu) struct Stats {
    pub zero: usize,
    pub present: usize,
    pub same: usize,
    pub sequential: usize,
}
impl Stats {
    fn count(e: &[u64; N]) -> Self {
        let mut s = Self::default();
        for (i, &v) in e.iter().enumerate() {
            s.zero += usize::from(v == 0);
            s.present += usize::from(v & 1 != 0);
            s.same += usize::from(v == e[0]);
            s.sequential += usize::from((e[0] & ADDRESS) + i as u64 * PAGE as u64 == v & ADDRESS);
        }
        s
    }
}
#[derive(Clone, Copy, PartialEq, Eq)]
pub(in crate::igpu) struct Plan {
    pub(in crate::igpu) window: Window,
    pub(super) saved: [u64; N],
    first: u64,
}
impl Plan {
    fn read(bus: &mut impl Bus, addr: u32, first: u64) -> Result<Self> {
        let window = Window(addr);
        let mut saved = [0; N];
        for (i, slot) in saved.iter_mut().enumerate() {
            *slot = bus.pte(window.pte(0) - 8 + i as u64 * 8)?;
        }
        Ok(Self {
            window,
            saved,
            first,
        })
    }
    fn permitted(&self) -> bool {
        let old = self.saved[0];
        if self.window.0 != STRIP {
            return WINDOWS.contains(&self.window.0)
                && old & 1 == 0
                && old >> 39 == 0
                && self.saved.iter().all(|&v| v == old);
        }
        // The authorized range must have the physical progression of the
        // linear GOP, even across the two unmodified boundary pages.
        let start = self.first & ADDRESS;
        self.first & 1 != 0
            && start != 0
            && self.first >> 39 == 0
            && self.saved.iter().enumerate().all(|(i, &v)| {
                let expected = start + u64::from(STRIP) + (i * PAGE) as u64 - PAGE as u64;
                v & 1 != 0
                    && v >> 39 == 0
                    && v & ADDRESS == expected
                    && v & 4095 == self.first & 4095
            })
    }
    pub(super) fn validate(&self, dma: u64) -> Result<()> {
        if !self.permitted() {
            return Err("mapping-policy");
        }
        if self.window.0 == STRIP {
            if dma > (1u64 << 32) - BYTES as u64 {
                return Err("surface-dma-range");
            }
            let start = self.first & ADDRESS;
            if dma < start + 8294400 && dma + BYTES as u64 > start {
                return Err("surface-overlap");
            }
        }
        Ok(())
    }
}

#[derive(Default)]
pub(in crate::igpu) struct Report {
    pub windows: [Stats; 5],
    pub strip: Stats,
    pub free: Option<Plan>,
    pub display: Option<Plan>,
    pub in_stolen: bool,
}
impl Report {
    pub(in crate::igpu) fn choice(&self, strip: bool) -> Result<&Plan> {
        match (&self.free, &self.display, strip) {
            (Some(p), _, false) => Ok(p),
            (Some(_), _, true) => Err("free-preferred"),
            (None, Some(p), true) => Ok(p),
            (None, _, false) => Err("no-free-window"),
            _ => Err("not-linear"),
        }
    }
}
pub(in crate::igpu) fn inspect(
    bus: &mut impl Bus,
    stolen: Option<u64>,
    out: &mut Report,
    previous: Idle,
) -> Result<()> {
    *out = Report::default();
    previous.check(bus)?;
    let first = bus.pte(PTE_BASE)?;
    if first & 1 == 0 || first == u64::MAX || first & ADDRESS == 0 {
        return Err("no-ggtt-witness");
    }
    for (i, addr) in WINDOWS.into_iter().enumerate() {
        let p = Plan::read(bus, addr, first)?;
        out.windows[i] = Stats::count(&p.saved);
        if p.permitted()
            && (out.free.is_none() || p.saved[0] == 0 && out.free.as_ref().unwrap().saved[0] != 0)
        {
            out.free = Some(p);
        }
    }
    let p = Plan::read(bus, STRIP, first)?;
    out.strip = Stats::count(&p.saved);
    out.in_stolen = stolen.is_some_and(|base| {
        base != 0
            && base < 1 << 39
            && (first & ADDRESS) >= base
            && (first & ADDRESS) + 8294400 <= base + (64 << 20)
    });
    if p.permitted() {
        out.display = Some(p);
    }
    if bus.pte(PTE_BASE)? != first {
        return Err("display-changed");
    }
    Ok(())
}

/// This optional path is deliberately a finite sequence. Never count a
/// dry run for a different mapping toward the three required successes.
pub(in crate::igpu) fn next(stage: u8, cmd: &str) -> Result<(&'static str, u8)> {
    match (stage, cmd) {
        (0..=5, "IGPU PROBE") => Ok(("probe", 1)),
        (0, _) => Err("probe-first"),
        (1, "IGPU WAKE") => Ok(("wake", 1)),
        (1, "IGPU SCAN") => Ok(("scan", 2)),
        (2..=4, "IGPU MAP") => Ok(("map", stage + 1)),
        (5, "IGPU ALU") => Ok(("alu", 0)),
        (2, "IGPU STRIP") => Ok(("strip", 6)),
        (6..=7, "IGPU STRIP") => Ok(("strip", stage + 1)),
        (8, "IGPU DOT") => Ok(("dot", 0)),
        #[cfg(feature = "native-eu")]
        (8, "IGPU SIMD") => Ok(("simd", 0)),
        #[cfg(feature = "native-eu")]
        (8, "IGPU PROJECT") => Ok(("project", 0)),
        #[cfg(feature = "native-head")]
        (8, "IGPU HEAD") => Ok(("head", 0)),
        (1, _) => Err("scan-first"),
        (_, "IGPU ALU" | "IGPU DOT" | "IGPU SIMD" | "IGPU PROJECT" | "IGPU HEAD") => {
            Err("map-first")
        }
        _ => Err("wrong-stage"),
    }
}
