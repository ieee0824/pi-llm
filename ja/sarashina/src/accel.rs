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
    #[cfg(feature = "pitch")]
    fn hal_q_submit_pitched(
        codes: *const u8,
        scales: *const f32,
        x: *const f32,
        m: u32,
        k: u32,
        g: u32,
        n: u32,
        stride: u32,
        pitch: u32,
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
    #[cfg(feature = "attn-clock")]
    attention: u64,
    #[cfg(feature = "kv-probe")]
    kv: [u64; 6],
    #[cfg(feature = "kv-probe")]
    proj: [u64; 8],
    #[cfg(feature = "gate-clock")]
    gate: u64,
    #[cfg(feature = "gate-overlap")]
    gate_async: u64,
    #[cfg(feature = "gate-overlap")]
    gate_min: u64,
    #[cfg(feature = "gate-overlap")]
    gate_max: u64,
    #[cfg(feature = "gate-overlap")]
    gate_jobs: u32,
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
#[cfg(feature = "pitch")]
pub(crate) fn verified() -> bool {
    unsafe { VERIFIED }
}

pub const DIRECT_MODE: u8 = if cfg!(feature = "scale-pld") {
    b'Z'
} else if cfg!(feature = "scale-words") {
    b'Y'
} else if cfg!(feature = "quad-q4") {
    b'X'
} else if cfg!(feature = "tmu-ahead") {
    b'W'
} else if cfg!(feature = "kv-heads") {
    b'V'
} else if cfg!(feature = "gqa") {
    b'U'
} else if cfg!(feature = "workers-12") {
    b'S'
} else if cfg!(feature = "workers-10") {
    b'Q'
} else if cfg!(feature = "pair-q4") {
    b'P'
} else if cfg!(feature = "dual-lut") {
    b'O'
} else if cfg!(feature = "scale-lut") {
    b'N'
} else if cfg!(feature = "scale-ahead") {
    b'M'
} else if cfg!(feature = "row-index") {
    b'L'
} else if cfg!(feature = "dual-q4") {
    b'K'
} else {
    b'J'
};

pub fn fast() -> bool {
    unsafe {
        matches!(
            MODE,
            b'D' | b'E' | b'F' | b'G' | b'H' | b'I' | DIRECT_MODE | b'R'
        )
    }
}
pub fn wide() -> bool {
    unsafe { MODE == b'F' }
}
#[cfg(feature = "gate-split")]
pub(crate) fn is_direct() -> bool {
    unsafe { MODE == DIRECT_MODE }
}

pub fn gpu() -> bool {
    unsafe { matches!(MODE, b'B' | b'C' | b'E' | b'G' | b'H' | b'I' | DIRECT_MODE) }
}
fn parallel() -> bool {
    unsafe { matches!(MODE, b'C' | b'E' | b'G' | b'H' | b'I' | DIRECT_MODE) }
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
#[cfg(feature = "attn-clock")]
pub fn attention_time(t: u32) {
    let dt = since(t);
    update(|s| s.attention += u64::from(dt))
}
#[cfg(feature = "kv-probe")]
pub fn kv_time(us: &[u32; 8]) {
    update(|s| {
        for (total, &dt) in s.kv.iter_mut().zip(us) {
            *total += u64::from(dt);
        }
    })
}
// Inclusive wall time by projection. This is an alternative view of
// unpack/CPU or prep/wait/collect, never an extra serial cost.
#[cfg(feature = "kv-probe")]
pub fn linear_time(t: u32, f: &Frame) {
    let dt = since(t);
    let pos =
        (f as *const Frame as usize - FRAMES.as_ptr() as usize) / core::mem::size_of::<Frame>();
    assert!(core::ptr::eq(f, &FRAMES[pos]));
    let slot = if pos >= FRAMES.len() - VOCAB / 4096 {
        7
    } else {
        match (pos - crate::EMB_FRAMES) % 12 {
            1 => 0,
            2 => 1,
            3 => 2,
            4 => 3,
            6 => 4,
            8 => 5,
            10 => 6,
            _ => unreachable!(),
        }
    };
    update(|s| s.proj[slot] += u64::from(dt))
}
#[cfg(feature = "gate-clock")]
pub fn gate_time(t: u32) {
    let dt = since(t);
    update(|s| s.gate += u64::from(dt))
}
#[cfg(feature = "row-index")]
pub fn embed_time(t: u32) {
    let dt = u64::from(since(t));
    update(|s| {
        s.unpack += dt;
        s.embed += dt
    })
}
pub fn decode(d: &mut Decoder, file: &[u8], f: &Frame, embedding: bool) {
    let t = tick();
    #[cfg(feature = "direct")]
    let direct = !embedding && unsafe { MODE == DIRECT_MODE };
    #[cfg(all(feature = "pitch", not(feature = "direct")))]
    let direct = false;
    #[cfg(feature = "pitch")]
    if direct {
        #[cfg(feature = "direct")]
        crate::sfm::pack::load_scales(d, file, f);
    } else if !embedding
        && f.k == 4096
        && unsafe { matches!(MODE, b'G' | b'H' | b'I' | DIRECT_MODE) }
    {
        d.load_pitched(file, f)
    } else {
        d.load(file, f)
    }
    #[cfg(not(feature = "pitch"))]
    d.load(file, f);
    decode_time(t, embedding);
}

pub(crate) fn decode_time(t: u32, embedding: bool) {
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
    let _=write!(out,"PROFILE {} {} frames={} unpack={} embed={} cpu={} prep={} wait={} collect={} gpu_lo={} gpu_hi={} overlap_lo={} overlap_hi={} calls={} ahead={} v3d={}",
        unsafe{MODE} as char,num,s.frames,s.unpack,s.embed,s.cpu,s.prep,s.wait,s.collect,
        s.gpu_min,s.gpu_max,s.overlap_min,s.overlap_max,s.calls,s.lookahead,unsafe{hal_q_v3d()});
    #[cfg(feature = "attn-clock")]
    let _ = write!(out, " attention={}", s.attention);
    #[cfg(feature = "gate-clock")]
    let _ = write!(out, " gate={}", s.gate);
    #[cfg(feature = "kv-probe")]
    {
        let [put, zero, poll, qk, soft, pv] = s.kv;
        let [q, k, v, o, gate, up, down, head] = s.proj;
        let _ = write!(out," kv_put={put} kv_zero={zero} kv_poll={poll} kv_qk={qk} kv_soft={soft} kv_pv={pv} proj_q={q} proj_k={k} proj_v={v} proj_o={o} proj_gate={gate} proj_up={up} proj_down={down} proj_head={head}");
    }
    #[cfg(feature = "gate-overlap")]
    let _ = write!(
        out,
        " gate_async={} gate_lo={} gate_hi={} gate_jobs={}",
        s.gate_async, s.gate_min, s.gate_max, s.gate_jobs
    );
    let _ = out.write_str("\r\n");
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
    #[cfg(feature = "scale-cache")]
    cache: crate::sfm::cache::State,
    scales: Scales,
    #[cfg(feature = "scale-ahead")]
    spare_scales: Scales,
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
    #[cfg(feature = "pitch")]
    if dec.pitched {
        assert!(f.k == 4096 && rows <= 1280);
        return unsafe {
            hal_q_submit_pitched(
                dec.codes.as_ptr(),
                scales.0.as_ptr(),
                x[f.col..].as_ptr(),
                rows as u32,
                f.k as u32,
                f.group() as u32,
                n as u32,
                k as u32,
                crate::sfm::CODE_PITCH as u32,
            )
        };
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

// A single job may access the active scale array until hal_q_wait.
// In the early-conversion build the next array belongs exclusively
// to the CPU, including across the boundary of two projections.
#[inline(always)]
fn fetch(
    d: Option<&mut Decoder>,
    file: &[u8],
    f: &Frame,
    _dst: Option<&mut Scales>,
    _cached: bool,
) {
    #[cfg(feature = "scale-ahead")]
    if unsafe { MODE == DIRECT_MODE } {
        let start = tick();
        if !_cached {
            direct::prepare(file, f, _dst.unwrap());
        }
        let dt = u64::from(since(start));
        update(|s| {
            s.unpack += dt;
            s.frames += 1;
        });
        return;
    }
    decode(d.unwrap(), file, f, false)
}

impl Pipeline {
    pub fn reset(&mut self, last: bool) {
        // The CPU modes bypass project() and overwrite the first decoder.
        #[cfg(feature = "scale-banks")]
        if unsafe { MODE != DIRECT_MODE } {
            self.cache.invalidate();
        }
        self.loaded = 0;
        self.swap = false;
        self.last = last;
    }
    // File order differs from execution order. FRAMES is generated in
    // execution order, including split gate/up/down and the output tiles.
    fn next(last: bool, f: &Frame) -> Option<&'static Frame> {
        if !parallel() {
            return None;
        }
        let pos = (f as *const Frame as usize)
            .checked_sub(FRAMES.as_ptr() as usize)
            .unwrap()
            / core::mem::size_of::<Frame>();
        assert!(core::ptr::eq(&FRAMES[pos], f));
        let limit = if last {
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
        #[cfg(feature = "gate-overlap")] mut activation: Option<&mut [f32]>,
        #[cfg(feature = "input-reuse")] staged: &mut crate::matmul::InputTiles,
    ) {
        let k = x.len() / n;
        let m = y.len() / n;
        #[cfg(feature = "collect")]
        let assign = crate::collect::covered(frames, m, k);
        #[cfg(not(feature = "collect"))]
        let assign = false;
        if !assign {
            y.fill(0.);
        }
        #[cfg(feature = "scale-cache")]
        let (bank, mut peer) = self
            .cache
            .split(&mut self.other, unsafe { MODE == DIRECT_MODE });
        #[cfg(not(feature = "scale-cache"))]
        let mut peer = Some(&mut self.other);
        #[cfg(feature = "scale-cache")]
        let cached = |f: &Frame| crate::sfm::cache::read(bank, f);
        #[cfg(not(feature = "scale-cache"))]
        let cached = |_: &Frame| None::<&[f32]>;
        let available = |f: &Frame| {
            #[cfg(feature = "scale-banks")]
            if bank.is_some() && crate::sfm::cache::extra::slot(f).is_some() {
                return true;
            }
            cached(f).is_some()
        };
        for f in frames {
            if failed() || usb::cancelled() {
                return;
            }
            assert!(f.row + f.m <= m && f.col + f.k <= k);
            let next = Self::next(self.last, f);
            let (current, spare) = match peer.as_deref_mut() {
                Some(other) if self.swap => (other, Some(&mut *first)),
                Some(other) => (&mut *first, Some(other)),
                // A read-only scale bank owns the peer decoder. The
                // direct path only prepares the spare scale buffer.
                None => (&mut *first, None),
            };
            #[cfg(feature = "scale-ahead")]
            let (scales, next_scales) = if self.swap {
                (&mut self.spare_scales, Some(&mut self.scales))
            } else {
                (&mut self.scales, Some(&mut self.spare_scales))
            };
            #[cfg(not(feature = "scale-ahead"))]
            let (scales, next_scales) = (&mut self.scales, None);
            if self.loaded == 0 {
                fetch(Some(current), file, f, Some(scales), available(f))
            } else {
                assert_eq!(self.loaded, f.pos);
            }
            self.loaded = 0;
            let prep = tick();
            #[cfg(feature = "direct")]
            let err = if unsafe { MODE == DIRECT_MODE } {
                let kept = cached(f);
                #[cfg(feature = "scale-banks")]
                let kept =
                    kept.or_else(|| bank.and_then(|_| crate::sfm::cache::extra::read(current, f)));
                direct::launch(
                    file,
                    current,
                    scales,
                    f,
                    n,
                    x,
                    k,
                    kept,
                    #[cfg(feature = "input-reuse")]
                    staged.reuse(f),
                )
            } else {
                submit(current, scales, f, n, x, k, f.m)
            };
            #[cfg(not(feature = "direct"))]
            let err = submit(current, scales, f, n, x, k, f.m);
            if err != 0 {
                return fail(err);
            }
            let started = unsafe { hal_q_start_us() };
            let a = tick();
            if let Some(next) = next {
                // No access to the GPU's active decoder, scales or inputs.
                fetch(spare, file, next, next_scales, available(next));
                self.loaded = next.pos;
                self.swap = !self.swap;
            }
            let b = tick();
            // The activation belongs only to the first submitted up tile.
            // Keep its interval separate from the scale-prefetch interval.
            #[cfg(feature = "gate-overlap")]
            let waiting = if crate::net::activate_once(&mut activation) {
                tick()
            } else {
                b
            };
            #[cfg(not(feature = "gate-overlap"))]
            let waiting = b;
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
                let src = &values[i * f.m..(i + 1) * f.m];
                #[cfg(feature = "collect")]
                if !crate::collect::store(dest, src, assign && f.col == 0) {
                    return fail(14);
                }
                #[cfg(not(feature = "collect"))]
                for (v, &z) in dest.iter_mut().zip(src) {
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
                s.wait += u64::from(c.wrapping_sub(waiting));
                #[cfg(feature = "gate-overlap")]
                if waiting != b {
                    let duration = u64::from(waiting.wrapping_sub(b));
                    let covered = |end: u32| {
                        u64::from(
                            end.min(waiting.wrapping_sub(started))
                                .saturating_sub(b.wrapping_sub(started)),
                        )
                    };
                    s.gate += duration;
                    s.gate_async += duration;
                    s.gate_min += covered(lo);
                    s.gate_max += covered(hi);
                    s.gate_jobs += 1;
                }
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
    begin(b'R')?;
    #[cfg(feature = "verify-arm")]
    if !crate::sfm::check_crc_lines() {
        return Err("crc-lines");
    }
    #[cfg(feature = "scale-banks")]
    p.pipe.cache.invalidate();
    #[cfg(feature = "collect")]
    if !crate::collect::check() {
        return Err("collect");
    }
    #[cfg(feature = "scale-words")]
    if !crate::sfm::scales::check_words() {
        return Err("scale-words");
    }
    for (i, f) in FRAMES.iter().enumerate() {
        if usb::cancelled() {
            return Err("dropped");
        }
        if !p.dec.audit(file, f) {
            return Err("tile-crc");
        }
        #[cfg(feature = "scale-cache")]
        if !verified() && file.len() != crate::MODEL_LEN && i >= crate::EMB_FRAMES && f.g != 0 {
            // Exercise the bank on a machine without a physical QPU.
            // A later self-test repopulates and validates the live bank.
            direct::prepare(file, f, &mut p.pipe.scales);
            if let Some(stored) = crate::sfm::cache::save(&mut p.pipe.other, f, &p.pipe.scales.0) {
                if stored
                    .iter()
                    .enumerate()
                    .any(|(j, v)| v.to_bits() != p.dec.scale(j).to_bits())
                {
                    return Err("scale-cache");
                }
            }
        }
        #[cfg(feature = "pitch")]
        if f.k == 4096 && f.g != 0 && !p.dec.audit_pitched(file, f) {
            return Err("pitched-crc");
        }
        if i % 16 == 15 || i + 1 == FRAMES.len() {
            let _ = write!(out, "AUDIT {} {}\r\n", i + 1, FRAMES.len());
        }
    }
    #[cfg(feature = "scale-banks")]
    if file.len() != crate::MODEL_LEN {
        direct::prepare_extra(p, file)?;
    }
    Ok(())
}

// Deterministic x, including multiple batches, separate horizontal tiles
// and truncated final groups. Validate every lane against the CPU integer dot.
pub fn check(p: &mut Projector, file: &[u8], out: &mut impl Write) -> Result<(), &'static str> {
    begin(b'A')?;
    #[cfg(feature = "scale-cache")]
    p.pipe.cache.invalidate();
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
    #[cfg(feature = "pitch")]
    let mut pitched = (0usize, 0usize);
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
    // The set of (tile width, group width, column) combinations is a
    // property of the quantization plan. Only the frozen SD experiment
    // has exactly 23 regular cases. Keep the five transition probes.
    #[cfg(feature = "dev")]
    let regular_count = regular.clone().count();
    #[cfg(not(feature = "dev"))]
    let regular_count = 23;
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
        let n = if cases >= regular_count {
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
        let original_us = unsafe { hal_q_max_us() };
        #[cfg(feature = "pitch")]
        if f.k == 4096 {
            // Compare the exact GPU outputs for the original and padded
            // layout. Keep the reference outside the shared DMA buffer.
            let mut reference = [0u32; 3 * 384];
            if rows * n > reference.len() {
                return Err("pitch-size");
            }
            for (dst, v) in reference.iter_mut().zip(z) {
                *dst = v.to_bits()
            }
            begin(b'D')?;
            p.pipe.other.load_pitched(file, f);
            begin(b'A')?;
            let mut e = submit(&p.pipe.other, &mut p.pipe.scales, f, n, &x, width, rows);
            if e == 0 {
                e = unsafe { hal_q_wait() }
            }
            if e != 0 {
                fail(e);
                diagnostic(out);
                return Err("pitch-submit");
            }
            let ptr = unsafe { hal_q_output((rows * n) as u32) };
            if ptr.is_null() {
                return Err("pitch-output");
            }
            let result = unsafe { slice::from_raw_parts(ptr, rows * n) };
            if result
                .iter()
                .zip(&reference)
                .any(|(v, &bits)| v.to_bits() != bits)
            {
                fail(15);
                return Err("pitch-mismatch");
            }
            pitched.0 += 1;
            pitched.1 += rows * n;
        }
        cases += 1;
        let _ = write!(
            out,
            "CHECK frame={index} n={n} m={rows} k={} g={} gpu_us={}\r\n",
            f.k,
            f.group(),
            original_us
        );
    }
    #[cfg(not(feature = "dev"))]
    assert_eq!((cases, checked), (28, 33408));
    #[cfg(feature = "dev")]
    {
        let batches = 3 * regular_count.div_ceil(2) + regular_count / 2;
        let expected = 384 * (batches + 8) + 4096 * 3;
        if regular_count == 0 || cases != regular_count + 5 || checked != expected {
            return Err("qpu-test-count");
        }
    }
    #[cfg(feature = "pitch")]
    if pitched.0 == 0 || pitched.1 == 0 {
        return Err("pitch-coverage");
    }
    #[cfg(feature = "direct")]
    let direct_result = if file.len() != crate::MODEL_LEN {
        Some(direct::check_all(p, file, out)?)
    } else {
        None
    };
    unsafe { VERIFIED = true }
    #[cfg(feature = "direct")]
    if let Some((number, values)) = direct_result {
        let _=write!(out,"PASS cases={cases} values={checked} max_norm_e9={} v3d={} pitch_cases={} pitch_values={} direct_cases={number} direct_values={values}\r\n",
            (worst*1e9) as u32,unsafe{hal_q_v3d()},pitched.0,pitched.1);
        return Ok(());
    }
    #[cfg(feature="pitch")]
    let _ = write!(out,"PASS cases={cases} values={checked} max_norm_e9={} v3d={} pitch_cases={} pitch_values={}\r\n",
        (worst*1e9) as u32,unsafe{hal_q_v3d()},pitched.0,pitched.1);
    #[cfg(not(feature = "pitch"))]
    let _ = write!(
        out,
        "PASS cases={cases} values={checked} max_norm_e9={} v3d={}\r\n",
        (worst * 1e9) as u32,
        unsafe { hal_q_v3d() }
    );
    Ok(())
}

#[cfg(feature = "direct")]
#[path = "direct.rs"]
mod direct;

#[cfg(feature = "stride-probe")]
#[path = "stride.rs"]
pub mod stride;

#[cfg(feature = "rans-probe")]
#[path = "rans_probe.rs"]
pub mod rans_probe;

#[cfg(feature = "eager")]
pub(crate) fn rans_variant() -> u8 {
    // R is the CRC audit. It uses the selected fast code path without
    // requiring a GPU. Scales still use the original byte decoder.
    if unsafe { matches!(MODE, b'H' | b'I' | DIRECT_MODE | b'R') } {
        return 2;
    }
    #[cfg(feature = "rans-probe")]
    return rans_probe::current();
    #[cfg(not(feature = "rans-probe"))]
    0
}
