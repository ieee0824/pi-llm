//! Candidate search built from the resident QW41, only for greedy decoding.
//! A bucket winner is always rescored at full width. Lost candidates are
//! possible: neither the projection nor the two retained ranks are bounds.
#[cfg(target_os = "none")]
use super::Matrix;
use super::{D, VOCAB};
use crate::net::Prediction;
#[cfg(target_os = "none")]
use crate::text::PIECES;
const K: usize = 128;
const P: usize = 768;
const N: usize = 192;
const ROWS: usize = VOCAB / 3840 * 3840;
const REST: usize = VOCAB - ROWS;
#[repr(align(64))]
struct Basis([u8; K * D * 4]);
static RAW: Basis = Basis(*include_bytes!(concat!(
    env!("SARA_ASSETS"),
    "/basis128.bin"
)));
fn basis() -> &'static [f32] {
    // The target and the Mac tests are little endian. RAW is 64-byte aligned.
    unsafe { core::slice::from_raw_parts(RAW.0.as_ptr().cast(), K * D) }
}
// The CPU reference and GPU transpose share the same query transform.
// Index construction must always use the original output basis.
fn query_basis() -> &'static [f32] {
    #[cfg(feature = "qwen-fitted")]
    {
        static QUERIES: Basis = Basis(*include_bytes!(concat!(
            env!("SARA_ASSETS"),
            "/query128.bin"
        )));
        // Same little-endian and alignment contract as basis().
        unsafe { core::slice::from_raw_parts(QUERIES.0.as_ptr().cast(), K * D) }
    }
    #[cfg(not(feature = "qwen-fitted"))]
    basis()
}
#[repr(C, align(64))]
pub(super) struct Search {
    weights: [u8; ROWS * K * 5 / 8],
    #[cfg(feature = "qwen-map")]
    columns: [f32; K * D],
    pub(super) ready: bool,
    pub(crate) test: [u32; 2],
    pub(crate) build_us: u32,
    pub(crate) times: [u32; 5],
}

#[cfg(all(feature = "qwen-project", target_os = "none"))]
core::arch::global_asm!(
    r#"
    .text
    .arm
    .fpu vfp
    .balign 32
    .global qw_basis_dot
    .type qw_basis_dot, %function
qw_basis_dot:
    push {r4-r6,lr}
    vpush {d8-d15}
    vmrs r4,fpscr
    orr r5,r4,#0x70000
    vmsr fpscr,r5
    mov r5,#128
1:
    mov r3,r0
    mov r6,#56
    vldmia r3!,{s8-s15}
    vldmia r1!,{s16-s23}
    vmul.f32 s24,s8,s16
    vldmia r3!,{s8-s15}
    vldmia r1!,{s16-s23}
    vmla.f32 s24,s8,s16
    b 3f
2:
    pld [r1,#128]
    .rept 2
    vldmia r3!,{s8-s15}
    vldmia r1!,{s16-s23}
    vmla.f32 s24,s8,s16
    .endr
3:
    subs r6,r6,#1
    bne 2b
    vstmia r2!,{s24-s31}
    subs r5,r5,#1
    bne 1b
    vmsr fpscr,r4
    vpop {d8-d15}
    pop {r4-r6,pc}
    .size qw_basis_dot,.-qw_basis_dot
"#,
    options(raw)
);

#[cfg(any(test, not(feature = "qwen-map"), feature = "qwen-project"))]
fn project(x: &[f32], out: &mut [f32]) {
    #[cfg(all(feature = "qwen-project", target_os = "none"))]
    {
        const _: () = assert!(K == 128 && D == 896);
        extern "C" {
            fn qw_basis_dot(x: *const f32, w: *const f32, t: *mut f32);
        }
        assert!(x.len() == D && out.len() == K);
        let mut tmp = [[0f32; 8]; K];
        // 56 pairs of 8-wide loads per 896-vector, once for each of K
        // rows. Restore scalar mode before summing the eight partials.
        unsafe { qw_basis_dot(x.as_ptr(), query_basis().as_ptr(), tmp.as_mut_ptr().cast()) };
        for (y, sums) in out.iter_mut().zip(tmp.iter()) {
            *y = sums.iter().sum();
        }
    }
    #[cfg(not(all(feature = "qwen-project", target_os = "none")))]
    project_scalar(x, out);
}

fn project_scalar(x: &[f32], out: &mut [f32]) {
    assert!(x.len() == D && out.len() == K);
    for (w, y) in query_basis().chunks_exact(D).zip(out) {
        let mut sums = [0.; 8];
        for (a, b) in w.chunks_exact(8).zip(x.chunks_exact(8)) {
            for j in 0..8 {
                sums[j] += a[j] * b[j];
            }
        }
        *y = sums.iter().sum();
    }
}
fn put(block: &mut [u8], a: &[f32], r: usize, enabled: bool) {
    // Write four interleaved words followed by one multiplier.
    assert!(a.len() == P * 32 && block.len() == P * 20 && r < P);
    let mut peak = 0f32;
    if enabled {
        for v in a.chunks_exact(P) {
            if v[r].abs() > peak.abs() {
                peak = v[r]
            }
        }
    }
    let scale = peak * -0.125;
    let inv = if scale == 0. { 0. } else { 1. / scale };
    for j in 0..4 {
        let mut word = 0u32;
        for l in 0..8 {
            let f = a[(j * 8 + l) * P + r] * inv;
            let code = ((f + if f >= 0. { 0.5 } else { -0.5 }) as i32).clamp(-8, 7) + 8;
            word |= (code as u32) << ((l % 4) * 8 + l / 4 * 4);
        }
        let base = (j * P + r) * 4;
        block[base..base + 4].copy_from_slice(&word.to_le_bytes());
    }
    let base = (4 * P + r) * 4;
    block[base..base + 4].copy_from_slice(&scale.to_le_bytes());
}

fn insert(p: &mut Prediction, id: usize, v: f32) {
    if id == p.best || id == p.second {
        return;
    }
    if v > p.score || (v == p.score && id < p.best) {
        p.second = p.best;
        p.runner = p.score;
        p.best = id;
        p.score = v;
    } else if v > p.runner || (v == p.runner && id < p.second) {
        p.second = id;
        p.runner = v;
    }
}

#[cfg(target_os = "none")]
extern "C" {
    fn hal_q_probe(codes: *const u8, x: *const f32, m: u32, n: u32) -> u32;
    fn hal_q_gather(codes: *const u8, x: *const f32, ids: *const u32) -> u32;
}
#[cfg(target_os = "none")]
fn now() -> u32 {
    unsafe { core::ptr::read_volatile(0x2000_3004 as *const u32) }
}
#[cfg(target_os = "none")]
fn read_output(dst: &mut [f32], e: u32) -> Result<(), u32> {
    if e != 0 {
        return Err(e);
    }
    let p = unsafe { super::hal_q_output(dst.len() as u32) };
    if p.is_null() {
        return Err(13);
    }
    // Copy before any further QPU call. For the rank results the stripe
    // indices are bit-cast integers and are explicitly validated below.
    dst.copy_from_slice(unsafe { core::slice::from_raw_parts(p, dst.len()) });
    Ok(())
}
#[cfg(target_os = "none")]
fn gather(m: Matrix<'_>, x: &[f32], ids: &[u32; N], out: &mut [f32; N]) -> Result<(), u32> {
    assert!(m.cols == D && m.rows == VOCAB && m.panel == ROWS && m.pitch == P && x.len() == D);
    let e = unsafe { hal_q_gather(m.codes.as_ptr(), x.as_ptr(), ids.as_ptr()) };
    read_output(out, e)?;
    if out.iter().any(|v| !v.is_finite()) {
        return Err(14);
    }
    Ok(())
}
#[cfg(target_os = "none")]
impl Search {
    #[cfg(feature = "qwen-map")]
    fn map(&self, x: &[f32], out: &mut [f32]) -> Result<(), u32> {
        extern "C" {
            fn hal_q_map(w: *const f32, x: *const f32, n: u32) -> u32;
        }
        let n = x.len() / D;
        assert!(n * D == x.len() && (1..=2).contains(&n) && out.len() == K * n);
        let e = unsafe { hal_q_map(self.columns.as_ptr(), x.as_ptr(), n as u32) };
        read_output(out, e)?;
        if out.iter().any(|x| !x.is_finite()) {
            return Err(14);
        }
        Ok(())
    }
    pub(super) fn init(
        &mut self,
        m: Matrix<'_>,
        fixed: &[u32],
        tmp: &mut [f32],
    ) -> Result<(), u32> {
        if self.ready {
            return Ok(());
        }
        let start = now();
        #[cfg(feature = "qwen-map")]
        {
            for i in 0..K {
                for j in 0..D {
                    self.columns[j * K + i] = query_basis()[i * D + j];
                }
            }
            let mut a = [0.; 2 * K];
            let mut b = [0.; 2 * K];
            self.test = [0; 2];
            for (row, n) in [(0, 1), (23, 2), (K - 2, 2)] {
                let x = &basis()[row * D..][..n * D];
                for (v, y) in x.chunks_exact(D).zip(a.chunks_exact_mut(K)) {
                    project_scalar(v, y)
                }
                self.map(x, &mut b[..n * K])?;
                for (&u, &v) in a[..n * K].iter().zip(&b) {
                    let err = (u - v).abs() / (1. + u.abs());
                    self.test[0] += u32::from(u.to_bits() != v.to_bits());
                    self.test[1] = self.test[1].max(err.to_bits());
                    if !err.is_finite() || err > 0.0002 {
                        return Err(18);
                    }
                }
            }
        }
        #[cfg(feature = "qwen-project")]
        {
            let mut a = [0.; K];
            let mut b = [0.; K];
            for i in [0, 47, K - 1] {
                let x = &basis()[i * D..][..D];
                project_scalar(x, &mut a);
                project(x, &mut b);
                if a != b {
                    return Err(17);
                }
            }
        }
        let mut ids = [0u32; N];
        let mut vals = [0.; N];
        for (i, r) in ids.iter_mut().enumerate() {
            *r = match i % 4 {
                0 => i * 761 % ROWS,
                1 => ROWS + (i * 53) % (PIECES - ROWS),
                2 => ROWS - 1 - i,
                _ => i,
            } as u32;
        }
        gather(m, &basis()[..D], &ids, &mut vals)?;
        for (&id, &v) in ids.iter().zip(&vals) {
            let expected = m.dot(id as usize, &basis()[..D]);
            let err = (expected - v).abs() / (1. + expected.abs());
            if !err.is_finite() || err > 0.0002 {
                return Err(15);
            }
        }
        let tmp = &mut tmp[..P * 32];
        for first in (0..ROWS).step_by(P) {
            let part = m.rows(first, P);
            for g in 0..K / 32 {
                for j in 0..2 {
                    crate::service();
                    if crate::usb::cancelled() {
                        return Err(16);
                    }
                    let b = &basis()[(g * 32 + j * 16) * D..][..16 * D];
                    part.gpu(b, 16, &mut tmp[j * 16 * P..], P, false, || {})?;
                }
                let offset = first * K * 5 / 8 + g * P * 20;
                let panel = &mut self.weights[offset..][..P * 20];
                for r in 0..P {
                    let id = first + r;
                    put(panel, tmp, r, fixed[id / 32] & (1 << (id % 32)) == 0);
                }
            }
        }
        self.build_us = now().wrapping_sub(start);
        self.ready = true;
        Ok(())
    }
    pub(super) fn expand(
        &mut self,
        m: Matrix<'_>,
        x: &[f32],
        scratch: &mut [f32],
        ps: &mut [Prediction],
        #[cfg(feature = "qwen-penalty")] penalties: &[crate::net::penalty::Mask],
    ) -> Result<(), u32> {
        let n = ps.len();
        assert!(n >= 1 && n <= 2 && self.ready && x.len() == D * n);
        let mut t = now();
        self.times[0] += n as u32;
        let mut hidden = [0f32; 2 * K];
        #[cfg(feature = "qwen-map")]
        self.map(x, &mut hidden[..n * K])?;
        #[cfg(not(feature = "qwen-map"))]
        for (v, z) in x.chunks_exact(D).zip(hidden.chunks_exact_mut(K)) {
            project(v, z)
        }
        let tick = |t: &mut u32, c: &mut u32| {
            let now = now();
            *c = c.wrapping_add(now.wrapping_sub(*t));
            *t = now;
        };
        tick(&mut t, &mut self.times[1]);
        let mut raw = [0f32; 9 * N];
        let e = unsafe {
            hal_q_probe(
                self.weights.as_ptr(),
                hidden.as_ptr(),
                ROWS as u32,
                n as u32,
            )
        };
        let data = &mut raw[..(n * 4 + 1) * N];
        read_output(data, e)?;
        if data[4 * n * N..].iter().any(|x| x.to_bits() != 0) {
            return Err(14);
        }
        tick(&mut t, &mut self.times[2]);
        for (col, p) in ps.iter_mut().enumerate() {
            let mut ids = [0u32; N];
            let mut vals = [0f32; N];
            for rank in 0..2 {
                let b = &data[(col * 4 + 2 * rank) * N..];
                for (i, id) in ids.iter_mut().enumerate() {
                    let stripe = b[N + i].to_bits() as usize;
                    if stripe >= ROWS / N || !b[i].is_finite() {
                        return Err(14);
                    }
                    if rank == 1
                        && (b[i] > data[4 * col * N + i]
                            || stripe == data[(4 * col + 1) * N + i].to_bits() as usize)
                    {
                        return Err(14);
                    }
                    *id = (stripe * N + i) as u32;
                }
                gather(m, &x[col * D..][..D], &ids, &mut vals)?;
                for (&id, &score) in ids.iter().zip(&vals) {
                    #[cfg(feature = "qwen-penalty")]
                    let score = penalties[col].score(id as usize, score);
                    insert(p, id as usize, score)
                }
            }
        }
        tick(&mut t, &mut self.times[3]);
        let tail = m.rows(ROWS, REST);
        tail.gpu(x, n, scratch, REST, false, || {})?;
        for (_col, (p, row)) in ps
            .iter_mut()
            .zip(scratch.chunks_exact_mut(REST))
            .enumerate()
        {
            #[cfg(feature = "qwen-penalty")]
            penalties[_col].dense(ROWS, &mut row[..PIECES - ROWS]);
            let q = Prediction::ranked(&row[..PIECES - ROWS]);
            insert(p, ROWS + q.best, q.score);
            insert(p, ROWS + q.second, q.runner);
        }
        tick(&mut t, &mut self.times[4]);
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn repeated_candidates_tie_break_and_keep_distinct_ids() {
        let mut p = Prediction {
            best: 22,
            score: 4.,
            second: 33,
            runner: 1.,
        };
        for (t, v) in [(22, 4.), (99, 4.), (99, 4.), (2, 4.), (66, 4.), (2, 4.)] {
            insert(&mut p, t, v);
        }
        assert_eq!((p.best, p.second), (2, 22));
        insert(&mut p, 3, 11.);
        assert_eq!((p.best, p.second), (3, 2));
    }
    #[test]
    fn packing_masks_only_the_selected_row() {
        let mut x = [0f32; P * 32];
        for j in 0..32 {
            x[j * P + 11] = ((j as i32 % 16) - 8) as f32 / 16.;
        }
        let mut bytes = [0x5cu8; P * 20];
        put(&mut bytes, &x, 11, true);
        assert_eq!(&bytes[4 * (4 * P + 11)..][..4], &(1f32 / 16.).to_le_bytes());
        for word in 0..4 {
            let at = 4 * (word * P + 11);
            assert_eq!(
                &bytes[at..at + 4],
                if word % 2 == 0 {
                    &[0x40, 0x51, 0x62, 0x73]
                } else {
                    &[0xc8, 0xd9, 0xea, 0xfb]
                }
            );
            assert_eq!(&bytes[at - 4..at], &[0x5c; 4]);
        }
        put(&mut bytes, &x, 11, false);
        assert_eq!(
            f32::from_le_bytes(bytes[4 * (4 * P + 11)..][..4].try_into().unwrap()),
            0.
        );
        assert_eq!(&bytes[44..48], &[0x88; 4]);
    }
    #[cfg(feature = "qwen-fitted")]
    #[test]
    fn learned_query_matches_scalar_reference() {
        let mut out = [0.; K];
        assert_ne!(basis(), query_basis());
        for i in [0, 31, 66, K - 1] {
            let x = &basis()[i * D..][..D];
            project(x, &mut out);
            for (&got, w) in out.iter().zip(query_basis().chunks_exact(D)) {
                let expected = w
                    .iter()
                    .zip(x)
                    .map(|(a, b)| *a as f64 * *b as f64)
                    .sum::<f64>();
                assert!((expected - got as f64).abs() < 0.00001);
            }
        }
    }
    #[cfg(not(feature = "qwen-fitted"))]
    #[test]
    fn projection_preserves_basis_vectors() {
        let mut out = [0.; K];
        for i in [0, 31, 66, K - 1] {
            project(&basis()[i * D..][..D], &mut out);
            for (j, &f) in out.iter().enumerate() {
                assert!((f - ((i == j) as u32 as f32)).abs() < 0.00002);
            }
        }
    }
}
