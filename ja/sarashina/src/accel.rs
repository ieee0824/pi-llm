//! Pi Zero W only. A single CPU thread owns the decoder pair. The GPU
//! reads the current buffer and writes only the HAL's private output.
use crate::{
    matmul::{dot, fixed_row, Projector},
    sfm::{Decoder, Frame},
    usb, FRAMES, VOCAB,
};
use core::{
    fmt::Write,
    ptr::{addr_of_mut, read_volatile},
    slice,
};

extern "C" {
    fn hal_q_init() -> u32;
    fn hal_q_submit(
        codes: *const u8,
        scales: *const f32,
        x: *const f32,
        m: u32,
        k: u32,
        g: u32,
        n: u32,
        stride: u32,
    ) -> u32;
    fn hal_q_wait() -> u32;
    fn hal_q_start_us() -> u32;
    fn hal_q_min_us() -> u32;
    fn hal_q_max_us() -> u32;
    fn hal_q_status() -> u32;
    fn hal_q_fault() -> u32;
    fn hal_q_v3d() -> u32;
    fn hal_q_output(elements: u32) -> *const f32;
}

// Counters are reset at each prediction. No interrupts or concurrent ARM
// thread. USB callbacks never read or update these measurements.
#[derive(Clone, Copy, Default)]
struct Stats {
    unpack: u64,
    embed: u64,
    cpu: u64,
    prep: u64,
    wait: u64,
    collect: u64,
    gpu_min: u64,
    gpu_max: u64,
    overlap_min: u64,
    overlap_max: u64,
    frames: u32,
    calls: u32,
    lookahead: u32,
}
static mut STATS: Stats = unsafe { core::mem::zeroed() };
static mut MODE: u8 = b'A';
static mut FAULT: u32 = 0;
static mut VERIFIED: bool = false;
fn update(f: impl FnOnce(&mut Stats)) {
    unsafe { f(&mut *addr_of_mut!(STATS)) }
}
pub fn failed() -> bool {
    unsafe { FAULT != 0 }
}
pub fn fast() -> bool {
    unsafe { matches!(MODE, b'D' | b'E' | b'F') }
}
pub fn wide() -> bool {
    unsafe { MODE == b'F' }
}
pub fn gpu() -> bool {
    unsafe { matches!(MODE, b'B' | b'C' | b'E') }
}
fn parallel() -> bool {
    unsafe { matches!(MODE, b'C' | b'E') }
}
pub fn begin(mode: u8) -> Result<(), &'static str> {
    unsafe {
        MODE = mode;
        FAULT = 0;
    }
    if gpu() && !unsafe { VERIFIED } {
        return Err("qpu-test-required");
    }
    Ok(())
}
pub fn clear() {
    update(|s| *s = Stats::default())
}
pub fn tick() -> u32 {
    unsafe { read_volatile(0x20003004 as *const u32) }
}
fn since(t: u32) -> u32 {
    tick().wrapping_sub(t)
}
pub fn cpu_time(t: u32) {
    let dt = since(t);
    update(|s| s.cpu += u64::from(dt))
}
pub fn decode(d: &mut Decoder, file: &[u8], f: &Frame, embedding: bool) {
    let t = tick();
    d.load(file, f);
    let dt = u64::from(since(t));
    update(|s| {
        s.unpack += dt;
        if embedding {
            s.embed += dt
        } else {
            s.frames += 1
        }
    })
}
pub fn report(out: &mut impl Write, num: usize) {
    let s = unsafe { STATS };
    let _=write!(out,"PROFILE {} {} frames={} unpack={} embed={} cpu={} prep={} wait={} collect={} gpu_lo={} gpu_hi={} overlap_lo={} overlap_hi={} calls={} ahead={} v3d={}\r\n",
        unsafe{MODE} as char,num,s.frames,s.unpack,s.embed,s.cpu,s.prep,s.wait,s.collect,
        s.gpu_min,s.gpu_max,s.overlap_min,s.overlap_max,s.calls,s.lookahead,unsafe{hal_q_v3d()});
}
fn fail(e: u32) {
    unsafe {
        FAULT = e;
        VERIFIED = false;
    }
}
pub fn diagnostic(out: &mut impl Write) {
    let _ = write!(
        out,
        "FAULT code={} status={:08x} v3d_error={:08x}\r\n",
        unsafe { FAULT },
        unsafe { hal_q_status() },
        unsafe { hal_q_fault() }
    );
}

#[repr(align(64))]
struct Scales([f32; 4096 * 1280 / 32]);

pub struct Pipeline {
    other: Decoder,
    scales: Scales,
    loaded: usize, // file offset of the prefetched frame, or zero
    swap: bool,
    last: bool,
}

fn submit(
    dec: &Decoder,
    scales: &mut Scales,
    f: &Frame,
    n: usize,
    x: &[f32],
    k: usize,
    rows: usize,
) -> u32 {
    assert!(rows <= f.m && f.col + f.k <= k && x.len() >= n * k);
    for i in 0..rows * f.stride() {
        scales.0[i] = dec.scale(i);
    }
    unsafe {
        hal_q_submit(
            dec.codes.as_ptr(),
            scales.0.as_ptr(),
            x[f.col..].as_ptr(),
            rows as u32,
            f.k as u32,
            f.group() as u32,
            n as u32,
            k as u32,
        )
    }
}

impl Pipeline {
    pub fn reset(&mut self, last: bool) {
        self.loaded = 0;
        self.swap = false;
        self.last = last;
    }
    // File order differs from execution order. FRAMES is generated in
    // execution order, including split gate/up/down and the output tiles.
    fn next(&self, f: &Frame) -> Option<&'static Frame> {
        if !parallel() {
            return None;
        }
        let pos = (f as *const Frame as usize)
            .checked_sub(FRAMES.as_ptr() as usize)
            .unwrap()
            / core::mem::size_of::<Frame>();
        assert!(core::ptr::eq(&FRAMES[pos], f));
        let limit = if self.last {
            FRAMES.len()
        } else {
            FRAMES.len() - VOCAB / 4096
        };
        FRAMES[pos + 1..limit].iter().find(|v| v.g != 0)
    }
    pub fn project(
        &mut self,
        first: &mut Decoder,
        file: &[u8],
        frames: &[Frame],
        n: usize,
        x: &[f32],
        y: &mut [f32],
    ) {
        let k = x.len() / n;
        let m = y.len() / n;
        y.fill(0.);
        for f in frames {
            if failed() || usb::cancelled() {
                return;
            }
            assert!(f.row + f.m <= m && f.col + f.k <= k);
            let next = self.next(f);
            let (current, spare) = if self.swap {
                (&mut self.other, &mut *first)
            } else {
                (&mut *first, &mut self.other)
            };
            if self.loaded == 0 {
                decode(current, file, f, false)
            } else {
                assert_eq!(self.loaded, f.pos);
            }
            self.loaded = 0;
            let prep = tick();
            let err = submit(current, &mut self.scales, f, n, x, k, f.m);
            if err != 0 {
                return fail(err);
            }
            let started = unsafe { hal_q_start_us() };
            let a = tick();
            if let Some(next) = next {
                // No access to the GPU's active decoder, scales or inputs.
                decode(spare, file, next, false);
                self.loaded = next.pos;
                self.swap = !self.swap;
            }
            let b = tick();
            let err = unsafe { hal_q_wait() };
            let c = tick();
            if err != 0 {
                return fail(err);
            }
            let lo = unsafe { hal_q_min_us() };
            let hi = unsafe { hal_q_max_us() };
            let ptr = unsafe { hal_q_output((n * f.m) as u32) };
            if ptr.is_null() {
                return fail(13);
            }
            let values = unsafe { slice::from_raw_parts(ptr, n * f.m) };
            for i in 0..n {
                let dest = &mut y[i * m + f.row..i * m + f.row + f.m];
                for (v, &z) in dest.iter_mut().zip(&values[i * f.m..(i + 1) * f.m]) {
                    *v += z;
                    if !v.is_finite() {
                        return fail(14);
                    }
                }
            }
            let collect = since(c);
            let overlap = |gpu: u32| {
                if next.is_some() {
                    u64::from(
                        gpu.min(b.wrapping_sub(started))
                            .saturating_sub(a.wrapping_sub(started)),
                    )
                } else {
                    0
                }
            };
            update(|s| {
                s.prep += u64::from(a.wrapping_sub(prep));
                s.wait += u64::from(c.wrapping_sub(b));
                s.collect += u64::from(collect);
                s.calls += 1;
                s.lookahead += next.is_some() as u32;
                s.gpu_min += u64::from(lo);
                s.gpu_max += u64::from(hi);
                s.overlap_min += overlap(lo);
                s.overlap_max += overlap(hi);
            });
            crate::service();
        }
    }
}

pub fn audit(p: &mut Projector, file: &[u8], out: &mut impl Write) -> Result<(), &'static str> {
    begin(b'D')?;
    for (i, f) in FRAMES.iter().enumerate() {
        if usb::cancelled() {
            return Err("dropped");
        }
        if !p.dec.audit(file, f) {
            return Err("tile-crc");
        }
        if i % 16 == 15 || i + 1 == FRAMES.len() {
            let _ = write!(out, "AUDIT {} {}\r\n", i + 1, FRAMES.len());
        }
    }
    Ok(())
}

// Deterministic x, including multiple batches, separate horizontal tiles
// and truncated final groups. Validate every lane against the CPU integer dot.
pub fn check(p: &mut Projector, file: &[u8], out: &mut impl Write) -> Result<(), &'static str> {
    begin(b'A')?;
    unsafe { VERIFIED = false }
    let e = unsafe { hal_q_init() };
    if e != 0 {
        fail(e);
        diagnostic(out);
        return Err("qpu-init");
    }
    let mut x = [0f32; 3 * 4480];
    for (i, z) in x.iter_mut().enumerate() {
        *z = ((i * 17 + i / 7 + 3) % 113) as f32 * (1. / 64.) - 0.875;
    }
    let mut fixed = [0i32; 4480];
    let mut cases = 0;
    let mut checked = 0;
    let mut worst = 0f32;
    // Re-use the same code buffer across projections. The initial Pi
    // failure was on the 26 -> 28 transition. Then check a full, unseen
    // output tile on a fresh input, including all 4096 rows.
    let regular = (crate::EMB_FRAMES..FRAMES.len()).filter(|&index| {
        let f = &FRAMES[index];
        f.g != 0
            && !FRAMES[crate::EMB_FRAMES..index]
                .iter()
                .any(|a| (a.k, a.g, a.col) == (f.k, f.g, f.col))
    });
    for index in regular.chain([26, 28, 26, 28, 338]) {
        let f = &FRAMES[index];
        if index == 338 {
            for (i, z) in x.iter_mut().enumerate() {
                *z = ((i * 43 + i / 11 + 41) % 127) as f32 * (1. / 64.) - 0.9375;
            }
        }
        if usb::cancelled() {
            return Err("dropped");
        }
        let rows = if index == 338 { f.m } else { f.m.min(384) };
        let n = if cases >= 23 {
            if index == 28 {
                1
            } else {
                3
            }
        } else if cases % 2 == 0 {
            3
        } else {
            1
        };
        let width = if f.col > 0 { 4480 } else { f.k };
        p.dec.load(file, f);
        let e = submit(&p.dec, &mut p.pipe.scales, f, n, &x, width, rows);
        if e != 0 {
            fail(e);
            diagnostic(out);
            return Err("qpu-submit");
        }
        let e = unsafe { hal_q_wait() };
        if e != 0 {
            fail(e);
            diagnostic(out);
            return Err("qpu-wait");
        }
        let ptr = unsafe { hal_q_output((rows * n) as u32) };
        if ptr.is_null() {
            return Err("qpu-output");
        }
        let z = unsafe { slice::from_raw_parts(ptr, rows * n) };
        for i in 0..n {
            let inv = fixed_row(&x[i * width..(i + 1) * width], &mut fixed);
            for row in 0..rows {
                if row % 32 == 0 {
                    crate::service()
                }
                let mut sum = 0.;
                for (j, block) in p.dec.codes[row * f.k..(row + 1) * f.k]
                    .chunks(f.group())
                    .enumerate()
                {
                    let start = f.col + j * f.group();
                    sum += dot(block, &fixed[start..start + block.len()]) as f32
                        * p.dec.scale(row * f.stride() + j);
                }
                let reference = sum * inv;
                let v = z[i * rows + row];
                let err = (reference - v).abs() / (1. + reference.abs());
                if !err.is_finite() || err > 0.001 {
                    let _ = write!(
                        out,
                        "MISMATCH frame={index} batch={i} row={row} cpu={:08x} qpu={:08x}\r\n",
                        reference.to_bits(),
                        v.to_bits()
                    );
                    fail(15);
                    return Err("qpu-mismatch");
                }
                worst = worst.max(err);
                checked += 1;
            }
        }
        cases += 1;
        let _ = write!(
            out,
            "CHECK frame={index} n={n} m={rows} k={} g={} gpu_us={}\r\n",
            f.k,
            f.group(),
            unsafe { hal_q_max_us() }
        );
    }
    assert_eq!((cases, checked), (28, 33408));
    unsafe { VERIFIED = true }
    let _ = write!(
        out,
        "PASS cases={cases} values={checked} max_norm_e9={} v3d={}\r\n",
        (worst * 1e9) as u32,
        unsafe { hal_q_v3d() }
    );
    Ok(())
}
