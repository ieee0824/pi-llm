//! In-place QW41 layout conversion. Every 64 rows form four adjacent
//! SIMD vectors. Each 32-column group has four 256B words followed by
//! one 256B plane of scales. The file on disk stays QW41.
use crate::{
    net::{D, F, KV, VOCAB},
    MODEL_LEN,
};

#[cfg(feature = "qwen-plane")]
pub(crate) const fn panel_width(rows: usize, k: usize) -> usize {
    if cfg!(feature = "qwen-row192")
        && (matches!((rows, k), (F, D))
            || (!cfg!(feature = "qwen-row-up") && matches!((rows, k), (D, F))))
    {
        192
    } else if cfg!(feature = "qwen-row-wide") && rows == F && k == D {
        1536
    } else if cfg!(feature = "qwen-plane-qkv") && rows == D + 2 * KV && k == D {
        1152
    } else if cfg!(feature = "qwen-three") && rows == F && k == D {
        576
    } else if cfg!(feature = "qwen-six") && rows == F && k == D {
        1152
    } else {
        768
    }
}
#[cfg(feature = "qwen-plane")]
pub(crate) const fn panel_rows(rows: usize, k: usize) -> usize {
    match (rows, k) {
        (VOCAB, D) => VOCAB / 3840 * 3840,
        (r, D) if cfg!(feature = "qwen-plane-qkv") && r == D + 2 * KV => r,
        (D, D) if cfg!(feature = "qwen-plane-o") => 768,
        // The 192-row variant still retires four vectors together.
        // Do not absorb the 256-row gate/up or 128-row down tails.
        (F, D) | (D, F) if cfg!(feature = "qwen-row192") => rows / 768 * 768,
        (F, D) | (D, F) => rows / panel_width(rows, k) * panel_width(rows, k),
        _ => 0,
    }
}
const SCALE_BYTES: usize = VOCAB * D / 8;
const STRIP: usize = 64;
const TILE: usize = STRIP * F / 2;

#[repr(C)]
pub(crate) struct Scratch {
    scales: [u8; SCALE_BYTES],
    tile: [u8; TILE],
}

// Pair the scale planes without changing the size of a strip. Each
// pair retains 64 bits. The first word holds the two inference scales,
// the second word stores the tails needed only for a future RAM handoff.
// All QW41 C scales round to finite, normal FP16. Ties round away from
// zero. Numeric inference is approximate, byte recovery is exact.
#[cfg(any(feature = "qwen-half", feature = "qwen-factors"))]
pub(crate) fn split_scale(bits: u32) -> (u16, u16) {
    let u = bits.wrapping_add(0x1000);
    let mag = (u >> 13).wrapping_sub(112 << 10) & 0x7fff;
    (
        ((u >> 16) & 0x8000 | mag) as u16,
        ((u & 0x1fff) | ((u >> 15) & 0xe000)) as u16,
    )
}

#[cfg(feature = "qwen-half")]
fn join_scale(hi: u16, lo: u16) -> u32 {
    let h = hi as u32;
    let l = lo as u32;
    let body = (((h & 0x7fff) << 13) + (112 << 23)) & 0x0fff_e000;
    let u = ((h & 0x8000) << 16) | ((l & 0xe000) << 15) | body | (l & 0x1fff);
    u.wrapping_sub(0x1000)
}

#[cfg(any(feature = "qwen-half", feature = "qwen-factors"))]
pub(crate) fn expand(hi: u16) -> f32 {
    let h = hi as u32;
    let mag = h & 0x7fff;
    if mag == 0 {
        return f32::from_bits(h << 16);
    }
    f32::from_bits((h & 0x8000) << 16 | ((mag << 13) + (112 << 23)))
}

#[cfg(feature = "qwen-half")]
fn pair_scales(data: &mut [u8], reverse: bool) {
    assert_eq!(data.len() % 8, 0);
    for p in data.chunks_exact_mut(8) {
        let (a, b) = p.split_at_mut(4);
        if reverse {
            let x = join_scale(
                u16::from_le_bytes([a[0], a[1]]),
                u16::from_le_bytes([b[0], b[1]]),
            );
            let y = join_scale(
                u16::from_le_bytes([a[2], a[3]]),
                u16::from_le_bytes([b[2], b[3]]),
            );
            a.copy_from_slice(&x.to_le_bytes());
            b.copy_from_slice(&y.to_le_bytes());
        } else {
            let (s, t) = split_scale(u32::from_le_bytes(a.try_into().unwrap()));
            let (u, v) = split_scale(u32::from_le_bytes(b.try_into().unwrap()));
            a[..2].copy_from_slice(&s.to_le_bytes());
            a[2..].copy_from_slice(&u.to_le_bytes());
            b[..2].copy_from_slice(&t.to_le_bytes());
            b[2..].copy_from_slice(&v.to_le_bytes());
        }
    }
}

#[cfg(feature = "qwen-weave")]
pub(crate) const WOVEN: usize = VOCAB / 3840 * 3840;
impl Scratch {
    #[cfg(feature = "qwen-weave")]
    fn weave(&mut self, data: &mut [u8], reverse: bool) {
        const LEN: usize = 192 * D * 5 / 8;
        const _: () = assert!(LEN <= TILE && WOVEN % 192 == 0);
        for tile in data[..WOVEN * D * 5 / 8].chunks_exact_mut(LEN) {
            self.tile[..LEN].copy_from_slice(tile);
            for i in 0..D / 32 * 5 {
                for j in 0..3 {
                    let old = (j * (D / 32 * 5) + i) * 256;
                    let new = (i * 3 + j) * 256;
                    let (from, to) = if reverse { (new, old) } else { (old, new) };
                    tile[to..to + 256].copy_from_slice(&self.tile[from..from + 256]);
                }
            }
            crate::service();
        }
    }

    fn matrix(&mut self, data: &mut [u8], cols: usize, reverse: bool) {
        // On expansion collect the scale plane before overwriting it,
        // then work backwards. On contraction visit strips forwards.
        let groups = cols / 32;
        let pitch = STRIP * cols / 2;
        let count = data.len() / (pitch + pitch / 4);
        let split = count * pitch;
        assert_eq!(data.len(), split + split / 4);
        let scales = &mut self.scales[..split / 4];
        if !reverse {
            for (d, s) in scales.chunks_mut(65536).zip(data[split..].chunks(65536)) {
                d.copy_from_slice(s);
                #[cfg(feature = "qwen-half")]
                pair_scales(d, false);
                crate::service();
            }
        }
        let tile = &mut self.tile[..pitch];
        for pass in 0..count {
            if pass % 4 == 0 {
                crate::service();
            }
            let block = if reverse { pass } else { count - 1 - pass };
            let original = block * pitch;
            let packed = original + original / 4;
            if !reverse {
                tile.copy_from_slice(&data[original..original + pitch]);
            }
            for g in 0..groups {
                let group = &mut data[packed + g * 1280..][..1280];
                for worker in 0..4 {
                    for word in 0..4 {
                        let i = (worker * groups * 4 + g * 4 + word) * 64;
                        let j = (word * 4 + worker) * 64;
                        if reverse {
                            tile[i..i + 64].copy_from_slice(&group[j..j + 64]);
                        } else {
                            group[j..j + 64].copy_from_slice(&tile[i..i + 64]);
                        }
                    }
                }
                for row in 0..STRIP {
                    let i = ((block * STRIP + row) * groups + g) * 4;
                    let j = 1024 + row * 4;
                    if reverse {
                        scales[i..i + 4].copy_from_slice(&group[j..j + 4]);
                    } else {
                        group[j..j + 4].copy_from_slice(&scales[i..i + 4]);
                    }
                }
            }
            if reverse {
                data[original..original + pitch].copy_from_slice(tile);
            }
        }
        if reverse {
            for (d, s) in data[split..].chunks_mut(65536).zip(scales.chunks(65536)) {
                d.copy_from_slice(s);
                #[cfg(feature = "qwen-half")]
                pair_scales(d, true);
                crate::service();
            }
        }
    }

    // This is an independent permutation of 256-byte fragments.
    // The scale scratch is available once the old conversion has finished.
    #[cfg(feature = "qwen-plane")]
    fn panels(&mut self, data: &mut [u8], cols: usize, reverse: bool) {
        let size = cols * 5 / 8;
        let prefix = panel_rows(data.len() / size, cols);
        let pitch = panel_width(data.len() / size, cols);
        // Interleave four groups per 192-row slot. A complete set of
        // four slots is now the minimum independently addressable panel.
        let linear = cfg!(feature = "qwen-row-linear") && pitch == 192;
        let width = if linear { 768 } else { pitch };
        let len = width * size;
        let ng = cols / 32;
        assert!(!linear || ng % 4 == 0);
        for p in data[..prefix * size].chunks_exact_mut(len) {
            self.scales[..len].copy_from_slice(p);
            for group in 0..ng {
                if group % 16 == 0 {
                    crate::service()
                }
                for plane in 0..5 {
                    for i in 0..width / 64 {
                        let old = ((i * ng + group) * 5 + plane) * 256;
                        let new = if linear {
                            let g = ((group / 4) * 4 + i / 3) * 4 + group % 4;
                            ((g * 5 + plane) * 3 + i % 3) * 256
                        } else {
                            ((group * 5 + plane) * (width / 64) + i) * 256
                        };
                        let (a, b) = if reverse { (new, old) } else { (old, new) };
                        p[b..b + 256].copy_from_slice(&self.scales[a..a + 256]);
                    }
                }
            }
        }
    }
    fn layout(&mut self, data: &mut [u8], cols: usize, reverse: bool) {
        #[cfg(feature = "qwen-plane")]
        if reverse {
            self.panels(data, cols, true)
        }
        self.matrix(data, cols, reverse);
        #[cfg(feature = "qwen-plane")]
        if !reverse {
            self.panels(data, cols, false)
        }
    }

    pub(crate) fn convert(&mut self, file: &mut [u8], reverse: bool) {
        assert_eq!(file.len(), MODEL_LEN);
        let emb = VOCAB * D * 5 / 8;
        #[cfg(feature = "qwen-weave")]
        if reverse {
            self.weave(&mut file[64..64 + emb], true)
        }
        self.layout(&mut file[64..64 + emb], D, reverse);
        #[cfg(feature = "qwen-weave")]
        if !reverse {
            self.weave(&mut file[64..64 + emb], false)
        }
        let mut pos = 64 + emb + 4 * D;
        for _ in 0..24 {
            pos += 4 * (3 * D + 2 * KV);
            for (m, k) in [(D + 2 * KV, D), (D, D), (F, D), (F, D), (D, F)] {
                let size = m * k * 5 / 8;
                self.layout(&mut file[pos..pos + size], k, reverse);
                pos += size;
            }
        }
        assert_eq!(pos, file.len());
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    fn scratch() -> Box<Scratch> {
        let mut buf = Box::<Scratch>::new_uninit();
        unsafe {
            buf.as_mut_ptr().write_bytes(0, 1);
            buf.assume_init()
        }
    }
    #[test]
    fn strip_mapping() {
        let mut scratch = scratch();
        for k in [D, F] {
            let mut data = (0..(192 * k * 5 / 8))
                .map(|i| (i.wrapping_mul(7919).wrapping_add(i / 191) + i / 43) as u8)
                .collect::<Vec<_>>();
            let old = data.clone();
            scratch.matrix(&mut data, k, false);
            for r in 0..192 {
                for g in 0..k / 32 {
                    let off = (r / 64 * k / 32 + g) * 1280 + (r % 64) * 4;
                    #[cfg(not(feature = "qwen-half"))]
                    let ref_s = 192 * k / 2 + (r * k / 32 + g) * 4;
                    #[cfg(not(feature = "qwen-half"))]
                    assert_eq!(&data[off + 1024..off + 1028], &old[ref_s..ref_s + 4]);
                    for w in 0..4 {
                        let ref_w = r / 16 * k * 8 + g * 256 + w * 64 + r % 16 * 4;
                        let pos = off + w * 256;
                        assert_eq!(&data[pos..pos + 4], &old[ref_w..ref_w + 4]);
                    }
                }
            }
            scratch.matrix(&mut data, k, true);
            assert_eq!(old, data);
        }
    }

    #[cfg(feature = "qwen-row192")]
    #[test]
    fn ffn_rows_keep_the_qw41_order_and_raw_suffix() {
        let mut scratch = scratch();
        for (m, k, end) in [(F, D, 4608), (D, F, 768)] {
            assert_eq!(panel_rows(m, k), end);
            let down = cfg!(feature = "qwen-row-up") && k == F;
            assert_eq!(panel_width(m, k), if down { 768 } else { 192 });
            let mut data = vec![0u8; m * k * 5 / 8];
            // Distinguish adjacent words, lanes, scales and panels even
            // when a test is run without access to the real model.
            for (i, word) in data[..m * k / 2].chunks_exact_mut(4).enumerate() {
                word.copy_from_slice(&(i as u32).wrapping_mul(0x912a_57ed).to_le_bytes());
            }
            for (i, s) in data[m * k / 2..].chunks_exact_mut(4).enumerate() {
                s.copy_from_slice(&((i + 1) as f32).to_le_bytes());
            }
            let original = data.clone();
            scratch.layout(&mut data, k, false);
            let matrix = crate::accel::Matrix::read(&mut &data[..], m, k);
            let mut row = vec![0f32; k];
            for r in 0..m {
                matrix.extract(r, &mut row);
                for (c, got) in row.iter().enumerate() {
                    let word = r / 16 * k * 8 + c / 8 * 64 + r % 16 * 4;
                    let bits = original[word + c % 4] >> (4 * (c / 4 % 2)) & 15;
                    let scale = (r * (k / 32) + c / 32 + 1) as f32;
                    let want = (bits as f32 - 8.) * scale;
                    assert_eq!(got.to_bits(), want.to_bits(), "{m}x{k} row {r} col {c}");
                }
            }
            scratch.layout(&mut data, k, true);
            assert!(data == original);
        }
    }
    #[test]
    #[cfg(feature = "qwen-half")]
    fn half_recovery() {
        for exp in 113..=141 {
            for frac in [0u32, 1, 0xfff, 0x1000, 0x1001, 0x1fff, 0x7fffff] {
                for sign in [0, 1 << 31] {
                    let bits = sign | (exp << 23) | frac;
                    let (head, tail) = split_scale(bits);
                    assert_eq!(join_scale(head, tail), bits);
                    assert_eq!(expand(head).to_bits(), (bits + 0x1000) & !0x1fff);
                }
            }
        }
    }
    #[test]
    fn model_round_trip() {
        let Some(path) = std::env::var_os("QWEN_VERIFY_MODEL") else {
            return;
        };
        let original = std::fs::read(path).unwrap();
        let mut work = original.clone();
        // The live KV data will have changed completely before a warm
        // handoff. No value from the forward pass can be assumed present.
        let mut storage = Box::<crate::net::Network>::new_uninit();
        unsafe {
            storage.as_mut_ptr().write_bytes(0, 1);
        }
        let mut net = unsafe { storage.assume_init() };
        net.reorder_model(&mut work, false);
        assert!(original != work);
        // Read the reordered embedding via the actual inference path
        // and compare to direct decoding in the original QW41 layout.
        let embed = crate::accel::Matrix::read(&mut &work[64..], VOCAB, D);
        let mut dst = [0f32; D];
        for r in [
            0,
            63,
            64,
            127,
            128,
            191,
            192,
            767,
            768,
            10007,
            VOCAB - 2177,
            VOCAB - 2176,
            VOCAB - 1,
        ] {
            embed.extract(r, &mut dst);
            for (j, v) in dst.iter().enumerate() {
                let pos = 64 + r / 16 * D * 8 + j / 8 * 64 + r % 16 * 4 + j % 4;
                let code = (original[pos] >> (j / 4 % 2 * 4)) & 15;
                let off = 64 + VOCAB * D / 2 + (r * (D / 32) + j / 32) * 4;
                let scale = f32::from_bits(crate::sfm::u32at(&original, off));
                #[cfg(feature = "qwen-half")]
                let scale = expand(split_scale(scale.to_bits()).0);
                let want = scale * (code as i32 - 8) as f32;
                assert_eq!(v.to_bits(), want.to_bits(), "row {r}, column {j}");
            }
        }
        net.poison_cache();
        net.reorder_model(&mut work, true);
        assert!(original == work);
    }
}
