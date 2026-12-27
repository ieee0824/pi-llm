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

// Only the 195 complete embedding panels. The 192 rows chosen by the
// search index share no common base, so each row should walk a short
// stride. The four vectors of a dense pass still advance linearly.
#[cfg(feature = "qwen-lex")]
pub(crate) const fn lexical_word(row: usize, g: usize, plane: usize) -> usize {
    let stream = row / 768 * 192 + row % 192;
    ((stream * (D / 32) + g) * 5 + plane) * 4 + row % 768 / 192
}

// Each source panel contains twelve strips of 64 rows. Combine the same
// row in strips 0,3,6,9 (then 1,4,7,10 and 2,5,8,11) into four slots.
// Every slot contains the same original 32 bits in both directions.
#[cfg(feature = "qwen-lex-words")]
fn lexical_panel(dst: &mut [u8], src: &[u8], reverse: bool) -> bool {
    const WORDS: usize = D / 32 * 5;
    const STRIDE: usize = 192 * WORDS;
    const LANES: usize = if cfg!(feature = "qwen-lex-tile") {
        8
    } else {
        1
    };
    const COLS: usize = if cfg!(feature = "qwen-lex-tile") {
        8
    } else {
        WORDS
    };
    assert_eq!(src.len(), STRIDE * 16);
    assert_eq!(dst.len(), src.len());
    // SAFETY: All u32 patterns are valid, the byte arrays are initialized
    // and disjoint, and align_to handles unaligned edges. No writes before
    // finding out that the entire panel can be traversed as words.
    let (a, src, b) = unsafe { src.align_to::<u32>() };
    let (c, dst, d) = unsafe { dst.align_to_mut::<u32>() };
    if !(a.is_empty() && b.is_empty() && c.is_empty() && d.is_empty()) {
        return false;
    }
    for first in (0..192).step_by(LANES) {
        if first % 16 == 0 {
            crate::service();
        }
        for col in (0..WORDS).step_by(COLS) {
            for lane in first..first + LANES {
                for w in col..(col + COLS).min(WORDS) {
                    let a = (lane / 64 * WORDS + w) * 64 + lane % 64;
                    let b = (lane * WORDS + w) * 4;
                    for slot in 0..4 {
                        let lo = a + slot * STRIDE;
                        let hi = b + slot;
                        if reverse {
                            dst[lo] = src[hi];
                        } else {
                            dst[hi] = src[lo];
                        }
                    }
                }
            }
        }
    }
    true
}

// For gate and up only, choose how many adjacent workers are interleaved.
// One physical panel is always addressable in isolation, including prefill.
#[cfg(feature = "qwen-cluster")]
pub(crate) const CLUSTER: usize = {
    let widths = [
        (1, cfg!(feature = "qwen-cluster1")),
        (2, cfg!(feature = "qwen-cluster2")),
        (3, cfg!(feature = "qwen-cluster3")),
        (4, cfg!(feature = "qwen-cluster4")),
        (6, cfg!(feature = "qwen-cluster6")),
        (12, cfg!(feature = "qwen-cluster12")),
    ];
    let mut idx = 0;
    let mut chosen = 0;
    while idx < widths.len() {
        if widths[idx].1 {
            assert!(chosen == 0, "choose one cluster width");
            chosen = widths[idx].0;
        }
        idx += 1;
    }
    assert!(chosen > 0, "specify the cluster width");
    chosen
};

#[cfg(feature = "qwen-cluster")]
pub(crate) fn cluster_word(row: usize, group: usize, plane: usize) -> usize {
    const VECTORS: usize = D / 32 * 5 * 8;
    let worker = row % 192 / 16;
    let slot = row % 1536 / 192;
    let run = (row / 1536 * 12 + worker / CLUSTER * CLUSTER) * VECTORS;
    let word = (group * 5 + plane) * 8 + slot;
    (run + word * CLUSTER + worker % CLUSTER) * 16 + row % 16
}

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
        #[cfg(feature = "qwen-lex")]
        let vocab = cols == D && data.len() == VOCAB * D * 5 / 8;
        for p in data[..prefix * size].chunks_exact_mut(len) {
            self.scales[..len].copy_from_slice(p);
            #[cfg(feature = "qwen-lex")]
            if vocab {
                assert!(width == 768 && prefix == 149760);
                #[cfg(feature = "qwen-lex-words")]
                if lexical_panel(p, &self.scales[..len], reverse) {
                    continue;
                }
                // Use checked four-byte chunks in the ordinary conversion
                // scratch. This does not extend its lifetime into decode.
                let dst = p.as_chunks_mut::<4>().0;
                let src = self.scales[..len].as_chunks::<4>().0;
                for lane in 0..192 {
                    if lane % 16 == 0 {
                        crate::service();
                    }
                    for g in 0..ng {
                        for word in 0..5 {
                            for slot in 0..4 {
                                let row = lane + 192 * slot;
                                let old = ((row / 64 * ng + g) * 5 + word) * 64 + row % 64;
                                let new = lexical_word(row, g, word);
                                let (a, b) = if reverse { (new, old) } else { (old, new) };
                                dst[b] = src[a];
                            }
                        }
                    }
                }
                continue;
            }
            for group in 0..ng {
                if group % 16 == 0 {
                    crate::service()
                }
                for plane in 0..5 {
                    #[cfg(feature = "qwen-cluster")]
                    if width == 1536 && cols == D {
                        for row in (0..width).step_by(16) {
                            let old = ((row / 64 * ng + group) * 5 + plane) * 256 + row % 64 * 4;
                            let new = cluster_word(row, group, plane) * 4;
                            let (a, b) = if reverse { (new, old) } else { (old, new) };
                            p[b..b + 64].copy_from_slice(&self.scales[a..a + 64]);
                        }
                        continue;
                    }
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
    #[cfg(feature = "qwen-lex-words")]
    fn lexical_alignment_and_tail() {
        const LEN: usize = 768 * D * 5 / 8;
        let mut data = vec![0u8; LEN + 16];
        let mut packed = vec![0x5a; LEN + 16];
        let mut restored = vec![0xa5; LEN + 16];
        let offset = |x: &[u8]| 4 + x.as_ptr().align_offset(4);
        let (s, d, b) = (offset(&data), offset(&packed), offset(&restored));
        for (i, word) in data[s..s + LEN].chunks_exact_mut(4).enumerate() {
            word.copy_from_slice(&(i as u32).wrapping_mul(0x9e37_79b9).to_le_bytes());
        }
        for x in 0..4 {
            for y in 0..4 {
                if x == 0 && y == 0 {
                    continue;
                }
                for reverse in [false, true] {
                    assert!(!lexical_panel(
                        &mut packed[d + y..][..LEN],
                        &data[s + x..][..LEN],
                        reverse
                    ));
                }
            }
        }
        assert!(packed.iter().all(|&v| v == 0x5a));
        assert!(lexical_panel(
            &mut packed[d..][..LEN],
            &data[s..][..LEN],
            false
        ));
        for r in 0..768 {
            for g in 0..28 {
                for w in 0..5 {
                    let orig = 4 * ((r / 64 * 28 + g) * 5 * 64 + w * 64 + r % 64);
                    let addr = 4 * lexical_word(r, g, w);
                    assert_eq!(&packed[d + addr..][..4], &data[s + orig..][..4]);
                }
            }
        }
        assert!(lexical_panel(
            &mut restored[b..][..LEN],
            &packed[d..][..LEN],
            true
        ));
        assert_eq!(restored[b..][..LEN], data[s..][..LEN]);
        for (slice, start, marker) in [(&packed, d, 0x5a), (&restored, b, 0xa5)] {
            assert!(slice[..start]
                .iter()
                .chain(&slice[start + LEN..])
                .all(|&v| v == marker));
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

    #[cfg(feature = "qwen-cluster")]
    #[test]
    fn every_wide_word_and_native_tail_round_trip() {
        let mut scratch = scratch();
        let mut data = (0..F * D * 5 / 8 / 4)
            .flat_map(|j| (j as u32).to_le_bytes())
            .collect::<Vec<_>>();
        let old = data.clone();
        scratch.layout(&mut data, D, false);
        assert_eq!(panel_rows(F, D), 4608);
        let mut seen = vec![false; data.len() / 4];
        for row in 0..F {
            for g in 0..D / 32 {
                for plane in 0..5 {
                    let direct = if plane == 4 {
                        F * D / 8 + row * (D / 32) + g
                    } else {
                        (row / 16 * D / 32 + g) * 64 + plane * 16 + row % 16
                    };
                    let at = if row < 4608 {
                        cluster_word(row, g, plane)
                    } else {
                        ((row / 64 * D / 32 + g) * 5 + plane) * 64 + row % 64
                    };
                    assert!(!seen[at]);
                    seen[at] = true;
                    assert_eq!(&data[at * 4..at * 4 + 4], &(direct as u32).to_le_bytes());
                }
            }
        }
        assert!(seen.iter().all(|v| *v));
        scratch.layout(&mut data, D, true);
        assert_eq!(data, old);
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
        #[cfg(feature = "qwen-lex")]
        {
            // Independent of lexical_word: visit the complete physical
            // stream, pairing each word with its original storage location.
            let mut at = 64;
            for panel in (0..149760).step_by(768) {
                for local in 0..192 {
                    for g in 0..28 {
                        for w in 0..5 {
                            for slot in 0..4 {
                                let r = panel + local + 192 * slot;
                                let source = if w == 4 {
                                    64 + VOCAB * D / 2 + (r * 28 + g) * 4
                                } else {
                                    64 + (r / 16 * 112 + 4 * g + w) * 64 + 4 * (r % 16)
                                };
                                assert_eq!(64 + 4 * lexical_word(r, g, w), at);
                                assert_eq!(&work[at..at + 4], &original[source..source + 4]);
                                at += 4;
                            }
                        }
                    }
                }
            }
            assert_eq!(at, 64 + 149760 * 560);
        }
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
