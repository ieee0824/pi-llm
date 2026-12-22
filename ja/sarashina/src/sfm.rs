//! The SFM2 file stays at its boot address. Each decoder holds one frame.
//! The index is generated from that exact file by zero-pack.
use crate::{FRAMES, MODEL_CRC, MODEL_LEN};
#[cfg(feature = "prepack")]
#[path = "prepack.rs"]
pub(crate) mod pack;

pub struct Frame {
    pub pos: usize,
    pub size: usize,
    pub g: i32,
    pub row: usize,
    pub col: usize,
    pub m: usize,
    pub k: usize,
    pub decoded: u32,
}

impl Frame {
    pub fn group(&self) -> usize {
        if self.g == -1 {
            self.k
        } else {
            self.g as usize
        }
    }
    pub fn stride(&self) -> usize {
        self.k.div_ceil(self.group())
    }
    pub fn bytes<'a>(&self, file: &'a [u8]) -> &'a [u8] {
        &file[self.pos..self.pos + self.size]
    }
}

pub fn u32at(raw: &[u8], pos: usize) -> u32 {
    u32::from_le_bytes(raw[pos..pos + 4].try_into().unwrap())
}

// Optional hints inside the developer image. The Mac only searches for
// these markers locally. The receiver resolves a numeric ID to its own
// read-only data, never to an address supplied in a command.
#[cfg(feature = "row-index")]
#[repr(C)]
pub(crate) struct DevTable<T> {
    tag: [u8; 12],
    bytes: u32,
    pub values: T,
}

#[cfg(feature = "row-index")]
impl<T> DevTable<T> {
    pub const fn new(tag: [u8; 12], values: T) -> Self {
        assert!(core::mem::align_of::<T>() <= 4);
        Self {
            tag,
            bytes: core::mem::size_of::<T>() as u32,
            values,
        }
    }
}

#[cfg(feature = "scale-lut")]
pub(crate) fn extra_table(id: usize) -> Option<&'static [u8]> {
    use core::mem::size_of_val;
    // The two arrays are immutable, statically allocated, and consist
    // exclusively of initialized 32-bit floats/integers. Prove that even
    // the nested index records have no padding before viewing the bytes.
    const _: () = assert!(size_of_val(&scales::SCALE.values) == 65536 * 4);
    const _: () = assert!(
        size_of_val(&crate::EMB_SEEK.values) == crate::EMB_FRAMES * 3 * (4 + (4096 / 16) * 8)
    );
    let (p, size) = match id {
        5 => (
            scales::SCALE.values.as_ptr().cast::<u8>(),
            size_of_val(&scales::SCALE.values),
        ),
        6 => (
            crate::EMB_SEEK.values.as_ptr().cast::<u8>(),
            size_of_val(&crate::EMB_SEEK.values),
        ),
        _ => return None,
    };
    Some(unsafe { core::slice::from_raw_parts(p, size) })
}

const fn make_crc_table() -> [u32; 256] {
    let mut table = [0; 256];
    let mut i = 0;
    while i < 256 {
        let mut x = i as u32;
        let mut j = 0;
        while j < 8 {
            x = (x >> 1) ^ if x & 1 != 0 { 0xedb8_8320 } else { 0 };
            j += 1;
        }
        table[i] = x;
        i += 1;
    }
    table
}
static CRC: [u32; 256] = make_crc_table();

#[cfg(any(not(feature = "dev-fast"), feature = "verify-arm", test))]
pub(crate) fn crc_byte(seed: u32, b: &[u8]) -> u32 {
    let mut x = !seed;
    for &v in b {
        x = CRC[((x as u8) ^ v) as usize] ^ (x >> 8);
    }
    !x
}

#[cfg(not(feature = "dev-fast"))]
pub(crate) use crc_byte as crc32;

// Keep the original CRC and chaining convention. For each aligned word,
// the tables account for 0, 1, 2 or 3 zero bytes after the indexed byte.
#[cfg(feature = "dev-fast")]
const fn shifted_crc(mut t: [u32; 256]) -> [u32; 256] {
    let base = make_crc_table();
    let mut i = 0;
    while i < 256 {
        t[i] = base[t[i] as u8 as usize] ^ (t[i] >> 8);
        i += 1;
    }
    t
}
#[cfg(feature = "dev-fast")]
#[inline(always)]
fn crc_words(mut x: u32, words: &[u32]) -> u32 {
    const T1: [u32; 256] = shifted_crc(make_crc_table());
    const T2: [u32; 256] = shifted_crc(T1);
    const T3: [u32; 256] = shifted_crc(T2);
    #[cfg(feature = "verify-8")]
    let words = {
        const T4: [u32; 256] = shifted_crc(T3);
        const T5: [u32; 256] = shifted_crc(T4);
        const T6: [u32; 256] = shifted_crc(T5);
        const T7: [u32; 256] = shifted_crc(T6);
        let (pairs, rest) = words.as_chunks::<2>();
        for &[a, b] in pairs {
            let v = x ^ u32::from_le(a);
            let w = u32::from_le(b);
            x = T7[v as u8 as usize]
                ^ T6[(v >> 8) as u8 as usize]
                ^ T5[(v >> 16) as u8 as usize]
                ^ T4[(v >> 24) as usize]
                ^ T3[w as u8 as usize]
                ^ T2[(w >> 8) as u8 as usize]
                ^ T1[(w >> 16) as u8 as usize]
                ^ CRC[(w >> 24) as usize];
        }
        rest
    };
    for &word in words {
        let v = x ^ u32::from_le(word);
        x = T3[v as u8 as usize]
            ^ T2[(v >> 8) as u8 as usize]
            ^ T1[(v >> 16) as u8 as usize]
            ^ CRC[(v >> 24) as usize];
    }
    x
}

#[cfg(all(feature = "verify-arm", target_os = "none"))]
fn crc_lines(state: u32, words: &[u32]) -> u32 {
    extern "C" {
        fn sara_crc_lines(state: u32, data: *const u32, n: usize, tables: *const u32) -> u32;
    }
    const T0: [u32; 256] = make_crc_table();
    const T1: [u32; 256] = shifted_crc(T0);
    const T2: [u32; 256] = shifted_crc(T1);
    static TABLES: [[u32; 256]; 4] = [T0, T1, T2, shifted_crc(T2)];
    assert!(!words.is_empty() && words.len().is_multiple_of(8));
    // rans.S handles little-endian, aligned blocks only. Both tables
    // and input stay borrowed for this synchronous call.
    unsafe { sara_crc_lines(state, words.as_ptr(), words.len(), TABLES.as_ptr().cast()) }
}

#[cfg(feature = "verify-arm")]
pub fn check_crc_lines() -> bool {
    // Also exercise real ARM code in the QEMU audit. Include lengths
    // around the first prefetch, multiple lines and unaligned splits.
    let data: [u8; 1093] = core::array::from_fn(|i| ((i * 71) ^ (i >> 2) ^ (i >> 7)) as u8);
    for start in 0..8 {
        for n in [
            0, 1, 3, 4, 31, 32, 127, 128, 159, 160, 161, 163, 191, 192, 193, 256, 511, 1024, 1085,
        ] {
            let s = &data[start..start + n];
            let seed = 0x9187_0203 ^ (n as u32);
            let reference = crc_byte(seed, s);
            let mid = n / 3;
            if reference != crc32(seed, s) || reference != crc32(crc32(seed, &s[..mid]), &s[mid..])
            {
                return false;
            }
        }
    }
    true
}

#[cfg(feature = "dev-fast")]
pub(crate) fn crc32(seed: u32, b: &[u8]) -> u32 {
    // Every bit pattern is a valid u32. align_to avoids unaligned ARM loads.
    let (head, words, tail) = unsafe { b.align_to::<u32>() };
    let mut x = !seed;
    for &v in head {
        x = CRC[((x as u8) ^ v) as usize] ^ (x >> 8);
    }
    #[cfg(feature = "verify-pld")]
    let words = {
        // One hint per 32 bytes. Do not address past this slice, including
        // at boundaries between the two mapped RAM banks.
        let len = words.len().saturating_sub(32) / 8 * 8;
        let (lines, rest) = words.split_at(len);
        #[cfg(all(feature = "verify-arm", target_os = "none"))]
        if !lines.is_empty() {
            x = crc_lines(x, lines);
        }
        #[cfg(not(all(feature = "verify-arm", target_os = "none")))]
        for line in lines.as_chunks::<8>().0 {
            #[cfg(target_arch = "arm")]
            unsafe {
                core::arch::asm!("pld [{p}, #128]", p=in(reg) line.as_ptr(),
                                 options(readonly, nostack, preserves_flags));
            }
            x = crc_words(x, line);
        }
        rest
    };
    x = crc_words(x, words);
    for &v in tail {
        x = CRC[((x as u8) ^ v) as usize] ^ (x >> 8);
    }
    !x
}

fn headers(file: &[u8]) -> Result<(), &'static str> {
    if file.len() != MODEL_LEN || &file[..5] != b"SFM2\x64" {
        return Err("model header");
    }
    for f in &FRAMES {
        let h = &file[f.pos - 6..f.pos];
        let g = i16::from_le_bytes([h[4], h[5]]);
        if u32at(h, 0) as usize != f.size || i32::from(g) != f.g || f.pos + f.size > file.len() {
            return Err("frame header");
        }
    }
    Ok(())
}

pub fn validate(file: &[u8]) -> Result<(), &'static str> {
    headers(file)?;
    let mut check = 0;
    for chunk in file.chunks(65536) {
        crate::service();
        check = crc32(check, chunk);
    }
    if check != MODEL_CRC {
        return Err("model crc32");
    }
    Ok(())
}

const PROB: usize = 4096;
const LOW: u32 = 1 << 23;
const MAX_CODES: usize = 4096 * 1280;
const MAX_PEAKS: usize = MAX_CODES / 32;
#[cfg(feature = "pitch")]
pub const CODE_PITCH: usize = 4096 + 64;
#[cfg(feature = "pitch")]
const CODE_CAP: usize = 1280 * CODE_PITCH;
#[cfg(not(feature = "pitch"))]
const CODE_CAP: usize = MAX_CODES;

#[cfg_attr(feature = "qpu", repr(C, align(64)))]
pub struct Decoder {
    table: [u32; PROB],
    pub codes: [u8; CODE_CAP],
    #[cfg(feature = "pitch")]
    pub pitched: bool,
    lo: [u8; MAX_PEAKS],
    hi: [u8; MAX_PEAKS],
}

// Each lookup entry is (frequency-1):12 | (slot-start):12 | symbol:8.
// The start is implicit because SFM encodes bins in cumulative order.
fn stream<'a>(src: &'a [u8], out: &mut [u8], table: &mut [u32; PROB]) -> &'a [u8] {
    let width = if cfg!(feature = "qpu") { 8192 } else { 32768 };
    stream_rows(src, out, table, width, width, None)
}

#[inline(always)]
fn fill_table<'a>(mut src: &'a [u8], count: usize, table: &mut [u32; PROB]) -> &'a [u8] {
    assert!(count <= 256);
    let mut sum = 0;
    let mut prev = None;
    for _ in 0..count {
        let symbol = src[0];
        let freq = u16::from_le_bytes([src[1], src[2]]) as usize;
        assert!(freq > 0 && sum + freq <= PROB && prev.is_none_or(|p| p < symbol));
        prev = Some(symbol);
        src = &src[3..];
        let base = (((freq - 1) as u32) << 20) | u32::from(symbol);
        for (i, v) in table[sum..sum + freq].iter_mut().enumerate() {
            *v = base | ((i as u32) << 8);
        }
        sum += freq;
    }
    assert_eq!(sum, PROB);
    src
}

#[cfg(feature = "scale-cache")]
#[path = "scale_cache.rs"]
pub(crate) mod cache;
#[cfg(feature = "row-index")]
#[path = "embed_index.rs"]
mod embed_index;
#[cfg(feature = "scale-ahead")]
#[path = "scales.rs"]
pub(crate) mod scales;

// Decode one continuous rANS stream. The gaps between output rows do
// not consume input or alter the state, and are never passed to the QPU
// as coefficients. With pitch == width the final strip can be partial.
fn stream_rows<'a>(
    mut src: &'a [u8],
    out: &mut [u8],
    table: &mut [u32; PROB],
    width: usize,
    pitch: usize,
    _frame: Option<&Frame>,
) -> &'a [u8] {
    let count = u16::from_le_bytes([src[0], src[1]]) as usize;
    src = &src[2..];
    if count == 0 {
        if pitch == width {
            out.copy_from_slice(&src[..out.len()]);
            return &src[out.len()..];
        }
        for row in out.chunks_mut(pitch) {
            crate::service();
            row[..width].copy_from_slice(&src[..width]);
            src = &src[width..];
        }
        return src;
    }
    src = fill_table(src, count, table);
    let mut x = u32at(src, 0);
    assert!((LOW..LOW << 8).contains(&x));
    src = &src[4..];
    let mut pos = 0;
    #[cfg(all(target_os = "none", feature = "qpu"))]
    let fast = crate::accel::fast();
    #[cfg(all(target_os = "none", feature = "eager"))]
    let variant = if fast && _frame.is_some() {
        crate::accel::rans_variant()
    } else {
        0
    };
    #[cfg(all(target_os = "none", feature = "dual-rans"))]
    if variant == 3 && out.len() % (pitch * 2) == 0 {
        let f = _frame.unwrap();
        let idx =
            (f as *const Frame as usize - FRAMES.as_ptr() as usize) / core::mem::size_of::<Frame>();
        let mid = crate::RANS_MIDS[idx];
        if mid.1 != 0 {
            return pair::decode(src, x, out, table, width, pitch, mid);
        }
    }
    for row in out.chunks_mut(pitch) {
        crate::service();
        let live = width.min(row.len());
        let strip = &mut row[..live];
        #[cfg(all(target_os = "none", feature = "qpu"))]
        let strip = {
            let n = if fast {
                strip.len().min((src.len() - pos) / 2) & !3
            } else {
                0
            };
            if n != 0 {
                extern "C" {
                    fn sara_decode4(
                        state: u32,
                        src: *const u8,
                        dst: *mut u8,
                        table: *const u32,
                        n: usize,
                    ) -> u64;
                }
                let p = src[pos..].as_ptr();
                #[cfg(feature = "eager")]
                let decoder = {
                    extern "C" {
                        #[cfg(feature = "rans-probe")]
                        fn sara_decode_rare(
                            x: u32,
                            src: *const u8,
                            dst: *mut u8,
                            table: *const u32,
                            n: usize,
                        ) -> u64;
                        fn sara_decode_eager(
                            x: u32,
                            src: *const u8,
                            dst: *mut u8,
                            table: *const u32,
                            n: usize,
                        ) -> u64;
                    }
                    match variant {
                        #[cfg(feature = "rans-probe")]
                        1 => sara_decode_rare,
                        2 => sara_decode_eager,
                        _ => sara_decode4,
                    }
                };
                #[cfg(not(feature = "eager"))]
                let decoder = sara_decode4;
                let result = unsafe { decoder(x, p, strip.as_mut_ptr(), table.as_ptr(), n) };
                x = result as u32;
                let used = ((result >> 32) as usize).wrapping_sub(p as usize);
                assert!(used <= 2 * n);
                pos += used;
            }
            &mut strip[n..]
        };
        for code in strip {
            let u = table[(x as usize) & (PROB - 1)];
            *code = u as u8;
            x = ((u >> 20) + 1) * (x >> 12) + ((u >> 8) & 4095);
            while x < LOW {
                x = (x << 8) | u32::from(src[pos]);
                pos += 1;
            }
        }
    }
    assert_eq!(x, LOW);
    &src[pos..]
}

impl Decoder {
    pub fn load(&mut self, file: &[u8], f: &Frame) {
        #[cfg(feature = "pitch")]
        {
            self.pitched = false;
        }
        #[cfg(all(feature = "prepack", target_os = "none"))]
        if pack::try_load(self, file, f) {
            return;
        }
        let src = f.bytes(file);
        let n = f.m * f.stride();
        let width = if cfg!(feature = "qpu") { 8192 } else { 32768 };
        let src = stream_rows(
            src,
            &mut self.codes[..f.m * f.k],
            &mut self.table,
            width,
            width,
            Some(f),
        );
        let src = stream(src, &mut self.lo[..n], &mut self.table);
        let src = stream(src, &mut self.hi[..n], &mut self.table);
        assert!(src.is_empty());
    }

    #[cfg(feature = "pitch")]
    pub fn load_pitched(&mut self, file: &[u8], f: &Frame) {
        assert!(f.k == 4096 && f.m <= 1280 && f.g != 0);
        self.pitched = true;
        #[cfg(all(feature = "prepack", target_os = "none"))]
        if pack::try_load(self, file, f) {
            return;
        }
        let n = f.m * f.stride();
        let src = stream_rows(
            f.bytes(file),
            &mut self.codes[..f.m * CODE_PITCH],
            &mut self.table,
            f.k,
            CODE_PITCH,
            Some(f),
        );
        let src = stream(src, &mut self.lo[..n], &mut self.table);
        let src = stream(src, &mut self.hi[..n], &mut self.table);
        assert!(src.is_empty());
    }

    #[cfg(feature = "pitch")]
    pub fn audit_pitched(&mut self, file: &[u8], f: &Frame) -> bool {
        self.load_pitched(file, f);
        self.inspect_pitched(f)
    }

    #[cfg(feature = "pitch")]
    fn inspect_pitched(&self, f: &Frame) -> bool {
        let mut h = 0;
        for row in self.codes[..f.m * CODE_PITCH].chunks_exact(CODE_PITCH) {
            h = crc32(h, &row[..f.k]);
        }
        let n = f.m * f.stride();
        crc32(crc32(h, &self.lo[..n]), &self.hi[..n]) == f.decoded
    }

    #[inline(always)]
    pub fn scale(&self, i: usize) -> f32 {
        from_bf(u16::from_le_bytes([self.lo[i], self.hi[i]])) / 7.0
    }

    #[cfg(any(feature = "prepack", all(target_os = "none", feature = "rans-probe")))]
    pub fn inspect(&self, f: &Frame) -> bool {
        if self.pitched {
            return self.inspect_pitched(f);
        }
        let n = f.m * f.stride();
        let h = crc32(0, &self.codes[..f.m * f.k]);
        crc32(crc32(h, &self.lo[..n]), &self.hi[..n]) == f.decoded
    }

    pub fn audit(&mut self, file: &[u8], f: &Frame) -> bool {
        let crc = if f.g == 0 {
            crc32(0, f.bytes(file))
        } else {
            self.load(file, f);
            let n = f.m * f.stride();
            let h = crc32(0, &self.codes[..f.m * f.k]);
            crc32(crc32(h, &self.lo[..n]), &self.hi[..n])
        };
        crc == f.decoded
    }
}

pub fn from_bf(x: u16) -> f32 {
    f32::from_bits(u32::from(x) << 16)
}
pub fn to_bf(x: f32) -> u16 {
    let b = x.to_bits();
    ((b + 0x7fff + ((b >> 16) & 1)) >> 16) as u16
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn crc() {
        assert_eq!(crc32(crc32(0, b"1234"), b"56789"), 0xcbf43926);
        #[cfg(feature = "verify-arm")]
        assert!(check_crc_lines());
    }
    #[test]
    fn crc_splits_and_alignment() {
        let bytes: [u8; 1031] = core::array::from_fn(|i| ((i * 47 + i / 3) % 256) as u8);
        for start in 0..8 {
            for end in [start, start + 1, start + 7, 64, 256, 1029, 1030, 1031] {
                let slice = &bytes[start..end];
                let expected = crc_byte(0x87123456, slice);
                for i in 0..=slice.len() {
                    assert_eq!(crc32(crc32(0x87123456, &slice[..i]), &slice[i..]), expected);
                }
            }
        }
    }
    #[test]
    fn rans_raw_and_full_freq() {
        let mut t = [0; PROB];
        let mut v = [0; 4];
        assert_eq!(stream(&[0, 0, 1, 2, 3, 4, 7], &mut v, &mut t), &[7]);
        assert_eq!(v, [1, 2, 3, 4]);
        assert_eq!(
            stream(&[1, 0, 8, 0, 16, 0, 0, 128, 0, 9], &mut v, &mut t),
            &[9]
        );
        assert_eq!(v, [8; 4]);
    }
    #[test]
    fn pitched_raw_and_rans_leave_gaps_untouched() {
        let mut t = [0; PROB];
        let mut buf = [99; 12];
        let tail = stream_rows(
            &[0, 0, 1, 2, 3, 4, 5, 6, 7, 8],
            &mut buf,
            &mut t,
            2,
            4,
            None,
        );
        assert_eq!(buf, [1, 2, 99, 99, 3, 4, 99, 99, 5, 6, 99, 99]);
        assert_eq!(tail, [7, 8]);
        let tail = stream_rows(
            &[1, 0, 23, 0, 16, 0, 0, 128, 0, 10],
            &mut buf,
            &mut t,
            2,
            4,
            None,
        );
        assert_eq!(buf, [23, 23, 99, 99, 23, 23, 99, 99, 23, 23, 99, 99]);
        assert_eq!(tail, [10]);
    }

    #[test]
    fn bf16_ties_to_even() {
        for (v, b) in [(0x3f80_8000, 0x3f80), (0xbf81_8000, 0xbf82)] {
            assert_eq!(to_bf(f32::from_bits(v)), b);
        }
    }
}

#[cfg(all(target_os = "none", feature = "dual-rans"))]
#[path = "rans_pair.rs"]
mod pair;
