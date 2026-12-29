//! Opt-in, one boot only. The original pixels and PTEs stay on this NUC.
//! Scanout may retain translations even after CPU readback has succeeded.
//! Keep all CommonBuffers ever bound in this strip allocated until power-off.
use super::*;
use crate::igpu::ring::{scan, STRIP};
use alloc::vec;
use uefi::proto::console::gop::FrameBuffer;

static HELD: AtomicU8 = AtomicU8::new(0);
pub(super) fn reservations() -> u8 {
    HELD.load(Ordering::Relaxed)
}
pub(super) fn reserve() {
    HELD.fetch_add(1, Ordering::Relaxed);
}

pub(super) fn survey(
    hw: &mut Pci,
    cfg: &Config,
    out: &mut String,
    previous: ring::Idle,
) -> Result<scan::Report> {
    let stolen = hw
        .config(0xc0)
        .ok()
        .zip(hw.config(0xc4).ok())
        .map(|(l, h)| ((u64::from(h) << 32) | u64::from(l)) & !0xf_ffff);
    let mut report = scan::Report::default();
    critical(hw, cfg, out, previous, |hw| {
        scan::inspect(hw, stolen, &mut report, previous)
    })?;
    for (i, stats) in report
        .windows
        .iter()
        .chain(core::iter::once(&report.strip))
        .enumerate()
    {
        writeln!(
            out,
            "IGPU RANGE index={i} zero={} present={} same={} sequential={}",
            stats.zero, stats.present, stats.same, stats.sequential
        )
        .unwrap();
    }
    writeln!(
        out,
        "IGPU CHOICE free={} linear={} stolen={}",
        u8::from(report.free.is_some()),
        u8::from(report.display.is_some()),
        u8::from(report.in_stolen)
    )
    .unwrap();
    Ok(report)
}

struct Alias<'a, 'b> {
    fb: &'a FrameBuffer<'b>,
    ram: &'a Common,
    cached: bool,
}
impl Alias<'_, '_> {
    // Every PTE and every command word is still checked on a hot launch.
    // The linear aperture is read-only. Sample both ends of every page
    // instead of issuing 98k uncached MMIO reads for each alias check.
    fn same_pixels(&self, words: &[u32]) -> bool {
        if self.cached {
            (0..ring::PAGES).all(|p| {
                [p * 1024, p * 1024 + 1023]
                    .into_iter()
                    .all(|i| self.pixel(i) == words[i])
            })
        } else {
            words.iter().enumerate().all(|(i, &w)| self.pixel(i) == w)
        }
    }
    fn pixel(&self, i: usize) -> u32 {
        assert!(i < BYTES / 4);
        // SAFETY: a 32-bit linear GOP mode, checked stride, size and
        // alignment. STRIP..STRIP+BYTES is entirely within the same GOP.
        unsafe { self.fb.read_value::<u32>(STRIP as usize + i * 4) }
    }
}
impl Buffer for Alias<'_, '_> {
    fn word(&self, i: usize) -> u32 {
        self.ram.word(i)
    }
    fn attached(&self, image: &Image) -> Result<()> {
        if image.window.addr() != STRIP {
            return Err("wrong-strip");
        }
        // Observe all pages through GMADR before a possible submission.
        // No writes to the original scanout backing store, even on error.
        if !self.same_pixels(&image.words) {
            return Err("aperture-mismatch");
        }
        Ok(())
    }
}

pub(super) fn run(
    hw: &mut Pci,
    cfg: &Config,
    out: &mut String,
    mem: &Common,
    image: &Image,
    execute: bool,
    r: &mut Trial,
    #[cfg(feature = "native-generate")] backup: Option<&mut [u32]>,
) -> Result<()> {
    #[cfg(feature = "native-session")]
    let prior = r.previous.count();
    #[cfg(not(feature = "native-session"))]
    let prior = 0;
    if reservations() > 3 + prior
        || (reservations() == 3 + prior) != execute
        || prior > 0 && (!execute || reservations() != 3 + prior)
    {
        return Err("surface-limit");
    }
    if image.window.addr() != STRIP {
        return Err("wrong-strip");
    }
    #[cfg(not(feature = "native-generate"))]
    let backup: Option<&mut [u32]> = None;
    let cached = backup.is_some();
    if cached && (!execute || prior != 1 || backup.as_deref().unwrap().len() != BYTES / 4) {
        return Err("pixel-cache");
    }
    let mut cold;
    let original = if let Some(saved) = backup {
        saved
    } else {
        cold = vec![0u32; BYTES / 4];
        &mut cold[..]
    };
    for h in boot::find_handles::<GraphicsOutput>().unwrap_or_default() {
        // SAFETY: the same single GOP was validated in inspect(). It is
        // held throughout this operation and no mode change is requested.
        let Ok(mut g) = (unsafe {
            boot::open_protocol::<GraphicsOutput>(params(h), OpenProtocolAttributes::GetProtocol)
        }) else {
            continue;
        };
        let info = g.current_mode_info();
        if !matches!(info.pixel_format(), PixelFormat::Bgr | PixelFormat::Rgb)
            || info.resolution() != (1920, 1080)
            || info.stride() != 1920
        {
            continue;
        }
        let mut fb = g.frame_buffer();
        if fb.size() != 8294400 || fb.as_mut_ptr() as usize != 0x4000000000 {
            continue;
        }
        let view = Alias {
            fb: &fb,
            ram: mem,
            cached,
        };
        let mut restored = false;
        let run = critical(hw, cfg, out, r.previous, |hw| {
            #[cfg(feature = "native-head")]
            if image.full {
                if !cached {
                    super::projection::calibrate(hw, r)?;
                }
                #[cfg(feature = "native-stream")]
                {
                    r.cache = ring::head::weights::Cache::sample(hw);
                    r.rps =
                        ring::head::weights::RPS.map(|reg| Bus::reg(hw, reg).unwrap_or(u32::MAX));
                    #[cfg(feature = "native-rated")]
                    {
                        let guc = Bus::reg(hw, ring::rated::GUC_STATUS).unwrap_or(u32::MAX);
                        r.rate.initial = Some(ring::rated::State::from_regs(r.rps, guc));
                        if r.rate.level != ring::rated::Level::Stock
                            && r.rate.initial != r.rate.previous
                        {
                            return Err("session-rate-changed");
                        }
                    }
                    if !r.cache.supports(image.policy) {
                        return Err("session-cache-changed");
                    }
                }
            }
            if !cached || !view.same_pixels(original) {
                for (i, v) in original.iter_mut().enumerate() {
                    *v = view.pixel(i);
                }
            }
            let trial = ring::run(hw, &view, image, execute, r);
            if !r.pinned {
                restored = view.same_pixels(original);
                // Any in-flight display fetch still directed to our reserved
                // pages should see the old pixels even if its TLB is stale.
                // Never overwrite potentially live command or context data.
                if r.touched {
                    // SAFETY: no live command and all PTEs restored. This
                    // memory belongs to this app until the machine is off.
                    unsafe {
                        ptr::copy_nonoverlapping(
                            original.as_ptr(),
                            mem.host.as_ptr(),
                            original.len(),
                        );
                    }
                    fence(Ordering::SeqCst);
                    hw.drain()?;
                }
            }
            trial?;
            if !restored {
                return Err("pixel-restore");
            }
            Ok(())
        });
        writeln!(
            out,
            "IGPU DISPLAY words={} restored={}",
            original.len(),
            u8::from(restored)
        )
        .unwrap();
        return run;
    }
    Err("gop-mode")
}
