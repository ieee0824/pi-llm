//! Native-ring firmware boundary. All DMA pages come from the GPU's own
//! PCI_IO protocol, including the IOMMU mapping. No identity-map fallback.
use super::*;
use crate::igpu::ring::{self, Buffer, Bus, Image, Trial, BYTES, PAGE, PAGES};
use core::sync::atomic::{fence, AtomicBool};

#[cfg(feature = "native-head")]
mod projection;
#[cfg(feature = "native-surface")]
mod surface;
pub(super) fn retained() -> bool {
    #[cfg(feature = "native-surface")]
    return surface::reservations() != 0;
    #[cfg(not(feature = "native-surface"))]
    false
}
#[cfg(feature = "native-surface")]
pub(super) fn stop_if_retained() {
    if retained() {
        park();
    }
}

static PARK: AtomicBool = AtomicBool::new(false);
pub(super) fn finished() -> bool {
    PARK.load(Ordering::Relaxed)
}
fn park() {
    PARK.store(true, Ordering::Relaxed);
}

impl Bus for Pci {
    fn reg(&mut self, offset: u64) -> Result<u32> {
        if !ring::allowed_read(offset) {
            return Err("register-read");
        }
        let mut v = 0u32;
        // SAFETY: one DWORD inside BAR0 on the confirmed TGL.
        let s = unsafe { (self.read)(self, DWORD, 0, offset, 1, ptr::addr_of_mut!(v).cast()) };
        if s != Status::SUCCESS || v == u32::MAX {
            return Err("mmio-read");
        }
        Ok(v)
    }
    fn set(&mut self, offset: u64, mut data: u32) -> Result<()> {
        if !ring::allowed_write(offset) {
            return Err("register-write");
        }
        // SAFETY: context submission, HWS or TLB flush only.
        let s = unsafe { (self.write)(self, DWORD, 0, offset, 1, ptr::addr_of_mut!(data).cast()) };
        if s == Status::SUCCESS {
            Ok(())
        } else {
            Err("mmio-write")
        }
    }
    fn pte(&mut self, offset: u64) -> Result<u64> {
        if !ring::pte_access(offset, false) {
            return Err("pte-offset");
        }
        let mut v = 0u64;
        // SAFETY: WidthUint64 reads a single aligned PTE from BAR0.
        let s = unsafe { (self.read)(self, 3, 0, offset, 1, ptr::addr_of_mut!(v).cast()) };
        if s == Status::SUCCESS {
            Ok(v)
        } else {
            Err("pte-read")
        }
    }
    fn write_pte(&mut self, offset: u64, mut v: u64) -> Result<()> {
        if !ring::pte_access(offset, true) || (v != 0 && (v & 4095 != 1 || v >= 1 << 39)) {
            return Err("pte-target");
        }
        // SAFETY: a fixed scratch window only. Ownership and the old
        // contents were verified immediately before this operation.
        let s = unsafe { (self.write)(self, 3, 0, offset, 1, ptr::addr_of_mut!(v).cast()) };
        if s == Status::SUCCESS {
            Ok(())
        } else {
            Err("pte-write")
        }
    }
    #[cfg(feature = "native-surface")]
    fn restore_pte(&mut self, offset: u64, mut original: u64) -> Result<()> {
        let strip = ring::Window::is_strip_pte(offset);
        if !ring::pte_access(offset, true) || original >> 39 != 0 || (original & 1 != 0) != strip {
            return Err("restore-offset");
        }
        // SAFETY: exact descriptor saved locally and checked again before
        // the replacement, at its original slot in the bounded window.
        let s = unsafe { (self.write)(self, 3, 0, offset, 1, ptr::addr_of_mut!(original).cast()) };
        if s == Status::SUCCESS {
            Ok(())
        } else {
            Err("pte-write")
        }
    }
    fn drain(&mut self) -> Result<()> {
        // SAFETY: same live EFI_PCI_IO_PROTOCOL instance.
        if unsafe { (self.flush)(self) } == Status::SUCCESS {
            Ok(())
        } else {
            Err("pci-flush")
        }
    }
    fn pause(&mut self) {
        self.delay();
    }
}

struct Common {
    host: NonNull<u32>,
    bytes: usize,
    device: u64,
    handle: *mut c_void,
    mapped: bool,
}
impl Buffer for Common {
    fn word(&self, index: usize) -> u32 {
        assert!(index < self.bytes / 4);
        // SAFETY: live common allocation, CPU reads only during/after DMA.
        unsafe { self.host.as_ptr().add(index).read_volatile() }
    }
}
impl Common {
    fn allocate(hw: &mut Pci) -> Result<Self> {
        Self::allocate_bytes(hw, BYTES)
    }
    fn allocate_bytes(hw: &mut Pci, bytes: usize) -> Result<Self> {
        if bytes == 0 || bytes % PAGE != 0 || bytes > 2 << 20 {
            return Err("common-size");
        }
        let mut p = ptr::null_mut();
        // SAFETY: AllocateAnyPages, EfiBootServicesData, no special attributes.
        let s = unsafe { (hw.allocate)(hw, 0, 4, bytes / PAGE, &mut p, 0) };
        if s != Status::SUCCESS {
            return Err("common-allocate");
        }
        let Some(host) = NonNull::new(p.cast::<u32>()) else {
            park();
            return Err("common-null");
        };
        let mut m = Self {
            host,
            bytes,
            device: 0,
            handle: ptr::null_mut(),
            mapped: false,
        };
        if p as usize % PAGE != 0 || (p as usize).checked_add(bytes).is_none() {
            park();
            return Err("common-alignment");
        }
        // SAFETY: the successful allocation contains exactly the requested number of bytes.
        unsafe {
            ptr::write_bytes(p.cast::<u8>(), 0, bytes);
        }
        let mut n = bytes;
        // SAFETY: BusMasterCommonBuffer for the same PCI device and pages.
        let s = unsafe { (hw.map)(hw, 2, p, &mut n, &mut m.device, &mut m.handle) };
        m.mapped = s == Status::SUCCESS;
        if !m.mapped || n != bytes {
            let err = if m.mapped { "short-map" } else { "common-map" };
            m.release(hw)?;
            return Err(err);
        }
        Ok(m)
    }
    fn fill(&self, image: &Image) {
        assert_eq!(self.bytes, BYTES);
        assert_eq!(image.words.len(), BYTES / 4);
        // SAFETY: GPU has no mapping of these pages yet, and host, image
        // and the UEFI driver's storage are disjoint live allocations.
        unsafe {
            ptr::copy_nonoverlapping(image.words.as_ptr(), self.host.as_ptr(), BYTES / 4);
        }
        fence(Ordering::SeqCst);
    }
    // No Drop by design. A failed submission or uncertain cleanup must
    // retain BOTH the common mapping and allocation until power-off.
    fn release(self, hw: &mut Pci) -> Result<()> {
        // SAFETY: called once, only if nothing has been submitted or if idle
        // and every reference from our window has been verifiably removed.
        if self.mapped && unsafe { (hw.unmap)(hw, self.handle) } != Status::SUCCESS {
            park();
            return Err("common-unmap");
        }
        // SAFETY: same pointer and number of pages returned by AllocateBuffer.
        if unsafe { (hw.free)(hw, self.bytes / PAGE, self.host.as_ptr().cast()) } != Status::SUCCESS
        {
            park();
            return Err("common-free");
        }
        Ok(())
    }
}

fn critical(
    hw: &mut Pci,
    cfg: &Config,
    out: &mut String,
    action: impl FnOnce(&mut Pci) -> Result<()>,
) -> Result<()> {
    let mut s = Snapshot::default();
    let result = {
        // SAFETY: invoked only from the synchronous BSP at TPL_APPLICATION.
        // Only fixed PCI MMIO, short delays and volatile checks until drop.
        let _priority = unsafe { boot::raise_tpl(boot::Tpl::NOTIFY) };
        while_awake(hw, cfg, true, &mut s, |p, state| {
            ring::idle(state)?;
            action(p)
        })
    };
    writeln!(
        out,
        "IGPU ACK gt={:08x} render={:08x} after_gt={:08x} after_render={:08x}",
        s.active[0], s.active[1], s.after[0], s.after[1]
    )
    .unwrap();
    if s.attempted
        && (s.after != s.before || matches!(result, Err("restore" | "ack-read" | "unreadable-ack")))
    {
        park();
    }
    result
}

pub(super) fn trial(
    hw: &mut Pci,
    cfg: &Config,
    out: &mut String,
    cmd: &str,
    _data: Option<&[u8]>,
) -> Result<()> {
    let execute = matches!(
        cmd,
        "IGPU ALU" | "IGPU DOT" | "IGPU SIMD" | "IGPU PROJECT" | "IGPU HEAD"
    );
    let strip = matches!(
        cmd,
        "IGPU STRIP" | "IGPU DOT" | "IGPU SIMD" | "IGPU PROJECT" | "IGPU HEAD"
    );
    #[cfg(feature = "native-surface")]
    let report = surface::survey(hw, cfg, out)?;
    #[cfg(feature = "native-surface")]
    if cmd == "IGPU SCAN" {
        return Ok(());
    }
    #[cfg(feature = "native-surface")]
    let plan = report.choice(strip)?;
    #[cfg(not(feature = "native-surface"))]
    let w = {
        let mut window = None;
        let mut survey = ring::Survey::default();
        let observed = critical(hw, cfg, out, |hw| {
            window = Some(ring::select(hw, &mut survey)?);
            Ok(())
        });
        writeln!(
            out,
            "IGPU GGTT witness={} scans={} occupied={} sq={:04x}",
            u8::from(survey.witness),
            survey.scans,
            survey.occupied,
            survey.sq
        )
        .unwrap();
        observed?;
        window.ok_or("no-window")?
    };
    #[cfg(feature = "native-head")]
    let mut projection = if cmd == "IGPU HEAD" {
        Some(projection::Session::prepare(
            _data.ok_or("no-projection")?,
            out,
        )?)
    } else {
        None
    };
    let mem = Common::allocate(hw)?;
    let mut r = Trial::default();
    let result = (|| -> Result<()> {
        #[cfg(feature = "native-surface")]
        let image = Image::from_plan(plan, mem.device)?;
        #[cfg(not(feature = "native-surface"))]
        let image = Image::new(w, mem.device)?;
        #[cfg(feature = "native-eu")]
        let image = if matches!(cmd, "IGPU SIMD" | "IGPU PROJECT") {
            let mut im = image;
            im.enable_eu(_data)?;
            im
        } else {
            image
        };
        #[cfg(feature = "native-head")]
        let image = if let Some(ref mut session) = projection {
            let mut im = image;
            session.bind(hw, &mem, &mut im, out)?;
            im
        } else {
            image
        };
        writeln!(
            out,
            "IGPU IMAGE bytes={BYTES} window={:08x} tail={} reference={},{},{}",
            image.window.addr(),
            image.tail,
            image.expected[0],
            image.expected[1],
            image.expected[2]
        )
        .unwrap();
        mem.fill(&image);
        hw.drain()?;
        #[cfg(feature = "native-surface")]
        if strip {
            return surface::run(hw, cfg, out, &mem, &image, execute, &mut r);
        }
        critical(hw, cfg, out, |hw| {
            ring::run(hw, &mem, &image, execute, &mut r)
        })
    })();
    if r.submitted || r.pinned {
        park();
    }
    let hold = strip && r.touched;
    #[cfg(feature = "native-surface")]
    if hold {
        surface::reserve();
        writeln!(
            out,
            "IGPU RESERVED pages={} until=poweroff",
            surface::reservations() as usize * PAGES
        )
        .unwrap();
    }
    let release = if r.pinned || hold {
        Ok(())
    } else {
        mem.release(hw)
    };
    if release.is_err() {
        r.pinned = true;
    }
    writeln!(
        out,
        "IGPU MAP bound={} detached={} pinned={} submitted={} drained={}",
        r.bound,
        r.detached,
        u8::from(r.pinned),
        u8::from(r.submitted),
        u8::from(r.drained)
    )
    .unwrap();
    if r.submitted {
        writeln!(
            out,
            "IGPU TRACE fault={:08x} active={:08x} ccid={:08x} start={:08x} ctl={:08x}",
            r.fault, r.acthd, r.ccid, r.start, r.ctl
        )
        .unwrap();
        writeln!(out,"IGPU ENGINE polls={} status={:08x} mi={:08x} csb={:08x} head={:08x} tail={:08x} ipehr={:08x}",
            r.polls,r.status,r.mi,r.csb,r.head,r.tail,r.instruction).unwrap();
        writeln!(
            out,
            "IGPU RESULT values={},{},{} tags={:08x},{:08x},{:08x}",
            r.results[0], r.results[1], r.results[2], r.tags[0], r.tags[1], r.tags[2]
        )
        .unwrap();
    }
    #[cfg(feature = "native-eu")]
    if let Some(ref ev) = r.eu {
        writeln!(out,"IGPU EU marks={:08x},{:08x},{:08x},{:08x} rows={} x0={} x1={} weights={} dot={} first={:08x},{:08x},{:08x},{:08x}",
          ev.marks[0],ev.marks[1],ev.marks[2],ev.marks[3],ev.matches[0],ev.matches[1],ev.matches[2],ev.matches[3],ev.matches[4],
          ev.first[0],ev.first[1],ev.first[2],ev.first[3]).unwrap();
        out.push_str("IGPU SIMD values=");
        for (i, x) in ev.values.into_iter().enumerate() {
            if i > 0 {
                out.push(',');
            }
            write!(out, "{x}").unwrap();
        }
        out.push('\n');
        if let Some(ref t) = ev.tile {
            writeln!(
                out,
                "IGPU TILE dots={} terms={} scores={} dots_crc={:08x} terms_crc={:08x}",
                t.matched[0], t.matched[1], t.matched[2], t.crc[0], t.crc[1]
            )
            .unwrap();
            if let Some((k, i, want, got)) = t.first {
                writeln!(
                    out,
                    "IGPU DIFF stage={k} index={i} cpu={want:08x} gpu={got:08x}"
                )
                .unwrap();
            }
            out.push_str("IGPU SCORES bits=");
            for (i, x) in t.scores.iter().enumerate() {
                if i > 0 {
                    out.push(',');
                }
                write!(out, "{x:08x}").unwrap();
            }
            out.push('\n');
        }
    }
    #[cfg(feature = "native-head")]
    if let Some(session) = projection {
        session.finish(hw, out, &r, hold)?;
    }
    release?;
    result
}
