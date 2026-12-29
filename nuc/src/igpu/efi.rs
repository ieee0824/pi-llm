//! EFI_PCI_IO_PROTOCOL prefix. GetProtocol keeps the existing GOP attached.
//! No PCI configuration writes or driver disconnection. Only native-ring
//! enables the separate, firmware-allocated common-buffer experiment.
#[cfg(feature = "native-ring")]
mod dma;
#[cfg(feature = "native-restart")]
mod video;
use super::control::*;
use alloc::string::String;
use core::{
    ffi::c_void,
    fmt::Write,
    ptr::{self, NonNull},
    sync::atomic::{AtomicU8, Ordering},
    time::Duration,
};
#[cfg(feature = "native-generate")]
pub(crate) use dma::Four;
#[cfg(feature = "native-session")]
pub use dma::Lab;
use uefi::{
    boot::{self, OpenProtocolAttributes, OpenProtocolParams},
    proto::{
        console::gop::{GraphicsOutput, PixelFormat},
        unsafe_protocol,
    },
    Handle, Status,
};

type Mem = unsafe extern "efiapi" fn(*mut Pci, u32, u8, u64, usize, *mut c_void) -> Status;
type Cfg = unsafe extern "efiapi" fn(*mut Pci, u32, u32, usize, *mut c_void) -> Status;
type Opaque = *const c_void;
const DWORD: u32 = 2;
#[repr(C)]
#[unsafe_protocol("4cf5b200-68b8-4ca5-9eec-b23e3f50029a")]
struct Pci {
    poll: [Opaque; 2],
    read: Mem,
    write: Mem,
    io: [Opaque; 2],
    cfg: Cfg,
    unused: [Opaque; 2], // Pci.Write, CopyMem
    map: unsafe extern "efiapi" fn(
        *mut Pci,
        u32,
        *mut c_void,
        *mut usize,
        *mut u64,
        *mut *mut c_void,
    ) -> Status,
    unmap: unsafe extern "efiapi" fn(*mut Pci, *mut c_void) -> Status,
    allocate: unsafe extern "efiapi" fn(*mut Pci, u32, u32, usize, *mut *mut c_void, u64) -> Status,
    free: unsafe extern "efiapi" fn(*mut Pci, usize, *mut c_void) -> Status,
    flush: unsafe extern "efiapi" fn(*mut Pci) -> Status,
    location: unsafe extern "efiapi" fn(
        *mut Pci,
        *mut usize,
        *mut usize,
        *mut usize,
        *mut usize,
    ) -> Status,
    attributes: Opaque,
    bar: unsafe extern "efiapi" fn(*mut Pci, u8, *mut u64, *mut *mut c_void) -> Status,
}

const _: () = {
    assert!(core::mem::offset_of!(Pci, read) == 2 * 8);
    assert!(core::mem::offset_of!(Pci, cfg) == 6 * 8);
    assert!(core::mem::offset_of!(Pci, map) == 9 * 8);
    assert!(core::mem::offset_of!(Pci, allocate) == 11 * 8);
    assert!(core::mem::offset_of!(Pci, flush) == 13 * 8);
    assert!(core::mem::offset_of!(Pci, location) == 14 * 8);
    assert!(core::mem::offset_of!(Pci, bar) == 16 * 8);
};

impl Pci {
    fn location(&mut self) -> Option<[usize; 4]> {
        let (mut s, mut b, mut d, mut f) = (0, 0, 0, 0);
        // SAFETY: matched EFI protocol, four writable UINTN slots.
        (unsafe { (self.location)(self, &mut s, &mut b, &mut d, &mut f) } == Status::SUCCESS)
            .then_some([s, b, d, f])
    }
    fn config(&mut self, at: u32) -> Result<u32> {
        let mut value = 0u32;
        // SAFETY: one aligned DWORD, firmware validates configuration limits.
        let s = unsafe { (self.cfg)(self, DWORD, at, 1, ptr::addr_of_mut!(value).cast()) };
        if s == Status::SUCCESS {
            Ok(value)
        } else {
            Err("pci-read")
        }
    }
    fn resource(&mut self, index: u8) -> Result<(u64, u64)> {
        let mut data = ptr::null_mut();
        // SAFETY: indices 0 (MMIO) and 2 (aperture). The result is allocated.
        let s = unsafe { (self.bar)(self, index, ptr::null_mut(), &mut data) };
        if s != Status::SUCCESS {
            return Err("bar-descriptor");
        }
        let raw = NonNull::new(data.cast::<u8>()).ok_or("bar-null")?;
        // SAFETY: check the QWORD Address Space tag, length and memory type
        // before reading the packed, unaligned AddrRangeMin and AddrLen.
        let res = unsafe {
            let p = raw.as_ptr();
            if *p != 0x8a || *p.add(1) != 43 || *p.add(2) != 0 || *p.add(3) != 0 {
                Err("bar-format")
            } else {
                Ok((
                    p.add(14).cast::<u64>().read_unaligned(),
                    p.add(38).cast::<u64>().read_unaligned(),
                ))
            }
        };
        // SAFETY: release the sole allocation from GetBarAttributes.
        unsafe { boot::free_pool(raw) }.map_err(|_| "bar-free")?;
        res
    }
    fn power(&mut self, cmd: u32) -> Result<u32> {
        if cmd & (1 << 20) == 0 {
            return Err("no-pci-cap");
        }
        let mut next = self.config(0x34)? & 255;
        let mut seen = 0u64;
        for _ in 0..48 {
            if !(0x40..=0xfc).contains(&next) || next & 3 != 0 {
                break;
            }
            let bit = 1u64 << (next / 4);
            if seen & bit != 0 {
                break;
            }
            seen |= bit;
            let cap = self.config(next)?;
            if cap & 255 == 1 && next <= 0xf8 {
                return self.config(next + 4);
            }
            next = (cap >> 8) & 255;
        }
        Err("pm-cap")
    }
}

impl Device for Pci {
    fn read(&mut self, at: u64) -> Result<u32> {
        if !matches!(at, GT_ACK | RENDER_ACK | CORE) && !SAMPLES.iter().any(|(_, r)| *r == at) {
            return Err("offset");
        }
        let mut v = 0u32;
        // SAFETY: whitelisted DWORD on a validated 16MiB BAR. No host pointer
        // is constructed from a PCI address.
        let s = unsafe { (self.read)(self, DWORD, 0, at, 1, ptr::addr_of_mut!(v).cast()) };
        if s == Status::SUCCESS {
            Ok(v)
        } else {
            Err("mem-read")
        }
    }
    fn request(&mut self, domain: Domain, on: bool) -> Result<()> {
        let mut value = 0x0001_0000u32 | u32::from(on);
        // SAFETY: only Forcewake bit 0, corresponding write-enable bit 16.
        let s = unsafe {
            (self.write)(
                self,
                DWORD,
                0,
                domain.request(),
                1,
                ptr::addr_of_mut!(value).cast(),
            )
        };
        if s == Status::SUCCESS {
            Ok(())
        } else {
            Err("wake-request")
        }
    }
    fn delay(&mut self) {
        boot::stall(Duration::from_micros(10));
    }
}

fn params(handle: Handle) -> OpenProtocolParams {
    OpenProtocolParams {
        handle,
        agent: boot::image_handle(),
        controller: None,
    }
}
fn display(out: &mut String) -> Option<(usize, usize)> {
    let mut surface = None;
    let mut count = 0;
    for h in boot::find_handles::<GraphicsOutput>().unwrap_or_default() {
        // SAFETY: synchronous BSP only, no mode change or framebuffer access.
        let Ok(mut g) = (unsafe {
            boot::open_protocol::<GraphicsOutput>(params(h), OpenProtocolAttributes::GetProtocol)
        }) else {
            continue;
        };
        let m = g.current_mode_info();
        let (w, h) = m.resolution();
        if m.pixel_format() != PixelFormat::BltOnly {
            let mut fb = g.frame_buffer();
            count += 1;
            surface = Some((fb.as_mut_ptr() as usize, fb.size()));
            writeln!(
                out,
                "IGPU GOP width={w} height={h} base={:x} bytes={}",
                fb.as_mut_ptr() as usize,
                fb.size()
            )
            .unwrap();
        } else {
            writeln!(out, "IGPU GOP width={w} height={h} blt=1").unwrap();
        }
    }
    surface.filter(|_| count == 1)
}

// The sole caller is the synchronous BSP. Stage zero is unarmed. A good
// PROBE arms WAKE and MAP. Three successful MAPs are required for ALU.
static STAGE: AtomicU8 = AtomicU8::new(0);
#[cfg(feature = "native-ring")]
pub fn finished() -> bool {
    dma::finished()
}
#[cfg(feature = "native-ring")]
pub fn power_off_only() -> bool {
    dma::finished() || dma::retained()
}

#[cfg(feature = "native-session")]
pub fn can_resume() -> bool {
    !finished() && STAGE.load(Ordering::Relaxed) == 9
}

fn inspect(
    out: &mut String,
    cmd: &str,
    _data: Option<&[u8]>,
    #[cfg(feature = "native-session")] lab: &mut Lab,
) -> Result<()> {
    on_device(
        out,
        cmd,
        #[cfg(feature = "native-restart")]
        lab.count(),
        #[cfg(feature = "native-ring")]
        |hw, cfg, log| {
            dma::trial(
                hw,
                cfg,
                log,
                cmd,
                _data,
                #[cfg(feature = "native-session")]
                lab,
            )
        },
    )
}

// The hot path reopens firmware protocols on the BSP and goes through
// the same PCI, host bridge, mode and aperture checks as the cold path.
fn on_device(
    out: &mut String,
    cmd: &str,
    #[cfg(feature = "native-restart")] prior: u8,
    #[cfg(feature = "native-ring")] mapped: impl FnOnce(&mut Pci, &Config, &mut String) -> Result<()>,
) -> Result<()> {
    let wake = cmd != "IGPU PROBE";
    let mapping = !matches!(cmd, "IGPU PROBE" | "IGPU WAKE");
    let sig = core::arch::x86_64::__cpuid(1).eax;
    let _surface = if !wake || mapping { display(out) } else { None };
    let mut device = None;
    let mut _host_ggc = None;
    for h in boot::find_handles::<Pci>().unwrap_or_default() {
        // SAFETY: synchronous BSP access while the EFI handle remains live.
        let Ok(mut p) =
            (unsafe { boot::open_protocol::<Pci>(params(h), OpenProtocolAttributes::GetProtocol) })
        else {
            continue;
        };
        match p.location() {
            Some([0, 0, 2, 0]) if p.config(0)? == TGL => {
                if device.is_some() {
                    return Err("duplicate");
                }
                device = Some(p);
            }
            Some([0, 0, 0, 0])
                if (!wake || mapping) && sig == 0x806c1 && p.config(0)? & 0xffff == 0x8086 =>
            {
                if let Ok(ggc) = p.config(0x50) {
                    _host_ggc = Some(ggc & 65535);
                    writeln!(out, "IGPU SA ggc={:04x}", ggc & 65535).unwrap();
                }
            }
            _ => {}
        }
    }
    let mut d = device.ok_or("not-tgl")?;
    if sig != 0x806c1 {
        return Err("cpu");
    }
    let id = d.config(0)?;
    let class = d.config(8)?;
    let command = d.config(4)?;
    let bar = u64::from(d.config(0x10)?) | (u64::from(d.config(0x14)?) << 32);
    let aperture = u64::from(d.config(0x18)?) | (u64::from(d.config(0x1c)?) << 32);
    writeln!(out,"IGPU PCI id={id:08x} revclass={class:08x} cmd={command:08x} bar={bar:x} aperture={aperture:x}").unwrap();
    let pm = d.power(command)?;
    let (base, size) = d.resource(0)?;
    if !wake {
        let ggc = d.config(0x50)? & 65535;
        let ggms = (ggc >> 6) & 3;
        let ggtt_mib = if ggms > 0 { 1u32 << ggms } else { 0 };
        let iommu = uefi::guid!("4e939de9-d948-4b0f-88ed-e6e1ce517c1e");
        let count =
            boot::locate_handle_buffer(boot::SearchType::ByProtocol(&iommu)).map_or(0, |h| h.len());
        writeln!(
            out,
            "IGPU GGC mirror={ggc:04x} ggtt_mib={ggtt_mib} iommu_handles={count}"
        )
        .unwrap();
        if let Ok((b, n)) = d.resource(2) {
            writeln!(out, "IGPU GMADR base={b:x} bytes={n}").unwrap();
        }
    }
    writeln!(out, "IGPU BAR base={base:x} bytes={size} pm={pm:08x}").unwrap();
    let cfg = Config {
        id,
        class,
        command,
        pm,
        bar,
        base,
        size,
    };
    let mut s = Snapshot::default();
    #[cfg(feature = "native-ring")]
    if mapping {
        cfg.validate()?;
        if class != 0x03000001
            || command & 7 != 7
            || d.config(0x50)? & 65535 != 0x02c1
            || _host_ggc != Some(0x02c1)
            || aperture & 15 != 12
            || aperture & !15 == 0
            || base != 0x603c000000
            || aperture != 0x400000000c
        {
            return Err("configuration-changed");
        }
        // The paired bench may have been started by firmware in an 800x600
        // console mode. Never apply the 1080p mapping to that smaller GOP.
        #[cfg(feature = "native-restart")]
        let _surface = if cmd == "IGPU SCAN"
            && _surface == Some((video::BASE, 800 * 600 * 4))
            && prior == 0
            && !power_off_only()
        {
            video::select_full_hd(out)?;
            display(out)
        } else {
            _surface
        };
        if _surface != Some(((aperture & !15) as usize, 8294400)) {
            return Err("configuration-changed");
        }
        return mapped(&mut d, &cfg, out);
    }
    let result = measure(&mut *d, &cfg, wake, &mut s);
    writeln!(
        out,
        "IGPU STATUS gt={:08x} render={:08x} core={:08x} attempted={}",
        s.before[0],
        s.before[1],
        s.core,
        u8::from(s.attempted)
    )
    .unwrap();
    if s.attempted {
        writeln!(
            out,
            "IGPU ACK gt={:08x} render={:08x} after_gt={:08x} after_render={:08x}",
            s.active[0], s.active[1], s.after[0], s.after[1]
        )
        .unwrap();
    }
    result?;
    if wake {
        out.push_str("IGPU RCS");
        for ((name, _), value) in SAMPLES.iter().zip(s.samples) {
            write!(out, " {name}={value:08x}").unwrap();
        }
        out.push('\n');
    }
    Ok(())
}

#[cfg(feature = "native-eu")]
pub fn tile_ready() -> bool {
    !finished() && STAGE.load(Ordering::Relaxed) == 8
}

#[cfg(feature = "native-head")]
pub(in crate::igpu) fn clock() -> u64 {
    // SAFETY: used only for elapsed ticks on the BSP on this x64 NUC.
    unsafe { crate::panel::timestamp() }
}

pub fn report(
    cmd: &str,
    data: Option<&[u8]>,
    #[cfg(feature = "native-session")] lab: &mut Lab,
) -> String {
    #[cfg(feature = "native-ring")]
    if finished() {
        return String::from("IGPU STOP power-off\n");
    }
    let ready = STAGE.swap(0, Ordering::Relaxed);
    #[cfg(feature = "native-session")]
    if ready == 9 {
        if data.is_some() {
            dma::stop_if_retained();
            return String::from("IGPU STOP session-input\n");
        }
        if let Err(e) = lab.select(cmd) {
            // A duplicate request cannot consume a submission number.
            STAGE.store(9, Ordering::Relaxed);
            return alloc::format!("IGPU STOP {e}\n");
        }
        let mut out = String::with_capacity(16384);
        match inspect(&mut out, "IGPU HEAD", None, lab) {
            Ok(()) => {
                STAGE.store(9, Ordering::Relaxed);
                out.push_str("IGPU OK head\n");
            }
            Err(e) => {
                dma::stop_if_retained();
                writeln!(out, "IGPU STOP {e}").unwrap();
            }
        }
        return out;
    }
    if cmd != "IGPU PROBE" && ready == 0 {
        return String::from("IGPU STOP probe-first\n");
    }
    #[cfg(feature = "native-surface")]
    let (name, next) = match super::ring::scan::next(ready, cmd) {
        Ok(v) => v,
        Err(e) => {
            dma::stop_if_retained();
            return alloc::format!("IGPU STOP {e}\n");
        }
    };
    #[cfg(not(feature = "native-surface"))]
    let (name, next) = match cmd {
        "IGPU PROBE" => ("probe", ready.max(1)),
        "IGPU WAKE" => ("wake", 1),
        #[cfg(feature = "native-ring")]
        "IGPU MAP" => ("map", (ready + 1).min(4)),
        #[cfg(feature = "native-ring")]
        "IGPU ALU" if ready == 4 => ("alu", 0),
        #[cfg(feature = "native-ring")]
        "IGPU ALU" => return String::from("IGPU STOP map-first\n"),
        _ => return String::from("IGPU STOP command\n"),
    };
    #[cfg(feature = "native-eu")]
    if matches!(cmd, "IGPU PROJECT" | "IGPU HEAD") != data.is_some() {
        dma::stop_if_retained();
        return String::from("IGPU STOP tile-request\n");
    }
    let mut out = String::with_capacity(3072);
    match inspect(
        &mut out,
        cmd,
        data,
        #[cfg(feature = "native-session")]
        lab,
    ) {
        Ok(()) => {
            #[cfg(feature = "native-session")]
            let next = if cmd == "IGPU HEAD" { 9 } else { next };
            STAGE.store(next, Ordering::Relaxed);
            writeln!(out, "IGPU OK {name}").unwrap();
        }
        Err(e) => {
            #[cfg(feature = "native-surface")]
            dma::stop_if_retained();
            writeln!(out, "IGPU STOP {e}").unwrap()
        }
    }
    out
}
