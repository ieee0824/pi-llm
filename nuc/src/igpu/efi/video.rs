//! On the verified NUC, restore the previously tested GOP mode if advertised.
//! Only before the first map. Never retain framebuffer pointers across SetMode.
use super::*;
use uefi::proto::console::gop::ModeInfo;

pub(super) const BASE: usize = 0x4000000000;

fn linear(info: &ModeInfo, size: (usize, usize)) -> bool {
    info.resolution() == size
        && info.stride() == size.0
        && matches!(info.pixel_format(), PixelFormat::Bgr | PixelFormat::Rgb)
}

pub(super) fn select_full_hd(out: &mut String) -> Result<()> {
    // inspect() already checked one non-BLT surface, the PCI identity,
    // aperture and host bridge. Check the source again on the selected GOP.
    for handle in boot::find_handles::<GraphicsOutput>().map_err(|_| "gop-handles")? {
        // SAFETY: synchronous BSP before any DMA. No protocol disconnection.
        // All framebuffer borrows end before SetMode invalidates the buffer.
        let mut gop = unsafe {
            boot::open_protocol::<GraphicsOutput>(
                params(handle),
                OpenProtocolAttributes::GetProtocol,
            )
        }
        .map_err(|_| "gop-open")?;
        if !linear(&gop.current_mode_info(), (800, 600)) {
            continue;
        }
        {
            let mut fb = gop.frame_buffer();
            if fb.size() != 800 * 600 * 4 || fb.as_mut_ptr() as usize != BASE {
                return Err("gop-source");
            }
        }
        let mode = gop
            .modes()
            .find(|m| linear(m.info(), (1920, 1080)))
            .ok_or("gop-no-1080p")?;
        gop.set_mode(&mode).map_err(|_| "gop-set-mode")?;
        if !linear(&gop.current_mode_info(), (1920, 1080)) {
            return Err("gop-readback");
        }
        out.push_str("IGPU MODE from=800x600 to=1920x1080\n");
        return Ok(());
    }
    Err("gop-source")
}
