//! Temporary FP16 table for the main down-projection panels only.
//! The firmware can always re-export the exact QW41 bytes, including
//! the original scales. Prefill and scalar inference never use this table.
use super::Matrix;
use crate::net::{D, F, KV, VOCAB};
use crate::sfm::stripe::{expand, split_scale};

const M: usize = 768;
const L: usize = 24;
const GROUPS: usize = F / 32;
const WORDS: usize = M * GROUPS / 2;
const FIRST: usize = 64 + VOCAB * D * 5 / 8 + D * 4;
const STRIDE: usize = (3 * D + 2 * KV) * 4 + ((2 * D + 2 * KV) * D + 3 * F * D) * 5 / 8;
const _: () = assert!(FIRST + STRIDE * L == crate::MODEL_LEN);
const _: () = assert!(WORDS * L * 4 == 5_603_328);

#[cfg(target_os = "none")]
extern "C" {
    fn hal_q_factors(on: u32);
    fn hal_q_factor_uses() -> u32;
    fn hal_q_factor_bind(layer: u32, codes: *const u8, table: *const u32);
    fn hal_map_weights(bytes: u32) -> i32;
}

#[cfg(target_os = "none")]
pub(crate) fn enable(on: bool) {
    unsafe { hal_q_factors(on as u32) }
}

fn build(
    file: &[u8],
    out: &mut [u32],
    mut bind: impl FnMut(usize, *const u8, *const u32),
) -> Result<(), u32> {
    if file.len() != crate::MODEL_LEN || out.len() != L * WORDS {
        return Err(27);
    }
    for (layer, table) in out.chunks_exact_mut(WORDS).enumerate() {
        let end = FIRST + (layer + 1) * STRIDE;
        let data = &file[end - F * D * 5 / 8..end];
        let down = Matrix::read(&mut &data[..], D, F);
        if down.pitch != M || down.panel != M {
            return Err(27);
        }
        for g in 0..GROUPS {
            if g % 16 == 0 {
                crate::service()
            }
            let scale = &down.scales[(g * 5 + 4) * M..][..M];
            let target = &mut table[g * M / 2..][..M / 2];
            // Two consecutive slots at the same worker and SIMD lane.
            for (i, word) in target.iter_mut().enumerate() {
                let r = (i / 192) * 384 + i % 192;
                let mut pair = 0;
                for p in 0..2 {
                    let bits = scale[r + p * 192].to_bits();
                    let exp = (bits.wrapping_add(4096) >> 23) & 255;
                    if !(113..=142).contains(&exp) {
                        return Err(27);
                    }
                    pair |= (split_scale(bits).0 as u32) << (p * 16);
                }
                *word = pair;
            }
        }
        bind(layer, data.as_ptr(), table.as_ptr());
    }
    Ok(())
}

#[cfg(target_os = "none")]
pub(super) fn check(
    file: &[u8],
    down: Matrix<'_>,
    x: &[f32],
    y: &mut [f32],
    worst: &mut f32,
) -> Result<(), u32> {
    // No IRQs, one owner on the board. Upper memory is mapped at most
    // once per boot, after the ARM allocation has been checked by HAL.
    // The immutable code image used by a warm reboot ends at 384 MiB.
    static mut MAPPED: bool = false;
    unsafe {
        if !MAPPED {
            if hal_map_weights((L * WORDS * 4) as u32) != 1 {
                return Err(27);
            }
            MAPPED = true;
        }
        let table = core::slice::from_raw_parts_mut((384usize << 20) as *mut u32, L * WORDS);
        build(file, table, |i, data, p| {
            hal_q_factor_bind(i as u32, data, p)
        })?;
    }
    let panel = down.rows(0, M);
    enable(true);
    let result = (|| {
        for n in 1..=2 {
            panel.gpu(&x[..n * F], n, &mut y[..n * M], M, false, || {})?;
            for a in 0..n {
                for base in (0..M).step_by(16) {
                    let r = base + (base / 16 + a) % 16;
                    let mut dot = 0f64;
                    for j in 0..F {
                        let b = down.codes[down.word(r, j) + j % 4];
                        let weight = ((b >> ((j / 4 % 2) * 4)) & 15) as i32 - 8;
                        let scale = expand(split_scale(down.scale(r, j / 32).to_bits()).0);
                        dot += weight as f64 * scale as f64 * x[a * F + j] as f64;
                    }
                    let rel = ((dot as f32) - y[a * M + r]).abs() / (1. + (dot as f32).abs());
                    if !rel.is_finite() || rel > 0.0002 {
                        return Err(28);
                    }
                    *worst = worst.max(rel);
                }
                crate::service();
            }
        }
        if unsafe { hal_q_factor_uses() } != 2 {
            return Err(29);
        }
        Ok(())
    })();
    enable(false);
    result
}

#[test]
fn down_scale_lookup() {
    let Some(path) = std::env::var_os("QWEN_VERIFY_MODEL") else {
        return;
    };
    let original = std::fs::read(path).unwrap();
    let mut model = original.clone();
    let mut storage = Box::<crate::net::Network>::new_uninit();
    unsafe { storage.as_mut_ptr().write_bytes(0, 1) };
    let mut net = unsafe { storage.assume_init() };
    net.reorder_model(&mut model, false);
    let mut buf = vec![0u32; L * WORDS + 2];
    buf[0] = u32::MAX;
    buf[L * WORDS + 1] = u32::MAX;
    let mut seen = 0;
    let start = buf[1..].as_ptr();
    build(&model, &mut buf[1..L * WORDS + 1], |i, p, out| {
        assert_eq!(i, seen);
        assert_eq!(
            p,
            model[FIRST + (i + 1) * STRIDE - F * D * 5 / 8..].as_ptr()
        );
        assert_eq!(out, start.wrapping_add(i * WORDS));
        seen += 1;
    })
    .unwrap();
    assert_eq!(seen, L);
    assert_eq!(buf.last(), Some(&u32::MAX));
    assert_eq!(buf[0], u32::MAX);
    for l in 0..L {
        let off = FIRST + (l + 1) * STRIDE - F * D / 8;
        for r in 0..M {
            for g in 0..GROUPS {
                let word = buf[1 + l * WORDS + g * M / 2 + (r / 384) * 192 + r % 192];
                let v = (word >> ((r / 192 % 2) * 16)) as u16;
                let bits = crate::sfm::u32at(&original, off + 4 * (r * GROUPS + g));
                assert_eq!(expand(v).to_bits(), (bits + 4096) & !8191);
            }
        }
    }
    net.reorder_model(&mut model, true);
    assert!(model == original);
}
