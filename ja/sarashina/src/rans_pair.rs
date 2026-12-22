//! Two independent rANS states over a single, unmodified byte stream.
//! macOS records the second state's byte cursor and value in the index.
//! The first half must reconstruct that exact checkpoint.
use super::{LOW, PROB};

#[repr(C)]
struct Cursor {
    x: u32,
    src: *const u8,
    dst: *mut u8,
}

extern "C" {
    fn sara_decode_pair(pair: *mut Cursor, table: *const u32, len: usize);
}

fn tail(src: &[u8], pos: &mut usize, x: &mut u32, strip: &mut [u8], table: &[u32; PROB]) {
    for c in strip {
        let v = table[(*x as usize) & (PROB - 1)];
        *c = v as u8;
        *x = ((v >> 20) + 1) * (*x >> 12) + ((v >> 8) & 4095);
        while *x < LOW {
            *x = (*x << 8) | u32::from(src[*pos]);
            *pos += 1;
        }
    }
}

pub(super) fn decode<'a>(
    src: &'a [u8],
    first: u32,
    out: &mut [u8],
    table: &[u32; PROB],
    width: usize,
    pitch: usize,
    mid: (u32, u32),
) -> &'a [u8] {
    const _: () = assert!(core::mem::size_of::<Cursor>() == 12);
    let mut xa = first;
    let mut xb = mid.1;
    let mut ia = 0usize;
    let mut ib = mid.0 as usize;
    assert!((LOW..LOW << 8).contains(&xb) && ib <= src.len() && width <= pitch);
    let (a, b) = out.split_at_mut(out.len() / 2);
    for (a, b) in a.chunks_exact_mut(pitch).zip(b.chunks_exact_mut(pitch)) {
        crate::service();
        // Worst case is two bytes per symbol. Even the eager load for
        // a zero-byte append is always inside the frame, for both lanes.
        let n = width.min((src.len() - ia) / 2).min((src.len() - ib) / 2);
        if n != 0 {
            let mut pair = [
                Cursor {
                    x: xa,
                    src: src[ia..].as_ptr(),
                    dst: a.as_mut_ptr(),
                },
                Cursor {
                    x: xb,
                    src: src[ib..].as_ptr(),
                    dst: b.as_mut_ptr(),
                },
            ];
            unsafe { sara_decode_pair(pair.as_mut_ptr(), table.as_ptr(), n) }
            let used_a = (pair[0].src as usize).wrapping_sub(src[ia..].as_ptr() as usize);
            let used_b = (pair[1].src as usize).wrapping_sub(src[ib..].as_ptr() as usize);
            assert!(used_a <= 2 * n && used_b <= 2 * n);
            ia += used_a;
            ib += used_b;
            xa = pair[0].x;
            xb = pair[1].x;
        }
        tail(src, &mut ia, &mut xa, &mut a[n..width], table);
        tail(src, &mut ib, &mut xb, &mut b[n..width], table);
    }
    assert_eq!((ia as u32, xa), mid);
    assert_eq!(xb, LOW);
    &src[ib..]
}
