//! Native-ring firmware boundary. All DMA pages come from the GPU's own
//! PCI_IO protocol, including the IOMMU mapping. No identity-map fallback.
use super::*;
use crate::igpu::ring::{self, Buffer, Bus, Image, Trial, BYTES, PAGE};
use core::sync::atomic::{fence, AtomicBool};

#[cfg(feature = "native-generate")]
mod generate;
#[cfg(feature = "native-head")]
mod projection;
#[cfg(feature = "native-generate")]
pub(crate) use generate::Four;
#[cfg(feature = "native-surface")]
mod surface;
#[cfg(feature = "native-session")]
#[derive(Default)]
pub struct Lab {
    previous: ring::Idle,
    #[cfg(feature = "native-generate")]
    four: Option<Four>,
    saved: Option<projection::Session>,
    controls: [u64; ring::Idle::LIMIT as usize],
    initial: Option<(usize, ring::scan::Plan)>,
    limit: u32,
    #[cfg(feature = "native-stream")]
    policy: ring::head::weights::Policy,
    #[cfg(feature = "native-share")]
    sharing: ring::head::share::Mode,
    #[cfg(feature = "native-stream")]
    cache: ring::head::weights::Cache,
    #[cfg(feature = "native-rated")]
    level: ring::rated::Level,
    #[cfg(feature = "native-rated")]
    state: Option<ring::rated::State>,
}

#[cfg(feature = "native-session")]
impl Lab {
    pub fn count(&self) -> u8 {
        self.previous.count()
    }
    pub const MAX: u8 = ring::Idle::LIMIT;

    #[cfg(feature = "native-restart")]
    pub fn restart_ready(&self) -> bool {
        let saved = self.saved.is_some();
        #[cfg(feature = "native-generate")]
        let saved = saved || self.four.as_ref().is_some_and(|v| v.idle());
        crate::restart::idle(
            self.count(),
            Self::MAX,
            super::STAGE.load(Ordering::Relaxed),
            surface::reservations(),
            saved,
            self.initial.is_some(),
            finished(),
        )
    }

    pub(super) fn select(&mut self, cmd: &str) -> Result<()> {
        self.limit = self.previous.request(cmd)?;
        #[cfg(feature = "native-stream")]
        {
            self.policy = cmd
                .rsplit_once(' ')
                .and_then(|(_, s)| ring::head::weights::Policy::named(s))
                .unwrap_or_default();
            #[cfg(feature = "native-rated")]
            {
                #[cfg(feature = "native-share")]
                {
                    self.sharing = cmd
                        .rsplit_once(' ')
                        .and_then(|(_, s)| ring::head::share::Mode::named(s))
                        .unwrap_or_default();
                }
                self.level = ring::rated::Level::Stock;
                if let Some((level, policy)) = cmd
                    .rsplit_once(' ')
                    .and_then(|(_, s)| ring::rated::Level::select(s))
                {
                    if self.state.and_then(|s| s.intended(level)).is_none() {
                        return Err("session-rate");
                    }
                    self.level = level;
                    self.policy = policy;
                }
            }
            if !self.cache.supports(self.policy) {
                return Err("session-cache");
            }
            if self.policy.large() && !self.saved.as_ref().is_some_and(|s| s.can_promote()) {
                return Err("session-pages");
            }
        }
        Ok(())
    }
    fn validate_start(&mut self, plan: &ring::scan::Plan, hw: &mut Pci, data: bool) -> Result<()> {
        let pair = (hw as *mut Pci as usize, *plan);
        if self.count() == 0 {
            if !data || self.saved.is_some() || self.initial.is_some() {
                return Err("session-first");
            }
            self.initial = Some(pair);
            self.limit = 336;
            #[cfg(feature = "native-generate")]
            {
                self.sharing =
                    ring::head::share::Mode::named("ratedouterx").ok_or("four-program")?;
            }
        } else if data
            || self.saved.is_none()
            || self.initial != Some(pair)
            || self.count() >= Self::MAX
        {
            return Err("session-ownership");
        }
        Ok(())
    }
    fn check_control(&self, dma: u64) -> Result<()> {
        if self.controls[..usize::from(self.count())]
            .iter()
            .any(|&old| old.abs_diff(dma) < BYTES as u64)
        {
            return Err("session-control-overlap");
        }
        Ok(())
    }
}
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
    #[cfg(feature = "native-rated")]
    fn issue_rate(&mut self, request: ring::rated::Request) -> Result<()> {
        let mut data = request.word();
        // SAFETY: one prevalidated TGL request or its exact saved value.
        // No caller-controlled register address or frequency.
        let status = unsafe {
            (self.write)(
                self,
                DWORD,
                0,
                ring::rated::REQUEST,
                1,
                ptr::addr_of_mut!(data).cast(),
            )
        };
        if status == Status::SUCCESS {
            Ok(())
        } else {
            Err("rate-write")
        }
    }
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
    previous: ring::Idle,
    action: impl FnOnce(&mut Pci) -> Result<()>,
) -> Result<()> {
    let mut s = Snapshot::default();
    #[cfg(feature = "native-session")]
    let mut before_ccid = u32::MAX;
    let result = {
        // SAFETY: invoked only from the synchronous BSP at TPL_APPLICATION.
        // Only fixed PCI MMIO, short delays and volatile checks until drop.
        let _priority = unsafe { boot::raise_tpl(boot::Tpl::NOTIFY) };
        while_awake(hw, cfg, true, &mut s, |p, state| {
            #[cfg(feature = "native-session")]
            if previous.count() > 0 {
                before_ccid = p.reg(0x2180)?;
            }
            previous.snapshot(state)?;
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
    #[cfg(feature = "native-session")]
    if previous.count() > 0 {
        let v = s.samples;
        writeln!(out, "IGPU PRIOR tail={:08x} head={:08x} start={:08x} ctl={:08x} hws={:08x} mi={:08x} status={:08x} high={:08x} mode={:08x} csb={:08x} head2={:08x} ccid={before_ccid:08x}",v[2],v[3],v[4],v[5],v[6],v[7],v[8],v[9],v[10],v[11],v[14]).unwrap();
    }
    result
}

pub(super) fn trial(
    hw: &mut Pci,
    cfg: &Config,
    out: &mut String,
    cmd: &str,
    _data: Option<&[u8]>,
    #[cfg(feature = "native-session")] lab: &mut Lab,
) -> Result<()> {
    #[cfg(feature = "native-session")]
    let previous = lab.previous;
    #[cfg(not(feature = "native-session"))]
    let previous = ring::Idle::default();
    let execute = matches!(
        cmd,
        "IGPU ALU" | "IGPU DOT" | "IGPU SIMD" | "IGPU PROJECT" | "IGPU HEAD"
    );
    let strip = matches!(
        cmd,
        "IGPU STRIP" | "IGPU DOT" | "IGPU SIMD" | "IGPU PROJECT" | "IGPU HEAD"
    );
    #[cfg(feature = "native-surface")]
    let report = surface::survey(hw, cfg, out, previous)?;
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
        let observed = critical(hw, cfg, out, previous, |hw| {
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
    #[cfg(feature = "native-session")]
    let resume = lab.previous.count() != 0;
    #[cfg(all(feature = "native-head", not(feature = "native-session")))]
    let resume = false;
    #[cfg(feature = "native-session")]
    if cmd == "IGPU HEAD" {
        lab.validate_start(plan, hw, _data.is_some())?;
    }
    #[cfg(feature = "native-head")]
    let mut projection = if resume {
        #[cfg(feature = "native-session")]
        {
            let p = lab.saved.take().ok_or("session-missing")?;
            out.push_str(&p.baseline);
            Some(p)
        }
        #[cfg(not(feature = "native-session"))]
        unreachable!()
    } else if cmd == "IGPU HEAD" {
        Some(projection::Session::prepare(
            _data.ok_or("no-projection")?,
            out,
        )?)
    } else {
        None
    };
    let mem = Common::allocate(hw)?;
    let mut r = Trial {
        previous,
        ..Trial::default()
    };
    #[cfg(feature = "native-session")]
    let mut expected_tail = 0;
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
            #[cfg(feature = "native-session")]
            lab.check_control(mem.device)?;
            #[cfg(feature = "native-session")]
            im.session_limit(lab.limit)?;
            #[cfg(feature = "native-stream")]
            {
                im.policy = lab.policy;
                #[cfg(feature = "native-share")]
                {
                    im.sharing = lab.sharing;
                }
                #[cfg(feature = "native-rated")]
                {
                    r.rate.level = lab.level;
                    r.rate.previous = lab.state;
                }
            }
            session.bind(hw, &mem, &mut im, out)?;
            #[cfg(feature = "native-session")]
            {
                expected_tail = im.tail;
            }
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
            return surface::run(
                hw,
                cfg,
                out,
                &mem,
                &image,
                execute,
                &mut r,
                #[cfg(feature = "native-generate")]
                None,
            );
        }
        critical(hw, cfg, out, previous, |hw| {
            ring::run(hw, &mem, &image, execute, &mut r)
        })
    })();
    #[cfg(feature = "native-rated")]
    if let Some(state) = r.rate.initial {
        let x = r.rate;
        if result.is_err() {
            let [cap, info, request, control] = r.rps;
            writeln!(out,"IGPU BEFORE cap={cap:08x} info={info:08x} request={request:08x} control={control:08x}").unwrap();
        }
        writeln!(
            out,
            "IGPU RATE name={} guc={:08x} target={:08x} applied={:08x} restored={:08x}",
            x.level.name(),
            state.controller,
            x.target.unwrap_or(u32::MAX),
            x.applied.unwrap_or(u32::MAX),
            x.restored.unwrap_or(u32::MAX)
        )
        .unwrap();
        if x.level != ring::rated::Level::Stock && x.restored != Some(state.request) {
            park();
        }
    }
    let continuing = cfg!(feature = "native-session") && cmd == "IGPU HEAD";
    if (r.submitted && !continuing) || r.pinned {
        park();
    }
    let hold = strip && r.touched;
    #[cfg(feature = "native-surface")]
    if hold {
        surface::reserve();
        writeln!(
            out,
            "IGPU RESERVED pages={} until=poweroff",
            surface::reservations() as usize * ring::PAGES
        )
        .unwrap();
    }
    #[cfg(feature = "native-session")]
    let control = mem.device;
    #[cfg(feature = "native-generate")]
    let mut reusable = None;
    let release = if r.pinned || hold {
        #[cfg(feature = "native-generate")]
        if continuing && hold && !r.pinned {
            reusable = Some(mem);
        }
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
    if let Some(session) = &mut projection {
        session.finish(hw, out, &r, hold || resume)?;
    }
    release?;
    result?;
    #[cfg(feature = "native-session")]
    if let Some(session) = projection {
        let receipt = ring::Idle::completed(&r, expected_tail)?;
        let id = receipt.count();
        if !hold || finished() || surface::reservations() != 3 + id {
            return Err("session-reservation");
        }
        #[cfg(feature = "native-stream")]
        {
            lab.cache = r.cache;
            #[cfg(feature = "native-rated")]
            {
                lab.state = r.rate.initial;
            }
        }
        lab.previous = receipt;
        lab.controls[usize::from(id) - 1] = control;
        #[cfg(not(feature = "native-generate"))]
        {
            lab.saved = Some(session);
        }
        #[cfg(feature = "native-generate")]
        {
            lab.four = Some(Four::new(
                lab,
                session,
                reusable.ok_or("four-mapping")?,
                expected_tail,
            )?);
        }
        writeln!(
            out,
            "IGPU SESSION id={id} limit={} reused={} max={} els_hi={:08x}",
            lab.limit,
            u8::from(resume),
            ring::Idle::LIMIT,
            r.status_hi
        )
        .unwrap();
    }
    Ok(())
}
