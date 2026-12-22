//! A single, synchronous measurement command. Check the full decoded
//! tile after the timer has stopped, including both scale byte planes.
use super::*;

static mut VARIANT: u8 = 0;
pub(super) fn current() -> u8 {
    unsafe { VARIANT }
}
fn select(v: u8) {
    unsafe { VARIANT = v }
}

fn audit_all(p: &mut Projector, file: &[u8], out: &mut impl Write) -> Result<(), &'static str> {
    for method in 0..=3 {
        select(method);
        let mut wide = 0;
        for (i, f) in FRAMES.iter().enumerate() {
            if usb::cancelled() {
                return Err("dropped");
            }
            let valid = p.dec.audit(file, f);
            let pitched = f.g != 0 && f.k == 4096;
            if !valid || (pitched && !p.dec.audit_pitched(file, f)) {
                let _ = write!(out, "MISMATCH frame={i} method={method}\r\n");
                return Err("tile-crc");
            }
            wide += pitched as usize;
            if i % 32 == 31 || i == FRAMES.len() - 1 {
                let _ = write!(
                    out,
                    "RANS-AUDIT method={method} frames={} wide={wide}\r\n",
                    i + 1
                );
            }
        }
        if wide != 24 {
            return Err("rans-coverage");
        }
    }
    let _ = write!(out, "PASS methods=4 frames={} wide=24\r\n", FRAMES.len());
    Ok(())
}

fn measure(
    p: &mut Projector,
    file: &[u8],
    candidate: u8,
    out: &mut impl Write,
) -> Result<(), &'static str> {
    let verify = [0, candidate];
    let methods: &[u8] = if candidate == 0 {
        &[0, 1, 2, 3]
    } else {
        &verify
    };
    let frames: &[usize] = if candidate == 0 {
        &[0, 26, 27, 31, 35, 46, 143, 338]
    } else {
        &[1, 14, 38, 40, 43, 48, 107, 155, 211, 215, 311, 320]
    };
    let mut total = 0;
    for (offset, &frame) in frames.iter().enumerate() {
        let f = &FRAMES[frame];
        if f.g == 0 {
            return Err("raw-frame");
        }
        for it in 0..5 {
            for i in 0..methods.len() {
                if usb::cancelled() {
                    return Err("dropped");
                }
                let method = methods[(i + it + offset) % methods.len()];
                select(method);
                let start = tick();
                if f.k == 4096 {
                    p.dec.load_pitched(file, f)
                } else {
                    p.dec.load(file, f)
                }
                let elapsed = since(start);
                if !p.dec.inspect(f) {
                    let _ = write!(out, "MISMATCH frame={frame} method={method}\r\n");
                    return Err("tile-crc");
                }
                total += 1;
                let _=write!(out,"RANS frame={frame} repeat={} method={method} m={} k={} g={} symbols={} unpack_us={elapsed}\r\n",
                    it+1,f.m,f.k,f.group(),f.m*(f.k+2*f.stride()));
                crate::service();
            }
        }
    }
    let _ = write!(out, "PASS cases={total} candidate={candidate}\r\n");
    Ok(())
}

pub fn run(
    p: &mut Projector,
    file: &[u8],
    param: &[u8],
    out: &mut impl Write,
) -> Result<(), &'static str> {
    if crate::MODEL_CRC != 0x96b9_bf49 {
        return Err("rans-model");
    }
    begin(b'D')?;
    let result = match param {
        b"audit" => audit_all(p, file, out),
        [n @ b'0'..=b'3'] => measure(p, file, *n - b'0', out),
        _ => Err("rans-method"),
    };
    select(0);
    result
}
