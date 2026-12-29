//! Clear the firmware splash once, before the launcher prints or waits for LAN.
use uefi::{
    boot::{self, OpenProtocolAttributes, OpenProtocolParams},
    proto::console::{
        gop::{BltOp, BltPixel, GraphicsOutput},
        text::Color,
    },
    system,
};

pub fn clear() {
    // Reset the text cursor as well. Text cells need not cover every pixel.
    system::with_stdout(|out| {
        let _ = out.set_color(Color::LightGray, Color::Black);
        let _ = out.clear();
    });
    // Serial-only systems and unavailable video outputs must still boot.
    for handle in boot::find_handles::<GraphicsOutput>().unwrap_or_default() {
        let params = OpenProtocolParams {
            handle,
            agent: boot::image_handle(),
            controller: None,
        };
        // SAFETY: synchronous on the BSP, before any child or network work.
        // Do not disconnect the firmware console, change mode or retain GOP.
        let Ok(mut gop) = (unsafe {
            boot::open_protocol::<GraphicsOutput>(params, OpenProtocolAttributes::GetProtocol)
        }) else {
            continue;
        };
        let dims = gop.current_mode_info().resolution();
        if dims.0 != 0 && dims.1 != 0 {
            let _ = gop.blt(BltOp::VideoFill {
                color: BltPixel::new(0, 0, 0),
                dest: (0, 0),
                dims,
            });
        }
    }
}
