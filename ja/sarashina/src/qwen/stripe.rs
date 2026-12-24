//! In-place QW41 layout conversion. Every 64 rows form four adjacent
//! SIMD vectors. Each 32-column group has four 256B words followed by
//! one 256B plane of unmodified FP32 scales. The file on disk stays QW41.
use crate::{
    net::{D, F, KV, VOCAB},
    MODEL_LEN,
};

const SCALE_BYTES: usize = VOCAB * D / 8;
const STRIP: usize = 64;
const TILE: usize = STRIP * F / 2;

#[repr(C)]
pub(crate) struct Scratch {
    scales: [u8; SCALE_BYTES],
    tile: [u8; TILE],
}

impl Scratch {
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
                crate::service();
            }
        }
    }

    pub(crate) fn convert(&mut self, file: &mut [u8], reverse: bool) {
        assert_eq!(file.len(), MODEL_LEN);
        let emb = VOCAB * D * 5 / 8;
        self.matrix(&mut file[64..64 + emb], D, reverse);
        let mut pos = 64 + emb + 4 * D;
        for _ in 0..24 {
            pos += 4 * (3 * D + 2 * KV);
            for (m, k) in [(D + 2 * KV, D), (D, D), (F, D), (F, D), (D, F)] {
                let size = m * k * 5 / 8;
                self.matrix(&mut file[pos..pos + size], k, reverse);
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
                    let ref_s = 192 * k / 2 + (r * k / 32 + g) * 4;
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
        for r in [0, 63, 64, 127, 128, 10007, VOCAB - 1] {
            embed.extract(r, &mut dst);
            for (j, v) in dst.iter().enumerate() {
                let pos = 64 + r / 16 * D * 8 + j / 8 * 64 + r % 16 * 4 + j % 4;
                let code = (original[pos] >> (j / 4 % 2 * 4)) & 15;
                let off = 64 + VOCAB * D / 2 + (r * (D / 32) + j / 32) * 4;
                let scale = f32::from_bits(crate::sfm::u32at(&original, off));
                let want = scale * (code as i32 - 8) as f32;
                assert_eq!(v.to_bits(), want.to_bits(), "row {r}, column {j}");
            }
        }
        net.poison_cache();
        net.reorder_model(&mut work, true);
        assert!(original == work);
    }
}
