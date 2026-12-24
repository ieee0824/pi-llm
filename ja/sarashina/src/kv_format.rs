//! One-query comparison, using the same exactly representable values for
//! both loop nests and all formats. Only in the separate diagnostic image.
use super::*;
use core::{
    mem::{align_of, size_of, size_of_val},
    sync::atomic::{compiler_fence, Ordering},
};

#[cfg(feature = "kv-probe")]
compile_error!("run the format comparison without the inner timers");

fn tick() -> u32 {
    compiler_fence(Ordering::SeqCst);
    let t = crate::accel::tick();
    compiler_fence(Ordering::SeqCst);
    t
}

// Exactly representable in BF16 as well as the requested integer format.
// Keep the maximum fixed at 127/128 (keys) or 63/64 (values) for every head.
// Avoid zero so the inverse rotation's roundoff cannot introduce new bits.
fn grid(x: &mut [f32], limit: i32, seed: &mut u32) {
    for (j, elem) in x.iter_mut().enumerate() {
        *seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
        let i = (*seed >> 16) as i32 % (limit * 2) - limit;
        let q = if j % HEAD == 0 {
            limit
        } else if i >= 0 {
            i + 1
        } else {
            i
        };
        *elem = q as f32 / (limit + 1) as f32;
    }
}

fn undo_rotation(k: &mut [f32], pos: usize) {
    let half = HEAD / 2;
    for j in 0..half {
        let off = (pos * half + j) * 8;
        let sin = f32::from_bits(u32at(ROPE, off));
        let cos = f32::from_bits(u32at(ROPE, off + 4));
        for head in k.as_chunks_mut::<HEAD>().0 {
            let (a, b) = (head[j], head[j + half]);
            head[j] = a * cos + b * sin;
            head[j + half] = b * cos - a * sin;
        }
    }
}

fn make<'a>(rest: &mut &'a mut [u8], k: usize, v: usize) -> Layer<'a> {
    let size = (width(k) + width(v)) * CTX * GROUPS;
    let (data, tail) = core::mem::take(rest).split_at_mut(size);
    *rest = tail;
    Layer {
        data: Some(data),
        k,
        v,
    }
}

fn init(layer: &mut Layer<'_>, pos: usize, k: &[f32], v: &[f32]) {
    let (keys, values) = layer
        .data
        .as_mut()
        .unwrap()
        .split_at_mut(width(layer.k) * CTX * GROUPS);
    for (dst, x, bits) in [(keys, k, layer.k), (values, v, layer.v)] {
        let bytes = width(bits);
        for (g, row) in x.chunks_exact(HEAD).enumerate() {
            let start = (g * CTX + pos) * bytes;
            let packed = &mut dst[start..start + bytes];
            put(packed, row, bits);
            let mut check = [0.; HEAD];
            get(packed, bits, &mut check);
            assert_eq!(row, &check);
        }
    }
}

// Keep a single generic packed loop for all four storage choices. This is
// a diagnostic comparison, not a timing prediction for specialized builds.
#[inline(never)]
fn packed(
    layer: &mut Layer<'_>,
    pos: usize,
    q: &mut [f32],
    k: &mut [f32],
    v: &[f32],
    z: &mut [f32],
) {
    layer.attention(pos, q, k, v, z);
}

pub(crate) fn run(net: &mut Network, out: &mut impl core::fmt::Write) -> Result<(), &'static str> {
    // All cache rows are invalidated at entry by prefix.begin(). DeviceLayer
    // contains only bytes, including no padding. Cache only contains u16s.
    // The two views are disjoint, aligned, and will not outlive this borrow.
    const _: () = assert!(
        size_of::<DeviceLayer>() == (width(8) + width(7)) * GROUPS * CTX
            && align_of::<DeviceLayer>() >= align_of::<Cache>()
    );
    let area = &mut net.cache;
    // SAFETY: the cache consists of initialized byte arrays (see above).
    let scratch = unsafe {
        core::slice::from_raw_parts_mut(area.as_mut_ptr().cast::<u8>(), size_of_val(area))
    };
    let (first, mut rest) = scratch.split_at_mut(size_of::<Cache>());
    // SAFETY: all u16 bit patterns are valid. first is exclusively borrowed.
    let old = unsafe { &mut *first.as_mut_ptr().cast::<Cache>() };
    let mut layers = [
        make(&mut rest, 16, 16),
        make(&mut rest, 8, 16),
        make(&mut rest, 16, 7),
        make(&mut rest, 8, 7),
    ];
    let mut seed = 0x9ab4_1139;
    let mut k = [0.; KV];
    let mut v = [0.; KV];
    for pos in 0..CTX {
        if pos % 8 == 0 {
            crate::service();
            if crate::usb::cancelled() {
                return Err("cancel");
            }
        }
        grid(&mut k, 127, &mut seed);
        grid(&mut v, 63, &mut seed);
        append_at(&mut old.keys, pos, &k);
        append_at(&mut old.values, pos, &v);
        for layer in &mut layers {
            init(layer, pos, &k, &v);
        }
    }
    let mut q = [0.; D];
    grid(&mut q, 127, &mut seed);
    let mut expected = [0u32; D];
    for end in [12, 64, 128, 256, 512, 1024, 2047] {
        grid(&mut k, 127, &mut seed);
        grid(&mut v, 63, &mut seed);
        undo_rotation(&mut k, end - 1);
        for rep in 0..5 {
            for step in 0..5 {
                if crate::usb::cancelled() {
                    return Err("cancel");
                }
                let mode = (rep + step) % 5;
                let mut input = q;
                let mut key = k;
                let z = &mut net.z[..D];
                z.fill(f32::NAN);
                let start = tick();
                if mode == 0 {
                    old.attention(end - 1, &mut input, &mut key, &v, z);
                } else {
                    packed(&mut layers[mode - 1], end - 1, &mut input, &mut key, &v, z);
                }
                let us = tick().wrapping_sub(start);
                let mut crc = 0;
                for (j, &val) in z.iter().enumerate() {
                    if !val.is_finite() {
                        return Err("nonfinite");
                    }
                    if rep == 0 && step == 0 {
                        expected[j] = val.to_bits();
                    }
                    if expected[j] != val.to_bits() {
                        return Err("KV format output mismatch");
                    }
                    crc = crate::sfm::crc32(crc, &val.to_le_bytes());
                }
                write!(
                    out,
                    "KVFORMAT end={end} rep={rep} mode={mode} us={us} crc={crc}\r\n"
                )
                .map_err(|_| "output")?;
            }
        }
    }
    Ok(())
}
