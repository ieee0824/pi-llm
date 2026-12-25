//! Small disjoint, synthetic layout study for the physical board. Only
//! built for a measurement run. Never change the actual model or output.
use super::{Matrix, COUNTS};

const LANES: [usize; 6] = [1, 2, 3, 4, 6, 12];
#[repr(align(64))]
struct Buffer([u8; 768 * 4864 * 5 / 8]);
#[link_section = ".sara_work"]
static mut TEMP: Buffer = Buffer([0; 768 * 4864 * 5 / 8]);
pub(crate) static mut PROBE: [[[u64; 8]; 6]; 2] = [[[0; 8]; 6]; 2];

extern "C" {
    fn hal_q_scan(width: u32);
}
pub(super) fn measure(
    emb: Matrix<'_>,
    down: Matrix<'_>,
    x: &[f32],
    out: &mut [f32],
) -> Result<(), &'static str> {
    let mut y = [0f32; 3840];
    for (idx, m) in [emb, down].into_iter().enumerate() {
        let buf = unsafe { &mut (*core::ptr::addr_of_mut!(TEMP)).0 };
        let k = m.cols;
        let input = &x[..k];
        m.gpu(input, 1, &mut y, m.rows, false, || {})
            .map_err(|_| "reference")?;
        for (j, width) in LANES.into_iter().enumerate() {
            let mut pos = 0;
            let span = if cfg!(feature = "qwen-bank") { 4 } else { 1 };
            for first in (0..m.rows).step_by(16 * width * span) {
                crate::service();
                for group in 0..k / 32 {
                    for part in 0..span {
                        for plane in 0..5 {
                            for v in 0..width {
                                let r = first + (part * width + v) * 16;
                                let off =
                                    (r / 64 * (k / 32) + group) * 1280 + plane * 256 + r % 64 * 4;
                                buf[pos..pos + 64].copy_from_slice(&m.codes[off..off + 64]);
                                pos += 64;
                            }
                        }
                    }
                }
            }
            assert!(pos == m.codes.len());
            let mut b = &buf[..pos];
            let scan = Matrix::read(&mut b, m.rows, k);
            let mut row = [0u64; 8];
            for n in 0..5 {
                crate::service();
                if super::usb::cancelled() {
                    return Err("dropped");
                }
                unsafe {
                    COUNTS = [0; 26];
                    hal_q_scan(width as u32)
                };
                let done = scan.gpu(input, 1, out, m.rows, false, || {});
                unsafe { hal_q_scan(0) };
                done.map_err(|_| "scan-submit")?;
                if !out[..m.rows].iter().zip(y.iter()).all(|(a, b)| {
                    if cfg!(feature = "qwen-bank") {
                        (a - b).abs() < 0.0002 * (1. + b.abs())
                    } else {
                        a.to_bits() == b.to_bits()
                    }
                }) {
                    return Err("scan-bits");
                }
                let times = unsafe { COUNTS };
                row[n] = times[1];
                row[5] += times[3];
                row[6] += times[17];
                row[7] += times[22];
            }
            unsafe { PROBE[idx][j] = row };
        }
    }
    Ok(())
}
