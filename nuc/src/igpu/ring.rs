//! One-shot arithmetic in the Render Command Streamer. No queue selection,
//! command words, page numbers, or addresses can be provided by a caller.
use super::{
    control::{Result, Snapshot},
    stream,
};
use alloc::{vec, vec::Vec};
#[cfg(feature = "native-eu")]
mod eu;
#[cfg(feature = "native-head")]
pub(in crate::igpu) use eu::head;
mod idle;
mod image;
#[cfg(feature = "native-rated")]
pub(in crate::igpu) mod rated;
pub(in crate::igpu) use idle::Idle;
#[cfg(feature = "native-surface")]
pub(super) mod scan;
pub(super) const STRIP: u32 = 0x0078_0000;
const _: () =
    assert!(STRIP as usize == 1920 * 1024 * 4 && STRIP as usize + BYTES + PAGE <= 1920 * 1080 * 4);
pub(super) use image::Image;
#[cfg(test)]
mod tests;

pub(super) const PAGE: usize = 4096;
pub(super) const PAGES: usize = 96;
pub(super) const BYTES: usize = PAGE * PAGES;
const PAGE_WORDS: usize = PAGE / 4;
const WINDOWS: [u32; 5] = [
    0x6000_0000,
    0x8000_0000,
    0xa000_0000,
    0xc000_0000,
    0x4000_0000,
];
const GUARD: u32 = 0x9753_cdab;
const HWSP: usize = 1;
const CONTEXT: usize = 4;
const COMMANDS: usize = 72;
const OUTPUT: usize = 76;
const PML4: usize = 80;
const SQ: u64 = 0x2510;
const HWS: u64 = 0x2080;
const LOAD: u64 = 0x2550;
const STATUS: u64 = 0x2234;
const MI: u64 = 0x209c;
const CSB: u64 = 0x23a0;
const SYNC: u64 = 0x101008;
// Gen12 RING_FAULT_REG, sampled under GT forcewake. Never acknowledge it.
const FAULT: u64 = 0xcec4;
pub(super) const PTE_BASE: u64 = 8 << 20;

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub(super) struct Window(u32);
impl Window {
    #[cfg(feature = "native-surface")]
    pub(super) fn is_strip_pte(offset: u64) -> bool {
        let w = Self(STRIP);
        (w.pte(0)..w.pte(PAGES)).contains(&offset) && offset % 8 == 0
    }
    pub(super) fn addr(self) -> u32 {
        self.0
    }
    fn page(self, n: usize) -> u32 {
        self.0 + (n * PAGE) as u32
    }
    fn pte(self, n: usize) -> u64 {
        PTE_BASE + u64::from(self.page(n) >> 12) * 8
    }
}

pub(super) trait Bus {
    fn pte(&mut self, offset: u64) -> Result<u64>;
    fn write_pte(&mut self, offset: u64, pte: u64) -> Result<()>;
    fn restore_pte(&mut self, offset: u64, original: u64) -> Result<()> {
        self.write_pte(offset, original)
    }
    fn reg(&mut self, offset: u64) -> Result<u32>;
    fn set(&mut self, offset: u64, data: u32) -> Result<()>;
    #[cfg(feature = "native-rated")]
    fn issue_rate(&mut self, _request: rated::Request) -> Result<()> {
        Err("rate-unavailable")
    }
    fn pause(&mut self);
    fn drain(&mut self) -> Result<()>;
}
/// No references into the DMA buffer are kept during device access.
pub(super) trait Buffer {
    fn word(&self, index: usize) -> u32;
    fn attached(&self, image: &Image) -> Result<()> {
        if image.window.0 == STRIP {
            Err("missing-gop")
        } else {
            Ok(())
        }
    }
}

pub(super) fn allowed_read(r: u64) -> bool {
    #[cfg(feature = "native-rated")]
    if r == rated::GUC_STATUS {
        return true;
    }
    #[cfg(feature = "native-stream")]
    if head::weights::REGS.contains(&r) || head::weights::RPS.contains(&r) {
        return true;
    }
    #[cfg(feature = "native-session")]
    if r == STATUS + 4 {
        return true;
    }
    // TGL PRM 2c, fuse mirrors and the active L3 policy. Read only.
    #[cfg(feature = "native-speed")]
    if matches!(r, 0x9134 | 0x9138 | 0x913c | 0xb020 | 0x1381b4) {
        return true;
    }
    matches!(
        r,
        HWS | STATUS
            | MI
            | CSB
            | LOAD
            | SYNC
            | 0x2034
            | 0x2030
            | 0x2038
            | 0x203c
            | 0x229c
            | 0x2068
            | 0x2074
            | 0x2180
            | FAULT
    ) || (SQ..SQ + 64).contains(&r) && r % 4 == 0
}
pub(super) fn allowed_write(r: u64) -> bool {
    matches!(r, HWS | LOAD | SYNC | SQ | 0x2514)
}

pub(super) fn pte_access(offset: u64, write: bool) -> bool {
    if offset % 8 != 0 || !(PTE_BASE..(16 << 20)).contains(&offset) {
        return false;
    }
    if !write && offset == PTE_BASE {
        return true;
    }
    WINDOWS
        .iter()
        .copied()
        .chain((cfg!(feature = "native-surface")).then_some(STRIP))
        .any(|base| {
            let w = Window(base);
            let extra = if write { 0 } else { 8 };
            (w.pte(0) - extra..w.pte(PAGES) + extra).contains(&offset)
        })
}
#[derive(Default, Debug)]
#[cfg_attr(feature = "native-surface", allow(dead_code))]
pub(super) struct Survey {
    pub sq: u16,
    pub witness: bool,
    pub scans: u8,
    pub occupied: u8,
}

pub(super) fn idle(s: &Snapshot) -> Result<()> {
    let v = s.samples;
    // Require the measured cold state, not merely a transient head==tail.
    if s.active != [1, 1]
        || v[0] != 0
        || v[1] != 7
        || v[2..7] != [0; 5]
        || v[7] != 0x200
        || v[8] != 1
        || v[9] != 0
        || v[10] != 0
        || v[11] != 0x7007
        || v[12] == v[13]
        || v[14] != 0
    {
        return Err("non-pristine-rcs");
    }
    Ok(())
}
fn ensure_empty(bus: &mut impl Bus, survey: &mut Survey) -> Result<()> {
    for (at, want) in [
        (STATUS, 1),
        (MI, 0x200),
        (CSB, 0x7007),
        (0x229c, 0),
        (HWS, 0),
        (0x2030, 0),
        (0x2034, 0),
        (0x2038, 0),
        (0x203c, 0),
    ] {
        if bus.reg(at)? != want {
            return Err("engine-in-use");
        }
    }
    if bus.reg(FAULT)? & 1 != 0 {
        return Err("existing-gpu-fault");
    }
    for i in 0..16 {
        if bus.reg(SQ + 4 * i)? != 0 {
            survey.sq |= 1 << i;
        }
    }
    if survey.sq != 0 {
        return Err("submission-occupied");
    }
    Ok(())
}
#[cfg(any(test, not(feature = "native-surface")))]
fn vacant(bus: &mut impl Bus, w: Window) -> Result<bool> {
    for i in 0..PAGES + 2 {
        if bus.pte(w.pte(0) - 8 + i as u64 * 8)? != 0 {
            return Ok(false);
        }
    }
    Ok(true)
}
#[cfg(any(test, not(feature = "native-surface")))]
pub(super) fn select(bus: &mut impl Bus, survey: &mut Survey) -> Result<Window> {
    ensure_empty(bus, survey)?;
    // GOP scanout starts at the aperture base on the measured NUC. A
    // present first PTE rules out an unimplemented window that returns 0.
    let fb = bus.pte(PTE_BASE)?;
    if fb & 1 == 0 || fb == u64::MAX {
        return Err("no-ggtt-witness");
    }
    survey.witness = true;
    for a in WINDOWS {
        survey.scans += 1;
        let w = Window(a);
        if vacant(bus, w)? {
            return Ok(w);
        }
        survey.occupied += 1;
    }
    Err("no-empty-window")
}

#[derive(Default, Debug)]
pub(super) struct Trial {
    pub previous: Idle,
    #[cfg(feature = "native-rated")]
    pub rate: rated::Record,
    #[cfg(feature = "native-session")]
    pub status_hi: u32,
    #[cfg(feature = "native-eu")]
    pub eu: Option<eu::Evidence>,
    #[cfg(feature = "native-head")]
    pub times: Option<[u64; head::STAMPS]>,
    #[cfg(all(feature = "native-head", target_os = "uefi"))]
    pub elapsed: u64,
    #[cfg(all(feature = "native-speed", target_os = "uefi"))]
    pub topology: [u32; 4],
    #[cfg(all(feature = "native-stream", target_os = "uefi"))]
    pub cache: head::weights::Cache,
    #[cfg(all(feature = "native-stream", target_os = "uefi"))]
    pub rps: [u32; 4],
    #[cfg(all(feature = "native-speed", target_os = "uefi"))]
    pub frequency: [u32; 5],
    #[cfg(all(feature = "native-head", target_os = "uefi"))]
    pub calibration: [(u64, u32); 3],
    pub touched: bool,
    pub bound: usize,
    pub detached: usize,
    pub submitted: bool,
    pub pinned: bool,
    pub drained: bool,
    pub status: u32,
    pub head: u32,
    pub tail: u32,
    pub csb: u32,
    pub instruction: u32,
    pub fault: u32,
    pub acthd: u32,
    pub ccid: u32,
    pub ctl: u32,
    pub start: u32,
    pub mi: u32,
    pub polls: usize,
    pub results: [i64; 3],
    pub tags: [u32; 3],
}
fn sync(bus: &mut impl Bus) -> Result<()> {
    core::sync::atomic::fence(core::sync::atomic::Ordering::SeqCst);
    bus.set(SYNC, 1)?;
    if bus.reg(SYNC)? != 0 {
        return Err("ggtt-flush");
    }
    bus.drain()
}

fn store_check(bus: &mut impl Bus, at: u64, x: u32) -> Result<()> {
    bus.set(at, x)?;
    if bus.reg(at)? != x {
        Err("register-readback")
    } else {
        Ok(())
    }
}

fn submitted(bus: &mut impl Bus, buf: &impl Buffer, _im: &Image, r: &mut Trial) -> Result<()> {
    // From here, a write status alone can no longer prove that DMA stopped.
    r.submitted = true;
    #[cfg(all(feature = "native-head", target_os = "uefi"))]
    let start = if _im.full {
        crate::igpu::efi::clock()
    } else {
        0
    };
    bus.set(LOAD, 1)?;
    let mut consecutive = 0;
    let limit = 5000;
    #[cfg(feature = "native-head")]
    let limit = if _im.full {
        if cfg!(feature = "native-speed") {
            300_000
        } else {
            100_000
        }
    } else {
        limit
    };
    for i in 1..=limit {
        bus.pause();
        r.polls = i;
        // Same RO Gen12 RPSTAT1 field as i915 intel_rps_get_cagf.
        // Sampling is optional and must not short-circuit DMA completion.
        #[cfg(all(feature = "native-speed", target_os = "uefi"))]
        if _im.full && i % 256 == 0 {
            let [low, high, sum, n, missing] = &mut r.frequency;
            let v = bus.reg(0x1381b4).unwrap_or(0);
            let f = (v >> 11) & 511;
            if f == 0 || v == u32::MAX {
                *missing += 1;
            } else {
                *low = if *n == 0 { f } else { (*low).min(f) };
                *high = (*high).max(f);
                *sum += f;
                *n += 1;
            }
        }
        r.status = bus.reg(STATUS)?;
        r.mi = bus.reg(MI)?;
        r.csb = bus.reg(CSB)?;
        let sent = (0..3).all(|g| buf.word(image::at(g) + 2) == stream::TAG);
        #[cfg(feature = "native-eu")]
        let sent = sent && (_im.eu.is_none() || eu::reached_end(buf));
        #[cfg(feature = "native-head")]
        let sent = sent && (!_im.full || eu::reached_end(buf));
        if r.status & 0x4000_009f == 1
            && r.mi & 0x200 != 0
            && r.csb != r.previous.csb()
            && r.csb != u32::MAX
            && sent
        {
            consecutive += 1;
            if consecutive >= 4 {
                break;
            }
        } else {
            consecutive = 0;
        }
    }
    r.head = bus.reg(0x2034)?;
    r.tail = bus.reg(0x2030)?;
    #[cfg(all(feature = "native-head", target_os = "uefi"))]
    if _im.full {
        r.elapsed = crate::igpu::efi::clock().wrapping_sub(start);
    }
    r.fault = bus.reg(FAULT)?;
    r.acthd = bus.reg(0x2074)?;
    r.ccid = bus.reg(0x2180)?;
    #[cfg(feature = "native-session")]
    {
        r.status_hi = bus.reg(STATUS + 4)?;
    }
    r.ctl = bus.reg(0x203c)?;
    r.start = bus.reg(0x2038)?;
    r.instruction = bus.reg(0x2068)?;
    bus.drain()?;
    core::sync::atomic::fence(core::sync::atomic::Ordering::SeqCst);
    for i in 0..3 {
        let pos = image::at(i);
        r.tags[i] = buf.word(pos + 2);
        r.results[i] = (i64::from(buf.word(pos + 1)) << 32) | i64::from(buf.word(pos));
    }
    #[cfg(feature = "native-eu")]
    if let Some(ref expected) = _im.eu {
        r.eu = Some(eu::Evidence::capture(buf, expected));
    }
    if r.fault & 1 != 0 {
        return Err("gpu-page-fault");
    }
    if consecutive < 4
        || bus.reg(STATUS)? & 0x4000_009f != 1
        || bus.reg(MI)? & 0x200 == 0
        || r.tags != [stream::TAG; 3]
    {
        return Err("unconfirmed-dma");
    }
    #[cfg(feature = "native-session")]
    if _im.full
        && (r.status != 0x18001
            || r.mi != 0x200
            || r.head != _im.tail
            || r.tail != _im.tail
            || r.start != _im.window.page(COMMANDS)
            || r.ctl != 0x3000
            || r.fault != 0)
    {
        return Err("unconfirmed-session");
    }
    #[cfg(feature = "native-head")]
    if _im.full {
        r.times = Some(head::timestamps(buf));
    }
    r.drained = true;
    Ok(())
}

pub(super) fn run(
    bus: &mut impl Bus,
    buf: &impl Buffer,
    im: &Image,
    execute: bool,
    r: &mut Trial,
) -> Result<()> {
    if r.touched || r.submitted || r.pinned || r.bound != 0 {
        return Err("trial-reuse");
    }
    r.previous.check(bus)?;
    if !im.unchanged(bus)? {
        return Err("window-changed");
    }
    im.check(buf, false)?;
    let mut registers = false;
    let mut modified = 0;
    let result = (|| -> Result<()> {
        for i in 0..PAGES {
            let at = im.window.pte(i);
            if bus.pte(at)? != im.original(i) {
                return Err("pte-race");
            }
            modified = i + 1; // account for a possible posted write even on error
            r.touched = true;
            bus.write_pte(at, im.pte(i))?;
            if bus.pte(at)? != im.pte(i) {
                return Err("pte-readback");
            }
            r.bound += 1;
        }
        sync(bus)?;
        for i in 0..PAGES {
            if bus.pte(im.window.pte(i))? != im.pte(i) {
                return Err("pte-change");
            }
        }
        buf.attached(im)?;
        im.check(buf, false)?;
        if execute {
            r.previous.check(bus)?;
            let desc = r.previous.descriptor(im);
            registers = true;
            store_check(bus, HWS, im.window.page(HWSP))?;
            store_check(bus, SQ + 4, (desc >> 32) as u32)?;
            store_check(bus, SQ, desc as u32)?;
            for i in 2..16 {
                if bus.reg(SQ + 4 * i)? != 0 {
                    return Err("submission-changed");
                }
            }
            if bus.reg(STATUS)? != r.previous.status()
                || bus.reg(MI)? != 0x200
                || bus.reg(CSB)? != r.previous.csb()
            {
                return Err("no-longer-idle");
            }
            #[cfg(feature = "native-rated")]
            let rated = r.rate.level != rated::Level::Stock;
            #[cfg(not(feature = "native-rated"))]
            let rated = false;
            if !rated {
                submitted(bus, buf, im, r)?;
            }
            #[cfg(feature = "native-rated")]
            if rated {
                if !im.full || r.previous.count() == 0 {
                    return Err("rate-cold");
                }
                let mut record = r.rate;
                let result = rated::during(bus, &mut record, |b| submitted(b, buf, im, r));
                r.rate = record;
                result?;
            }
        }
        im.check(buf, execute)
    })();
    // No deallocation after a failed doorbell, and no writes to an active
    // engine. The EFI stays in a power-off-only state if quiescence is unknown.
    if r.submitted && !r.drained {
        r.pinned = true;
        return result.and(Err("not-drained"));
    }
    if registers {
        let restore = (|| -> Result<()> {
            if bus.reg(STATUS)? & 0x4000_009f != 1 || bus.reg(MI)? & 0x200 == 0 {
                return Err("engine-changed");
            }
            let desc = r.previous.descriptor(im);
            for (at, own) in [
                (SQ, desc as u32),
                (SQ + 4, (desc >> 32) as u32),
                (HWS, im.window.page(HWSP)),
            ] {
                let live = bus.reg(at)?;
                if live == 0 {
                    continue;
                }
                if live != own {
                    return Err("foreign-register");
                }
                store_check(bus, at, 0)?;
            }
            Ok(())
        })();
        if let Err(e) = restore {
            r.pinned = true;
            return Err(e);
        }
    }
    for i in (0..modified).rev() {
        let at = im.window.pte(i);
        let clean = (|| -> Result<()> {
            let v = bus.pte(at)?;
            let old = im.original(i);
            if v != old && v != im.pte(i) {
                return Err("foreign-pte");
            }
            if v != old {
                bus.restore_pte(at, old)?;
            }
            if bus.pte(at)? != old {
                return Err("pte-restore");
            }
            Ok(())
        })();
        if clean.is_err() {
            r.pinned = true;
        } else {
            r.detached += 1;
        }
    }
    if modified > 0 && sync(bus).is_err() {
        r.pinned = true;
    }
    if modified > 0 && !matches!(im.unchanged(bus), Ok(true)) {
        r.pinned = true;
    }
    if r.pinned {
        return Err("pte-cleanup");
    }
    result
}
