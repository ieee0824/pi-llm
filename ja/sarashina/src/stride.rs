//! Opt-in direct-queue measurement, never used by normal inference.
//! Use the second decoder's code buffer to vary row starts. The original
//! decoded bytes and the reference result are retained for every trial.
use super::*;

const PADS: [usize; 9] = [0, 4, 16, 32, 64, 96, 128, 256, 512];
const WIDTH: usize = 4096;
const MAX_ROWS: usize = 1024;
const MAX_BATCH: usize = 7;

extern "C" {
    fn hal_q_count_start();
    fn hal_q_count_stop(counts: *mut u32) -> u32;
}

pub fn run(
    p: &mut Projector,
    file: &[u8],
    pad: usize,
    out: &mut impl Write,
) -> Result<(), &'static str> {
    if !PADS.contains(&pad) || crate::MODEL_CRC != 0x96b9_bf49 {
        return Err("stride-plan");
    }
    begin(b'E')?;
    let mut x = [0f32; MAX_BATCH * WIDTH];
    for (i, z) in x.iter_mut().enumerate() {
        *z = if pad == 0 {
            ((i * 17 + i / 7 + 3) % 113) as f32 * (1. / 64.) - 0.875
        } else {
            ((i * 41 + i / 13 + 11) % 227) as f32 * (1. / 128.) - 0.75
        };
    }
    let mut reference = [0u32; MAX_ROWS * MAX_BATCH];
    let mut trials = 0;
    let mut values = 0;
    let verify = [0, pad];
    let pads: &[usize] = if pad == 0 { &PADS } else { &verify };
    let blocks: &[(usize, usize)] = if pad == 0 {
        &[(35, 3), (47, 3), (155, 1), (311, 1)]
    } else {
        &[(71, 1), (71, 7), (131, 1), (131, 7), (215, 1), (215, 7)]
    };
    let m = if pad == 0 { 384 } else { MAX_ROWS };
    for &(idx, n) in blocks {
        let f = &FRAMES[idx];
        if f.k != WIDTH || f.m < m || f.col != 0 || f.g == 0 {
            return Err("stride-frame");
        }
        if !p.dec.audit(file, f) {
            return Err("tile-crc");
        }
        for j in 0..m * f.stride() {
            p.pipe.scales.0[j] = p.dec.scale(j);
        }
        let separate = &mut p.pipe.other.codes;
        for trial in 0..=5 * pads.len() {
            if usb::cancelled() {
                return Err("dropped");
            }
            // Trial zero is an independent baseline. Rotate the start
            // within each round to vary the order of the remaining jobs.
            let round = trial.saturating_sub(1) / pads.len();
            let offset = if trial == 0 {
                0
            } else {
                pads[(trial - 1 + round) % pads.len()]
            };
            let pitch = f.k + offset;
            if pitch * m > separate.len() {
                return Err("stride-length");
            }
            let start = tick();
            for row in 0..m {
                let at = row * pitch;
                separate[at..at + f.k].copy_from_slice(&p.dec.codes[row * f.k..(row + 1) * f.k]);
                if row % 32 == 0 {
                    crate::service()
                }
            }
            let pack = since(start);
            let mut counters = [0u32; 6];
            unsafe { hal_q_count_start() }
            let mut e = unsafe {
                hal_q_submit_pitched(
                    separate.as_ptr(),
                    p.pipe.scales.0.as_ptr(),
                    x.as_ptr(),
                    m as u32,
                    WIDTH as u32,
                    f.group() as u32,
                    n as u32,
                    WIDTH as u32,
                    pitch as u32,
                )
            };
            if e == 0 {
                e = unsafe { hal_q_wait() }
            }
            let available = unsafe { hal_q_count_stop(counters.as_mut_ptr()) };
            if e != 0 {
                fail(e);
                diagnostic(out);
                return Err("stride-qpu");
            }
            let ptr = unsafe { hal_q_output((m * n) as u32) };
            if ptr.is_null() {
                return Err("stride-output");
            }
            let result = unsafe { slice::from_raw_parts(ptr, m * n) };
            for (i, &got) in result.iter().enumerate() {
                if !got.is_finite() || (trial > 0 && reference[i] != got.to_bits()) {
                    let _=write!(out,"MISMATCH frame={idx} batch={n} pad={offset} pos={i} expected={:08x} got={:08x}\r\n",reference[i],got.to_bits());
                    fail(15);
                    return Err("stride-mismatch");
                }
                if trial == 0 {
                    reference[i] = got.to_bits()
                }
            }
            if trial == 0 {
                continue;
            }
            let [cycles, stall, quads, miss, l2hit, l2miss] = counters;
            let _=write!(out,"STRIDE frame={idx} m={m} n={n} k={WIDTH} g={} repeat={} pad={offset} pack_us={pack} lo_us={} gpu_us={} counted={available} cycles={cycles} stall={stall} quads={quads} miss={miss} l2hit={l2hit} l2miss={l2miss}\r\n",
                f.group(),round+1,unsafe{hal_q_min_us()},unsafe{hal_q_max_us()});
            trials += 1;
            values += m * n;
            crate::service();
        }
    }
    let _ = write!(
        out,
        "PASS cases={trials} values={values} pad={pad} v3d={}\r\n",
        unsafe { hal_q_v3d() }
    );
    Ok(())
}
