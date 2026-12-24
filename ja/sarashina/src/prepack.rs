//! P4V1 through P4V3 are transient RAM layouts. None changes the SFM2 file.
//! P4V2 keeps entire 16-row groups together for direct QPU reads. Each
//! transformed frame owns its old payload plus at most one disjoint tail.
//! The 8 MiB kernel staging area is never part of either slice.
use super::*;
use crate::{EMB_FRAMES, PACK_INFO};

// One job owns whole bundles of 16 output rows. The HAL copies these
// counts into its uniform arrays before submitting any work.
#[cfg(feature = "direct")]
#[repr(C)]
pub(crate) struct Jobs {
    pub count: u32,
    pub bundles: [u32; 12],
    #[cfg(feature = "input-reuse")]
    pub reuse_input: u32,
}

#[cfg(feature = "direct")]
pub(crate) fn jobs(m: usize, requested: usize) -> Jobs {
    let bundles = m / 16;
    let workers = if bundles < requested { 8 } else { requested };
    assert!(m % 128 == 0 && m > 0 && m <= 4096 && (8..=12).contains(&workers));
    let mut jobs = Jobs {
        count: workers as u32,
        bundles: [0; 12],
        #[cfg(feature = "input-reuse")]
        reuse_input: 0,
    };
    let whole = bundles / workers;
    let remainder = bundles % workers;
    for (i, n) in jobs.bundles[..workers].iter_mut().enumerate() {
        *n = (whole + usize::from(i < remainder)) as u32;
    }
    jobs
}

#[cfg(all(feature = "direct", test))]
#[test]
fn worker_partitions() {
    let mut counters = [0usize; 3];
    for (case, request) in [8, 10, 12].into_iter().enumerate() {
        for m in (128..=4096).step_by(128) {
            let p = jobs(m, request);
            let n = p.count as usize;
            assert_eq!(n, if m < request * 16 { 8 } else { request });
            assert!(p.bundles[n..].iter().all(|&x| x == 0));
            let active = &p.bundles[..n];
            assert!(active.iter().all(|&x| x > 0));
            assert!(active.iter().max().unwrap() - active.iter().min().unwrap() <= 1);
            assert_eq!(active.iter().sum::<u32>() * 16, m as u32);
        }
        for (i, f) in FRAMES.iter().enumerate().skip(EMB_FRAMES) {
            if f.g == 0 {
                continue;
            }
            let p = jobs(f.m, request);
            let split = PLAN.slots[i].local / (8 * f.k);
            let mut start = 0;
            let mut cross = 0;
            for &b in &p.bundles[..p.count as usize] {
                let end = start + b as usize;
                if start < split && split < end {
                    cross += 1;
                }
                assert!(end <= f.m / 16);
                for batch in 1..=16usize {
                    let padded = if batch == 1 { 1 } else { (batch + 1) & !1 };
                    assert!((padded - 1) * f.m + end * 16 <= 16 * 4096);
                    assert!(padded * f.k <= 16 * 4096);
                }
                start = end;
            }
            assert!(cross <= 1);
            assert_eq!(start * 16, f.m);
            counters[case] += 1;
        }
    }
    assert_eq!(counters, [265; 3]);
    println!("PASS 8/10/12 jobs, 32 row sizes, 265 frames x 16 batch sizes each");
}

pub const LOW_CAP: usize = 296 << 20;
pub const HIGH_CAP: usize = 60 << 20;

// P4V3 leaves every low byte in place. The second plane is a single
// sequence of high-byte offsets, four or two values per byte. Outlier
// tiles can retain literal high bytes. All metadata comes from the
// embedded model index, never from USB input.
#[derive(Clone, Copy, Debug)]
pub(crate) struct Plane {
    pub base: u8,
    pub bits: u8,
}

impl Plane {
    const RAW: Self = Self { base: 0, bits: 8 };
    const fn for_tile(_index: usize) -> Self {
        #[cfg(feature = "scale-bits")]
        {
            let (base, bits) = crate::SCALE_FORMATS[_index];
            Self { base, bits }
        }
        #[cfg(not(feature = "scale-bits"))]
        {
            Self::RAW
        }
    }

    const fn valid(self, n: usize) -> bool {
        matches!(self.bits, 2 | 4 | 8)
            && (self.bits != 8 || self.base == 0)
            && (n * self.bits as usize) % 8 == 0
    }
    const fn high(self, n: usize) -> usize {
        n * self.bits as usize / 8
    }
    fn store(self, dest: &mut [u8], src: &[u8]) -> Result<(), &'static str> {
        if !self.valid(src.len()) || dest.len() != self.high(src.len()) {
            return Err("scale-size");
        }
        if self.bits == 8 {
            dest.copy_from_slice(src);
            return Ok(());
        }
        let width = 8 / self.bits as usize;
        for (byte, group) in dest.iter_mut().zip(src.chunks_exact(width)) {
            let mut value = 0;
            for (i, &b) in group.iter().enumerate() {
                let delta = b.wrapping_sub(self.base);
                if b < self.base || delta >= (1 << self.bits) {
                    return Err("scale-range");
                }
                value |= delta << (i * self.bits as usize);
            }
            *byte = value;
        }
        Ok(())
    }
    fn load(self, dest: &mut [u8], src: &[u8]) {
        assert!(self.valid(dest.len()) && src.len() == self.high(dest.len()));
        match self.bits {
            2 => {
                for (&b, chunk) in src.iter().zip(dest.chunks_exact_mut(4)) {
                    for (i, d) in chunk.iter_mut().enumerate() {
                        *d = self.base.wrapping_add((b >> (2 * i)) & 3);
                    }
                }
            }
            4 => {
                for (&b, chunk) in src.iter().zip(dest.chunks_exact_mut(2)) {
                    chunk[0] = self.base.wrapping_add(b & 15);
                    chunk[1] = self.base.wrapping_add(b >> 4);
                }
            }
            _ => dest.copy_from_slice(src),
        }
    }
}

#[cfg(test)]
#[test]
fn scale_pack_exact_and_invalid() {
    for (base, bits) in [(252, 2), (81, 2), (70, 4), (240, 4), (0, 8)] {
        let f = Plane { base, bits };
        let src: Vec<u8> = (0..256)
            .map(|v| base + (v % (1u32 << bits)) as u8)
            .collect();
        let mut enc = vec![0u8; f.high(src.len())];
        f.store(&mut enc, &src).unwrap();
        let mut out = vec![0u8; src.len()];
        f.load(&mut out, &enc);
        assert_eq!(out, src);
    }
    let f = Plane { base: 10, bits: 4 };
    assert_eq!(f.store(&mut [0], &[9, 10]), Err("scale-range"));
    assert_eq!(f.store(&mut [0], &[10, 26]), Err("scale-range"));
    assert_eq!(f.store(&mut [0], &[10]), Err("scale-size"));
    for bits in [0, 1, 3, 5, 6, 7, 9] {
        assert!(!(Plane { base: 0, bits }).valid(256));
    }
}

#[derive(Clone, Copy, Debug)]
struct Slot {
    plane: Plane,
    head: usize,
    local: usize,
    // Logical offset. [0, LOW_CAP) means the lower bank, all other
    // offsets are relative to the separate high bank after subtracting it.
    tail: usize,
}

struct Plan {
    slots: [Slot; FRAMES.len()],
    end: usize,
    high: usize,
    count: usize,
}

const fn aligned(n: usize) -> usize {
    (n + 63) & !63
}

// Calculate the map from immutable, host-validated dimensions. This
// never trusts a size, address or offset supplied in a USB command.
const fn plan(frames: &[Frame; FRAMES.len()]) -> Plan {
    let mut p = Plan {
        slots: [Slot {
            plane: Plane::RAW,
            head: 0,
            local: 0,
            tail: 0,
        }; FRAMES.len()],
        end: aligned(MODEL_LEN),
        high: 0,
        count: 0,
    };
    let mut i = EMB_FRAMES;
    while i < frames.len() && PACK_INFO.0 {
        let f = &frames[i];
        if f.g != 0 {
            let group = if f.g == -1 { f.k } else { f.g as usize };
            let head = aligned(f.pos);
            let n = f.m * f.k / 2;
            let plane = Plane::for_tile(i);
            let count = f.m * f.k.div_ceil(group);
            assert!(plane.valid(count));
            let scales = count + plane.high(count);
            let unit = if cfg!(feature = "direct") {
                8 * f.k
            } else {
                64
            };
            let fits = (f.pos + f.size - head - scales) / unit * unit;
            let local = if fits < n { fits } else { n };
            let extra = n - local;
            let tail = if p.end + extra <= LOW_CAP {
                p.end += extra;
                p.end - extra
            } else {
                p.high += extra;
                LOW_CAP + p.high - extra
            };
            p.slots[i] = Slot {
                head,
                local,
                tail,
                plane,
            };
            p.count += 1;
        }
        i += 1;
    }
    p
}

static PLAN: Plan = plan(&FRAMES);

pub fn supported() -> bool {
    let p = &PLAN;
    PACK_INFO.0
        && p.count == 265
        && p.end == PACK_INFO.1
        && p.high == PACK_INFO.2
        && MODEL_LEN < LOW_CAP
        && p.end <= LOW_CAP
        && p.high <= HIGH_CAP
}

// This also protects the in-place conversion against a host-side indexing
// regression. No writes have occurred when any of the checks below fail.
fn bounds(low: &[u8], high: &[u8]) -> Result<(), &'static str> {
    if !supported() || low.len() != LOW_CAP || high.len() != PLAN.high {
        return Err("pack-banks");
    }
    headers(&low[..MODEL_LEN])?;
    for (i, f) in FRAMES.iter().enumerate() {
        if FRAMES[..i]
            .iter()
            .any(|g| f.pos - 6 < g.pos + g.size && g.pos - 6 < f.pos + f.size)
        {
            return Err("pack-overlap");
        }
        let s = PLAN.slots[i];
        if s.head == 0 {
            continue;
        }
        let codes = f.m * f.k;
        let n = f.m * f.stride();
        if codes == 0
            || codes > MAX_CODES
            || codes % 128 != 0
            || n > MAX_PEAKS
            || s.head < f.pos
            || !s.plane.valid(n)
            || s.head + s.local + n + s.plane.high(n) > f.pos + f.size
            || s.local > codes / 2
            || s.tail < MODEL_LEN
            || (s.local | s.head | s.tail) % 64 != 0
        {
            return Err("pack-range");
        }
        if cfg!(feature = "direct")
            && (s.local % (f.k * 8) != 0 || f.m % 16 != 0 || f.k % 32 != 0 || f.k > 4096)
        {
            return Err("pack-vector");
        }
        let end = s.tail + codes / 2 - s.local;
        if end > LOW_CAP + high.len() || (s.tail < LOW_CAP && end > LOW_CAP) {
            return Err("pack-range");
        }
    }
    Ok(())
}

#[cfg(any(test, not(feature = "pack-lanes")))]
fn compress(dst: &mut [u8], src: &[u8]) -> Result<(), &'static str> {
    assert_eq!(dst.len() * 2, src.len());
    assert_eq!(dst.len() % 32, 0);
    for (out, input) in dst.chunks_mut(16384).zip(src.chunks(32768)) {
        crate::service();
        #[cfg(target_arch = "arm")]
        {
            extern "C" {
                fn sara_pack4(input: *const u8, out: *mut u8, packed_bytes: usize) -> u32;
            }
            assert_eq!((out.as_ptr() as usize | input.as_ptr() as usize) % 4, 0);
            // Non-overlapping and word-aligned. Each iteration consumes
            // 64 source bytes, produces 32 bytes and ORs the high nibbles.
            if unsafe { sara_pack4(input.as_ptr(), out.as_mut_ptr(), out.len()) } != 0 {
                return Err("pack-symbol");
            }
        }
        #[cfg(not(target_arch = "arm"))]
        {
            for (b, a) in out.chunks_exact_mut(4).zip(input.chunks_exact(8)) {
                if a.iter().any(|&v| v > 15) {
                    return Err("pack-symbol");
                }
                for j in 0..4 {
                    b[j] = a[j] | (a[j + 4] << 4);
                }
            }
        }
    }
    Ok(())
}

#[cfg(any(test, not(feature = "unpack-4")))]
fn expand(dst: &mut [u8], src: &[u8]) {
    assert_eq!(src.len() * 2, dst.len());
    assert_eq!(src.len() % 32, 0);
    if src.is_empty() {
        return;
    }
    #[cfg(target_arch = "arm")]
    {
        extern "C" {
            fn sara_unpack4(input: *const u8, out: *mut u8, packed_bytes: usize);
        }
        assert_eq!((dst.as_ptr() as usize | src.as_ptr() as usize) % 4, 0);
        // 32 B of packed codes yield exactly 64 B in the original order.
        unsafe { sara_unpack4(src.as_ptr(), dst.as_mut_ptr(), src.len()) }
    }
    #[cfg(not(target_arch = "arm"))]
    {
        for (a, b) in src.chunks_exact(4).zip(dst.chunks_exact_mut(8)) {
            for j in 0..4 {
                b[j] = a[j] & 15;
                b[j + 4] = a[j] >> 4;
            }
        }
    }
}

#[cfg(all(feature = "direct", any(test, not(feature = "pack-lanes"))))]
#[repr(align(64))]
struct Bundle([u8; 8 * 4096]);

// Interleave 16 rows in groups of eight coefficients. There is no span
// across a bank boundary and no per-token rearrangement in direct mode.
#[cfg(all(feature = "direct", any(test, not(feature = "pack-lanes"))))]
fn interleave(codes: &mut [u8], k: usize) {
    let width = k / 2;
    let mut buf = Bundle([0; 8 * 4096]);
    for bundle in codes.chunks_exact_mut(16 * width) {
        crate::service();
        let rows = &mut buf.0[..bundle.len()];
        rows.copy_from_slice(bundle);
        for (col, v) in bundle.chunks_exact_mut(64).enumerate() {
            for (lane, word) in v.chunks_exact_mut(4).enumerate() {
                let off = lane * width + 4 * col;
                word.copy_from_slice(&rows[off..off + 4]);
            }
        }
    }
}

#[cfg(not(feature = "pack-lanes"))]
fn store_codes(dst: &mut [u8], src: &[u8], _k: usize) -> Result<(), &'static str> {
    compress(dst, src)?;
    #[cfg(feature = "direct")]
    interleave(dst, _k);
    Ok(())
}

// A QPU fetch reads 16 words. Each word is the packed form of eight
// adjacent bytes of one row. Neither input nor output spans two banks.
#[cfg(feature = "pack-lanes")]
fn store_codes(dst: &mut [u8], src: &[u8], k: usize) -> Result<(), &'static str> {
    const ROWS: usize = if cfg!(feature = "pack-two") { 2 } else { 4 };
    assert!((32..=4096).contains(&k) && k % 32 == 0);
    assert_eq!(src.len(), 2 * dst.len());
    assert_eq!(src.len() % (16 * k), 0);
    for (out, input) in dst.chunks_exact_mut(8 * k).zip(src.chunks_exact(16 * k)) {
        crate::service();
        for base in (0..16).step_by(ROWS) {
            #[cfg(target_arch = "arm")]
            {
                extern "C" {
                    fn sara_pack_lanes(src: *const u8, dst: *mut u8, k: usize) -> u32;
                }
                // The assembly handles ROWS rows in 8- or 16-column steps.
                // One row contributes exactly four bytes to each 64 B line.
                let from = input[base * k..].as_ptr();
                let to = out[base * 4..].as_mut_ptr();
                assert_eq!((from as usize | to as usize) % 4, 0);
                if unsafe { sara_pack_lanes(from, to, k) } != 0 {
                    return Err("pack-symbol");
                }
            }
            #[cfg(not(target_arch = "arm"))]
            for col in (0..k).step_by(32 / ROWS) {
                for x in (col..col + 32 / ROWS).step_by(8) {
                    for row in base..base + ROWS {
                        let off = row * k + x;
                        let a = &input[off..off + 8];
                        if a.iter().any(|&v| v > 15) {
                            return Err("pack-symbol");
                        }
                        let at = 64 * (x / 8) + 4 * row;
                        for j in 0..4 {
                            out[at + j] = a[j] | (a[j + 4] << 4);
                        }
                    }
                }
            }
        }
    }
    Ok(())
}

// Independent CPU path for the audit, fallback and numerical references.
#[cfg(all(feature = "direct", not(feature = "unpack-4")))]
fn deinterleave(dec: &mut Decoder, f: &Frame, parts: [&[u8]; 2]) {
    let width = f.k / 2;
    let stride = if dec.pitched { CODE_PITCH } else { f.k };
    let mut scratch = Bundle([0; 8 * 4096]);
    let mut row = 0;
    for data in parts {
        for bundle in data.chunks_exact(16 * width) {
            crate::service();
            for (lane, words) in scratch.0[..bundle.len()]
                .chunks_exact_mut(width)
                .enumerate()
            {
                for (col, word) in words.chunks_exact_mut(4).enumerate() {
                    let off = 64 * col + 4 * lane;
                    word.copy_from_slice(&bundle[off..off + 4]);
                }
                let at = row * stride;
                expand(&mut dec.codes[at..at + f.k], words);
                row += 1;
            }
        }
    }
    assert_eq!(row, f.m);
}

#[cfg(feature = "unpack-4")]
fn expand_bundle(dst: &mut [u8], src: &[u8], k: usize, stride: usize) {
    // Each of the 16 lanes has k/8 words. The groups passed to the
    // assembly routine start at offsets 0, 16, 32 and 48 in each line.
    assert!(k != 0 && k % 8 == 0 && stride >= k && stride % 4 == 0);
    assert_eq!(src.len(), 8 * k);
    assert_eq!(dst.len(), 16 * stride);
    #[cfg(target_arch = "arm")]
    {
        extern "C" {
            fn sara_unpack_lanes(src: *const u8, dst: *mut u8, k: usize, stride: usize);
        }
        assert_eq!((src.as_ptr() as usize | dst.as_ptr() as usize) % 4, 0);
        for lane in (0..16).step_by(4) {
            // Last load ends at (k/8 - 1)*64 + 48 + 16 = src.len().
            // Last store ends at 15*stride + k. Padding is never written.
            unsafe {
                sara_unpack_lanes(
                    src[lane * 4..].as_ptr(),
                    dst[lane * stride..].as_mut_ptr(),
                    k,
                    stride,
                )
            }
        }
    }
    #[cfg(not(target_arch = "arm"))]
    for lane in (0..16).step_by(4) {
        for (col, words) in src.chunks_exact(64).enumerate() {
            for i in lane..lane + 4 {
                let at = i * stride + col * 8;
                let word = u32::from_le_bytes(words[i * 4..][..4].try_into().unwrap());
                dst[at..at + 4].copy_from_slice(&(word & 0x0f0f0f0f).to_le_bytes());
                dst[at + 4..at + 8].copy_from_slice(&((word >> 4) & 0x0f0f0f0f).to_le_bytes());
            }
        }
    }
}

#[cfg(feature = "unpack-4")]
fn deinterleave(dec: &mut Decoder, f: &Frame, parts: [&[u8]; 2]) {
    let stride = if dec.pitched { CODE_PITCH } else { f.k };
    let mut rows = dec.codes[..f.m * stride].chunks_exact_mut(16 * stride);
    assert!(rows.len() * 16 == f.m);
    for data in parts {
        assert_eq!(data.len() % (8 * f.k), 0);
        for bundle in data.chunks_exact(8 * f.k) {
            crate::service();
            expand_bundle(rows.next().unwrap(), bundle, f.k, stride);
        }
    }
    assert!(rows.next().is_none());
}

pub fn convert(dec: &mut Decoder, low: &mut [u8], high: &mut [u8]) -> Result<(), &'static str> {
    bounds(low, high)?;
    for (i, f) in FRAMES.iter().enumerate() {
        crate::service();
        let s = PLAN.slots[i];
        if s.head == 0 {
            continue;
        }
        // Decoding finishes into the existing GPU scratch tile before
        // mutating that frame. The source view ends at the archive's end.
        dec.load(&low[..MODEL_LEN], f);
        if !dec.inspect(f) {
            return Err("source-tile");
        }
        let n = f.m * f.stride();
        let total = f.m * f.k / 2;
        let scale = s.head + s.local;
        store_codes(&mut low[s.head..scale], &dec.codes[..2 * s.local], f.k)?;
        let (bank, start) = if s.tail < LOW_CAP {
            (&mut *low, s.tail)
        } else {
            (&mut *high, s.tail - LOW_CAP)
        };
        store_codes(
            &mut bank[start..start + total - s.local],
            &dec.codes[2 * s.local..2 * total],
            f.k,
        )?;
        low[scale..scale + n].copy_from_slice(&dec.lo[..n]);
        s.plane.store(
            &mut low[scale + n..scale + n + s.plane.high(n)],
            &dec.hi[..n],
        )?;
    }
    Ok(())
}

fn parts<'a>(s: Slot, f: &Frame, low: &'a [u8], high: &'a [u8]) -> [&'a [u8]; 3] {
    let (bank, start) = if s.tail < LOW_CAP {
        (low, s.tail)
    } else {
        (high, s.tail - LOW_CAP)
    };
    let scale = s.head + s.local;
    let count = f.m * f.stride();
    [
        &low[s.head..scale],
        &bank[start..start + f.m * f.k / 2 - s.local],
        &low[scale..scale + count + s.plane.high(count)],
    ]
}

// Use this on both the first conversion and compatible RAM jumps. The
// host generated the expected CRC from the original quantized weights
// independently. Unused gaps never enter inference or the checksum.
pub fn verify(low: &[u8], high: &[u8]) -> Result<(), &'static str> {
    bounds(low, high)?;
    let mut crc = 0;
    let mut hash = |data: &[u8]| {
        for block in data.chunks(65536) {
            crate::service();
            crc = crc32(crc, block);
        }
    };
    for (i, f) in FRAMES.iter().enumerate() {
        let s = PLAN.slots[i];
        if s.head == 0 {
            hash(f.bytes(low));
        } else {
            #[cfg(feature = "scale-bits")]
            hash(&[s.plane.base, s.plane.bits]);
            for part in parts(s, f, low, high) {
                hash(part);
            }
        }
    }
    if crc != PACK_INFO.3 {
        return Err("pack-crc");
    }
    Ok(())
}

fn unpack(dec: &mut Decoder, low: &[u8], high: &[u8], i: usize) -> bool {
    let s = PLAN.slots[i];
    if s.head == 0 {
        return false;
    }
    let f = &FRAMES[i];
    let [here, tail, scales] = parts(s, f, low, high);
    let n = f.m * f.stride();
    dec.lo[..n].copy_from_slice(&scales[..n]);
    s.plane.load(&mut dec.hi[..n], &scales[n..]);
    #[cfg(feature = "direct")]
    deinterleave(dec, f, [here, tail]);
    #[cfg(not(feature = "direct"))]
    {
        // A spill may split a row. Count only real code bytes when computing
        // the next destination; a pitch gap is never passed to the QPU as data.
        let (width, stride) = if dec.pitched {
            (4096, CODE_PITCH)
        } else {
            (32768, 32768)
        };
        let mut pos = 0;
        for mut bytes in [here, tail] {
            while !bytes.is_empty() {
                if pos % 32768 == 0 {
                    crate::service()
                }
                let col = pos % width;
                let size = bytes.len().min((width - col) / 2);
                let start = (pos / width) * stride + col;
                expand(&mut dec.codes[start..start + 2 * size], &bytes[..size]);
                bytes = &bytes[size..];
                pos += 2 * size;
            }
        }
    }
    true
}

// F can also run on a plain SFM2 file, including after a failed prepack.
// Only use the q4x16 kernel for verified, transformed projection frames.
#[cfg(all(feature = "kv-fast", target_os = "none"))]
pub(crate) fn packed_frame(file: &[u8], f: &Frame) -> bool {
    file.len() == LOW_CAP
        && MODEL_LEN != LOW_CAP
        && unsafe { HIGH }.is_some()
        && PLAN.slots[frame_index(f)].head != 0
}

#[cfg(all(feature = "direct", target_os = "none"))]
pub fn direct_parts<'a>(low: &'a [u8], f: &Frame) -> ([&'a [u8]; 3], Plane) {
    assert_eq!(low.len(), LOW_CAP);
    let high = unsafe { HIGH }.expect("no P4V2 weights");
    let i = frame_index(f);
    let s = PLAN.slots[i];
    assert_ne!(s.head, 0);
    (parts(s, f, low, high), s.plane)
}

#[cfg(all(feature = "direct", target_os = "none"))]
pub fn load_scales(dec: &mut Decoder, low: &[u8], f: &Frame) {
    let ([_, _, bytes], plane) = direct_parts(low, f);
    let n = f.m * f.stride();
    dec.lo[..n].copy_from_slice(&bytes[..n]);
    plane.load(&mut dec.hi[..n], &bytes[n..]);
    dec.pitched = false;
}

// Only published after preparation and the independent checksum. The
// polled single-core service loop never executes an inference reentrantly.
#[cfg(target_os = "none")]
static mut HIGH: Option<&'static [u8]> = None;

#[cfg(target_os = "none")]
pub fn prepare(
    dec: &mut Decoder,
    low: &mut [u8],
    reuse: bool,
) -> Result<Option<(u32, u32)>, &'static str> {
    extern "C" {
        fn hal_map_weights(bytes: u32) -> i32;
    }
    // On a smaller board the normal SFM2 image is still usable. Never
    // reinterpret a partially expanded or already packed image as SFM2.
    if !supported() || PLAN.high == 0 || unsafe { hal_map_weights(PLAN.high as u32) } != 1 {
        return if reuse { Err("pack-memory") } else { Ok(None) };
    }
    // The C helper has just mapped the checked upper bank for the first
    // time. It cannot overlap the kernel, SD workspace or lower model.
    let high = unsafe { core::slice::from_raw_parts_mut((384usize << 20) as *mut u8, PLAN.high) };
    let start = crate::accel::tick();
    if !reuse {
        crate::accel::begin(b'R')?;
        convert(dec, low, high)?;
    }
    let middle = crate::accel::tick();
    verify(low, high)?;
    let end = crate::accel::tick();
    unsafe {
        HIGH = Some(high);
    }
    Ok(Some((
        if reuse { 0 } else { middle.wrapping_sub(start) },
        end.wrapping_sub(middle),
    )))
}

#[cfg(target_os = "none")]
pub fn try_load(dec: &mut Decoder, file: &[u8], f: &Frame) -> bool {
    if file.len() != LOW_CAP || MODEL_LEN == LOW_CAP {
        return false;
    }
    let Some(high) = (unsafe { HIGH }) else {
        return false;
    };
    unpack(dec, file, high, frame_index(f))
}

#[cfg(any(target_os = "none", feature = "scale-cache"))]
pub(super) fn frame_index(f: &Frame) -> usize {
    let offset = (core::ptr::from_ref(f) as usize)
        .checked_sub(FRAMES.as_ptr() as usize)
        .unwrap();
    let i = offset / core::mem::size_of::<Frame>();
    assert!(core::ptr::eq(f, &FRAMES[i]));
    i
}

#[cfg(test)]
mod tests {
    use super::*;

    #[cfg(feature = "pack-lanes")]
    #[test]
    fn fused_lanes_match_reference_and_check_every_nibble() {
        store_codes(&mut [], &[], 32).unwrap();
        for k in [32, 64, 128, 384, 1280, 4096] {
            let src: Vec<u8> = (0..32 * k)
                .map(|i| ((i * 9 + i / k * 7 + i / 11) & 15) as u8)
                .collect();
            let mut want = vec![0; 16 * k];
            compress(&mut want, &src).unwrap();
            interleave(&mut want, k);
            let mut out = vec![0xdd; want.len() + 2];
            store_codes(&mut out[1..=want.len()], &src, k).unwrap();
            assert_eq!(&out[1..=want.len()], want);
            assert_eq!((out[0], out[want.len() + 1]), (0xdd, 0xdd));
        }
        let mut src = [0; 16 * 32];
        for i in 0..src.len() {
            src[i] = 16 << (i % 4);
            assert_eq!(store_codes(&mut [0; 8 * 32], &src, 32), Err("pack-symbol"));
            src[i] = 0;
        }
    }

    #[cfg(feature = "unpack-4")]
    #[test]
    fn groups_of_four_preserve_order_and_padding() {
        for k in [32, 64, 128, 384, 1280, 4096] {
            let src: Vec<u8> = (0..16 * k)
                .map(|i| ((i * 5 + i / 9 + i / k * 3) & 15) as u8)
                .collect();
            let mut packed = vec![0; 8 * k];
            compress(&mut packed, &src).unwrap();
            interleave(&mut packed, k);
            for stride in [k, k + 64] {
                let mut out = vec![0xff; 16 * stride];
                expand_bundle(&mut out, &packed, k, stride);
                for (row, expect) in out.chunks_exact(stride).zip(src.chunks_exact(k)) {
                    assert_eq!(&row[..k], expect);
                    assert!(row[k..].iter().all(|&b| b == 0xff));
                }
            }
        }
    }

    #[test]
    fn code_pairs_and_invalid_symbols() {
        let mut src = [0; 128];
        for (i, b) in src.iter_mut().enumerate() {
            *b = ((i * 9 + i / 8) % 16) as u8;
        }
        let mut packed = [0; 64];
        let mut dest = [0; 128];
        compress(&mut packed, &src).unwrap();
        expand(&mut dest, &packed);
        assert_eq!(src, dest);
        for i in 0..src.len() {
            src[i] |= 16;
            assert_eq!(compress(&mut packed, &src), Err("pack-symbol"));
            src[i] &= 15;
        }
    }

    // Explicit because this uses a full local 290 MB model and ~380 MB RAM.
    #[test]
    #[ignore]
    fn original_archive_all_banks() {
        use std::{fs::File, io::Read, path::Path};
        assert!(supported());
        let file = Path::new(env!("SARA_ASSETS")).join("../boot/model.sfm");
        let mut low = vec![0u8; LOW_CAP];
        File::open(file)
            .unwrap()
            .read_exact(&mut low[..MODEL_LEN])
            .unwrap();
        validate(&low[..MODEL_LEN]).unwrap();
        let mut high = vec![0u8; PLAN.high];
        let mut dec = unsafe { Box::<Decoder>::new_zeroed().assume_init() };
        assert_eq!(bounds(&low, &high[..PLAN.high - 1]), Err("pack-banks"));
        convert(&mut dec, &mut low, &mut high).unwrap();
        verify(&low, &high).unwrap();
        let (mut changed, mut wide) = (0, 0);
        #[cfg(feature = "scale-ahead")]
        let mut num_scales = 0;
        #[cfg(feature = "scale-cache")]
        let mut bank = {
            let mut buf = Box::<Decoder>::new_uninit();
            unsafe {
                buf.as_mut_ptr().write_bytes(0, 1);
                buf.assume_init()
            }
        };
        for (i, f) in FRAMES.iter().enumerate() {
            dec.pitched = false;
            if unpack(&mut dec, &low, &high, i) {
                assert!(dec.inspect(f), "failed tile {i}");
                changed += 1;
                #[cfg(feature = "scale-ahead")]
                {
                    let [_, _, bytes] = parts(PLAN.slots[i], f, &low, &high);
                    let mut actual = vec![0.; f.m * f.stride()];
                    super::scales::fill(&mut actual, bytes, PLAN.slots[i].plane);
                    for (j, v) in actual.iter().enumerate() {
                        assert!(v.is_finite());
                        assert_eq!(v.to_bits(), dec.scale(j).to_bits(), "scale {i}/{j}");
                    }
                    #[cfg(feature = "scale-cache")]
                    if let Some(kept) = super::cache::save(&mut bank, f, &actual) {
                        assert!(kept
                            .iter()
                            .zip(&actual)
                            .all(|(v, a)| v.to_bits() == a.to_bits()));
                    }
                    num_scales += actual.len();
                }
                if f.k == 4096 {
                    dec.pitched = true;
                    dec.codes.fill(255);
                    assert!(unpack(&mut dec, &low, &high, i));
                    assert!(dec.inspect(f), "failed wide tile {i}");
                    assert!(dec.codes[..CODE_PITCH * f.m]
                        .chunks_exact(CODE_PITCH)
                        .all(|row| row[f.k..].iter().all(|&b| b == 255)));
                    wide += 1;
                }
            } else {
                assert!(dec.audit(&low[..MODEL_LEN], f), "changed tile {i}");
            }
        }
        assert_eq!((changed, wide), (265, 24));
        #[cfg(feature = "scale-ahead")]
        {
            let expected: usize = FRAMES
                .iter()
                .skip(EMB_FRAMES)
                .filter(|f| f.g != 0)
                .map(|f| f.m * f.stride())
                .sum();
            assert_eq!(num_scales, expected);
            if MODEL_CRC == 0x96b9bf49 {
                assert_eq!(num_scales, 3_965_952);
            }
            if MODEL_CRC == 0xc1e2d768 {
                assert_eq!(num_scales, 5_409_664);
            }
            println!("PASS {num_scales} real scale bits across {changed} packed frames");
        }
        let j = PLAN.high - 1;
        high[j] ^= 1;
        assert_eq!(verify(&low, &high), Err("pack-crc"));
        high[j] ^= 1;
        low[PLAN.slots[EMB_FRAMES + 1].head] ^= 1;
        assert_eq!(verify(&low, &high), Err("pack-crc"));
        println!("339/339 original tile CRCs; {changed} packed, {wide} pitches; low={} high={} crc={:08x}",PLAN.end,PLAN.high,PACK_INFO.3);
    }
}
