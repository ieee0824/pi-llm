//! Optional, numerically different online GQA on VC4. 64 elements per
//! query head. Two positions may be present, but the first cannot see
//! any key/value from the second, including a rejected proposal.
use super::{bf, vector, Attn, Cache, CTX, D, HEAD, KV, QKV, REPEAT};
use crate::accel;
#[cfg(feature = "qwen-turn")]
#[path = "turn.rs"]
mod turn;
use core::fmt::Write;

#[cfg(feature = "qwen-direct-o")]
core::arch::global_asm!(
    include_str!("bridge.S"),
    hint = const cfg!(feature="qwen-direct-o-pld") as u32,
);

extern "C" {
    fn hal_q_attention(
        q: *const f32,
        k: *const u16,
        v: *const u16,
        past: u32,
        n: u32,
        split: u32,
    ) -> u32;
    fn hal_q_output(n: u32) -> *const f32;
    fn hal_q_max_us() -> u32;
}

pub(crate) static mut JOBS: u32 = 0;
pub(crate) static mut MICROS: u64 = 0;
pub(crate) static mut ERROR: u32 = 0;

fn eval(cache: &Cache, past: usize, q: &[f32], y: &mut [f32], _direct_o: bool) -> Result<(), u32> {
    let n = q.len() / QKV;
    assert!(n > 0 && n <= 2 && q.len() == n * QKV && past + n <= CTX && y.len() == n * D);
    let split = cfg!(feature = "qwen-partial") && past + n >= 128;
    let count = if split { (12 * n + 12) * 96 } else { y.len() };
    let e = unsafe {
        hal_q_attention(
            q.as_ptr(),
            cache.k.as_ptr().cast(),
            cache.v.as_ptr().cast(),
            past as u32,
            n as u32,
            split as u32,
        )
    };
    if e != 0 {
        return Err(e);
    }
    let raw = unsafe {
        JOBS += 1;
        MICROS += hal_q_max_us() as u64;
        hal_q_output(count as u32)
    };
    if raw.is_null() {
        return Err(13);
    }
    // Every destination is checked before reuse of the shared HAL buffer.
    let src = unsafe { core::slice::from_raw_parts(raw, count) };
    #[cfg(feature = "qwen-direct-o")]
    if _direct_o {
        extern "C" {
            fn qw_bridge_o(src: *const f32, dst: *mut f32) -> u32;
        }
        assert!(!split && n == 2 && src.len() == 1792 && y.len() == src.len());
        // SAFETY: the DMA has finished. Each disjoint slice contains
        // two complete 896-word rows and lives until this call returns.
        return if unsafe { qw_bridge_o(src.as_ptr(), y.as_mut_ptr()) } == 0 {
            Ok(())
        } else {
            Err(14)
        };
    }
    if split {
        return merge(src, y, n);
    }
    scatter(src, y)
}

#[cfg(feature = "qwen-turn")]
fn scatter(src: &[f32], y: &mut [f32]) -> Result<(), u32> {
    turn::scatter(src, y)
}
#[cfg(not(feature = "qwen-turn"))]
fn scatter(src: &[f32], y: &mut [f32]) -> Result<(), u32> {
    debug_assert_eq!(src.len(), y.len());
    for (z, values) in y.chunks_exact_mut(32).zip(src.chunks_exact(32)) {
        for i in 0..16 {
            let (a, b) = (values[i], values[16 + i]);
            if !(a.is_finite() && b.is_finite()) {
                return Err(14);
            }
            z[2 * i] = a;
            z[2 * i + 1] = b;
        }
    }
    Ok(())
}

// All partial queries use the same base-2 score scale. Combine their
// local normalized outputs with positive mass relative to the global max.
fn merge(src: &[f32], dst: &mut [f32], n: usize) -> Result<(), u32> {
    let full = 12 * n;
    let parts = 6 / n;
    assert!(dst.len() == 14 * n * 64 && src.len() == (full + 12) * 96);
    for (j, y) in dst.chunks_exact_mut(64).enumerate() {
        if j < full {
            scatter(&src[96 * j..][..64], y)?;
            continue;
        }
        let tiles = &src[96 * (full + (j - full) * parts)..][..96 * parts];
        let mut peak = f32::NEG_INFINITY;
        for t in tiles.chunks_exact(96) {
            if !t[64].is_finite() || !(t[80] > 0. && t[80].is_finite()) {
                return Err(14);
            }
            peak = peak.max(t[64]);
        }
        let mut tmp = [0.; 64];
        let mut mass = 0.;
        for t in tiles.chunks_exact(96) {
            let w = t[80] * super::exp((t[64] - peak) * core::f32::consts::LN_2);
            mass += w;
            for k in 0..64 {
                tmp[k] += t[k] * w;
            }
        }
        if !(mass > 0. && mass.is_finite()) {
            return Err(14);
        }
        let inv = 1. / mass;
        for v in &mut tmp {
            *v *= inv
        }
        scatter(&tmp, y)?;
    }
    Ok(())
}

// Only the online path (at most two positions and one extra single)
// uses these angles. Larger prefill blocks keep the original CPU path.
#[cfg(feature = "qwen-angles")]
pub(super) fn rotations(past: usize, n: usize) -> [turn::Angles; 3] {
    let mut rows = [[[0.; 8]; 8]; 3];
    if n <= rows.len() {
        for (i, row) in rows[..n].iter_mut().enumerate() {
            *row = turn::angles(past + i)
        }
    }
    rows
}

pub(super) fn run(
    cache: &mut Cache,
    past: usize,
    qkv: &mut [f32],
    bias: &[f32],
    out: &mut [f32],
    #[cfg(feature = "qwen-angles")] rotations: &[turn::Angles],
    #[cfg(feature = "qwen-direct-o")] direct_o: bool,
) -> Option<()> {
    for (i, z) in qkv.chunks_exact_mut(QKV).enumerate() {
        #[cfg(feature = "qwen-angles")]
        turn::apply(z, bias, &rotations[i]);
        #[cfg(all(feature = "qwen-turn", not(feature = "qwen-angles")))]
        turn::prepare(z, bias, past + i);
        #[cfg(not(feature = "qwen-turn"))]
        Attn::prepare(z, bias, past + i, D + KV);
        for h in 0..2 {
            for j in 0..HEAD {
                let p = D + h * HEAD + j;
                cache.k[h][past + i][j] = bf(z[p]);
                cache.v[h][past + i][j] = bf(z[p + KV]);
            }
        }
    }
    #[cfg(not(feature = "qwen-direct-o"))]
    let direct_o = false;
    if let Err(e) = eval(cache, past, qkv, out, direct_o) {
        accel::fail(e);
        return None;
    }
    Some(())
}

#[repr(align(64))]
struct Fixture {
    cache: Cache,
    scores: [[f32; CTX]; REPEAT],
}
#[link_section = ".sara_work"]
static mut TEST: Fixture = Fixture {
    cache: Cache {
        k: [[[0; HEAD]; CTX]; 2],
        v: [[[0; HEAD]; CTX]; 2],
    },
    scores: [[0.; CTX]; REPEAT],
};

// Independent startup comparison. Do not modify a live prefix cache.
pub(crate) fn check(out: &mut impl Write) -> Result<(), &'static str> {
    #[cfg(feature = "qwen-turn")]
    if let Err(e) = turn::check(out) {
        accel::fail(e);
        return Err("attention-prepare");
    }
    let p = unsafe { &mut *core::ptr::addr_of_mut!(TEST) };
    let mut q = [0.; QKV * 2];
    let mut y = [0.; D * 2];
    for (i, v) in q.iter_mut().enumerate() {
        *v = ((i * 43 + i / 37) % 101) as f32 / 32. - 1.4
    }
    for h in 0..2 {
        for t in 0..CTX {
            if t % 128 == 0 {
                crate::service()
            }
            for j in 0..64 {
                p.cache.k[h][t][j] =
                    bf(((t * 47 + 19 * j + 13 * h + t * j) % 103) as f32 / 32. - 1.5);
                p.cache.v[h][t][j] =
                    bf(((t * 11 + 23 * j + 19 * h + t * j) % 127) as f32 / 32. - 1.75);
            }
        }
    }
    let mut worst = 0f32;
    for (past, n) in [
        (0, 1),
        (0, 2),
        (6, 1),
        (61, 2),
        (128, 2),
        (1023, 1),
        (4094, 2),
    ] {
        if let Err(e) = eval(&p.cache, past, &q[..n * QKV], &mut y[..n * D], false) {
            accel::fail(e);
            accel::diagnostic(out);
            return Err("attention-dispatch");
        }
        for a in 0..n {
            for h in 0..2 {
                let mut reference = [[0.; HEAD]; REPEAT];
                let queries = &q[a * QKV + h * REPEAT * HEAD..][..REPEAT * HEAD];
                vector::mix(
                    &p.cache.k[h][..=past + a],
                    &p.cache.v[h][..=past + a],
                    queries.as_chunks::<HEAD>().0,
                    &mut reference,
                    &mut p.scores,
                );
                for (i, &want) in reference.as_flattened().iter().enumerate() {
                    let got = y[a * D + h * REPEAT * HEAD + i];
                    let diff = (got - want).abs();
                    if !(diff < 0.002) {
                        let _=write!(out,"FAULT gqa past={past} row={a} h={h} dim={i} want={:08x} got={:08x}\r\n",want.to_bits(),got.to_bits());
                        accel::fail(20);
                        return Err("attention-numeric");
                    }
                    worst = worst.max(diff)
                }
            }
        }
        if crate::usb::cancelled() {
            return Err("dropped");
        }
    }
    unsafe { ERROR = (worst * 1e6 + 0.5) as u32 }
    Ok(())
}
