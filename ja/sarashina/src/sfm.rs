//! The SFM2 file stays at its boot address. Each decoder holds one frame.
//! The index is generated from that exact file by zero-pack.
use crate::{FRAMES, MODEL_CRC, MODEL_LEN};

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

pub(crate) fn crc32(seed: u32, b: &[u8]) -> u32 {
    let mut x = !seed;
    for &v in b {
        x = CRC[((x as u8) ^ v) as usize] ^ (x >> 8);
    }
    !x
}

pub fn validate(file: &[u8]) -> Result<(), &'static str> {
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

#[cfg_attr(feature = "qpu", repr(C, align(64)))]
pub struct Decoder {
    table: [u32; PROB],
    pub codes: [u8; MAX_CODES],
    lo: [u8; MAX_PEAKS],
    hi: [u8; MAX_PEAKS],
}

// Each lookup entry is (frequency-1):12 | (slot-start):12 | symbol:8.
// The start is implicit because SFM encodes bins in cumulative order.
fn stream<'a>(mut src: &'a [u8], out: &mut [u8], table: &mut [u32; PROB]) -> &'a [u8] {
    let count = u16::from_le_bytes([src[0], src[1]]) as usize;
    src = &src[2..];
    if count == 0 {
        out.copy_from_slice(&src[..out.len()]);
        return &src[out.len()..];
    }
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
    let mut x = u32at(src, 0);
    assert!((LOW..LOW << 8).contains(&x));
    src = &src[4..];
    let mut pos = 0;
    #[cfg(all(target_os = "none", feature = "qpu"))]
    let fast = crate::accel::fast();
    for strip in out.chunks_mut(if cfg!(feature = "qpu") { 8192 } else { 32768 }) {
        crate::service();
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
                let result = unsafe { sara_decode4(x, p, strip.as_mut_ptr(), table.as_ptr(), n) };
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
        let src = f.bytes(file);
        let n = f.m * f.stride();
        let src = stream(src, &mut self.codes[..f.m * f.k], &mut self.table);
        let src = stream(src, &mut self.lo[..n], &mut self.table);
        let src = stream(src, &mut self.hi[..n], &mut self.table);
        assert!(src.is_empty());
    }

    #[inline(always)]
    pub fn scale(&self, i: usize) -> f32 {
        from_bf(u16::from_le_bytes([self.lo[i], self.hi[i]])) / 7.0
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
    fn bf16_ties_to_even() {
        for (v, b) in [(0x3f80_8000, 0x3f80), (0xbf81_8000, 0xbf82)] {
            assert_eq!(to_bf(f32::from_bits(v)), b);
        }
    }
}
