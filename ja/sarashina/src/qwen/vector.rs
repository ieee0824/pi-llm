//! Qwen GQA. Four independent partial sums, seven queries per KV head.
//! The eighth lane is padding. The two signs of zero have the same rank.
#[cfg(all(target_arch = "arm", feature = "qwen-gate-run"))]
#[path = "gate_run.rs"]
pub(crate) mod gate_run;
use super::{exp, expand, CTX, HEAD, REPEAT};
const _: () = assert!(HEAD == 64 && REPEAT == 7 && CTX == 4096);
type Queries = [[[f32; 4]; HEAD]; 2];
type Vector = [f32; HEAD];

// Expand two adjacent little-endian BF16 values from each word. Using
// an explicit loop avoids an unrolled map with 64 halfword spills.
#[cfg(target_arch = "arm")]
core::arch::global_asm!(
    r#"
    .text
    .balign 32
    .global qw_bf16_row
    .type qw_bf16_row,%function
qw_bf16_row:
    push {r4-r10,lr}
    mov r12,#0xff000000
    orr r12,r12,#0x00ff0000
    .rept 4
    pld [r0,#128]
    .rept 2
    ldmia r0!,{r3,r5,r7,r9}
    mov r2,r3,lsl #16
    and r3,r3,r12
    mov r4,r5,lsl #16
    and r5,r5,r12
    mov r6,r7,lsl #16
    and r7,r7,r12
    mov r8,r9,lsl #16
    and r9,r9,r12
    stmia r1!,{r2-r9}
    .endr
    .endr
    pop {r4-r10,pc}
    .size qw_bf16_row,.-qw_bf16_row
"#,
    options(raw)
);

#[inline(always)]
fn unpack(src: &[u16; HEAD], dst: &mut Vector) {
    #[cfg(target_arch = "arm")]
    if (src.as_ptr() as usize) % 4 == 0 {
        extern "C" {
            fn qw_bf16_row(src: *const u16, dst: *mut f32);
        }
        // SAFETY: word-aligned, disjoint 128-byte input and 256-byte
        // output. The 8 iterations consume exactly these lengths.
        unsafe { qw_bf16_row(src.as_ptr(), dst.as_mut_ptr()) };
        return;
    }
    for (d, &s) in dst.iter_mut().zip(src) {
        *d = expand(s);
    }
}

#[inline(always)]
fn exp_block<const W: usize>(dst: &mut [f32; W], r: &[f32; W], scales: &[f32; W]) {
    let mut p = r.map(|x| 1. / 720. + x * (1.0f32 / 5040.));
    for c in [1. / 120., 1. / 24., 1. / 6., 0.5, 1., 1.] {
        for i in 0..W {
            p[i] = c + r[i] * p[i]
        }
    }
    for i in 0..W {
        dst[i] = scales[i] * p[i]
    }
}

#[cfg(all(target_arch = "arm", feature = "qwen-vgate"))]
#[inline(always)]
fn gate_poly(x: &mut [f32; 8], r: &[f32; 8], scales: &[f32; 8]) {
    const C: [f32; 7] = [1. / 5040., 1. / 720., 1. / 120., 1. / 24., 1. / 6., 0.5, 1.];
    // The scalar bank broadcasts each coefficient to eight lanes. Keep
    // separate multiply/add instructions and the same division order.
    unsafe {
        core::arch::asm!(
            "vmrs {save},fpscr",
            "orr {tmp},{save},#0x70000",
            "vmsr fpscr,{tmp}",
            "vldmia {c},{{s0-s6}}",
            "vldmia {r},{{s8-s15}}",
            "vmul.f32 s16,s8,s0",
            "vadd.f32 s16,s16,s1",
            "vmul.f32 s16,s16,s8",
            "vadd.f32 s16,s16,s2",
            "vmul.f32 s16,s16,s8",
            "vadd.f32 s16,s16,s3",
            "vmul.f32 s16,s16,s8",
            "vadd.f32 s16,s16,s4",
            "vmul.f32 s16,s16,s8",
            "vadd.f32 s16,s16,s5",
            "vmul.f32 s16,s16,s8",
            "vadd.f32 s16,s16,s6",
            "vmul.f32 s16,s16,s8",
            "vadd.f32 s16,s16,s6",
            "vldmia {scale},{{s8-s15}}",
            "vmul.f32 s16,s16,s8",
            "vldmia {dst},{{s8-s15}}",
            "vadd.f32 s16,s16,s6",
            "vdiv.f32 s8,s8,s16",
            "vstmia {dst},{{s8-s15}}",
            "vmsr fpscr,{save}",
            save=out(reg)_,tmp=out(reg)_,dst=in(reg)x.as_mut_ptr(), c=in(reg)C.as_ptr(), r=in(reg)r.as_ptr(),scale=in(reg)scales.as_ptr(),
            out("d0") _,out("d1") _,out("d2") _,out("d3") _,out("d4") _,out("d5") _,out("d6") _,out("d7") _,
            out("d8") _,out("d9") _,out("d10") _,out("d11") _,options(nostack)
        )
    };
}

#[inline(always)]
pub(super) fn gate8(row: &mut [f32; 8]) {
    gate_impl::<true>(row)
}
#[inline(always)]
fn gate_impl<const SHORT: bool>(row: &mut [f32; 8]) {
    // Avoid eight calls to fminf on each ordinary block. The exceptional
    // path retains the reference code's two clamps and NaN handling.
    if row
        .iter()
        .any(|v| (v.to_bits() & 0x7fff_ffff) > 80f32.to_bits())
    {
        super::activate_block(row);
        return;
    }
    let mut scales = [0f32; 8];
    let mut r = [0f32; 8];
    for i in 0..8 {
        let x = -row[i];
        let offset = f32::from_bits(0.5f32.to_bits() | (x.to_bits() & 0x8000_0000));
        let n = (x * core::f32::consts::LOG2_E + offset) as i32;
        r[i] = (x - n as f32 * 0.6933594) + n as f32 * 0.00021219444;
        scales[i] = f32::from_bits(((127 + n) as u32) << 23);
    }
    #[cfg(all(target_arch = "arm", feature = "qwen-vgate"))]
    if SHORT {
        return gate_poly(row, &r, &scales);
    }
    {
        let mut tmp = [0f32; 8];
        exp_block(&mut tmp, &r, &scales);
        for i in 0..8 {
            row[i] /= 1. + tmp[i]
        }
    }
}

#[cfg(all(target_os = "none", feature = "qwen-vgate"))]
pub(super) fn check_gate() -> bool {
    for block in 0..2048 {
        let mut x = core::array::from_fn(|lane| ((block * 8 + lane) as f32 - 8192.) / 100.);
        let mut y = x;
        #[cfg(feature = "qwen-gate-run")]
        let start = x;
        gate_impl::<false>(&mut x);
        gate_impl::<true>(&mut y);
        if x.map(f32::to_bits) != y.map(f32::to_bits) {
            return false;
        }
        #[cfg(feature = "qwen-gate-run")]
        {
            let mut z = [0.; 8];
            if !gate_run::process(Some(&start), &mut z)
                || z.map(f32::to_bits) != x.map(f32::to_bits)
            {
                return false;
            }
        }
        if block % 128 == 0 {
            crate::service();
        }
    }
    true
}

#[test]
fn gate_matches_scalar() {
    for g in 0..32768 {
        let mut fast = core::array::from_fn(|i| ((g * 8 + i) as f32 - 131072.) / 1600.);
        let mut reference = fast;
        super::activate_block(&mut reference);
        gate8(&mut fast);
        assert_eq!(reference.map(f32::to_bits), fast.map(f32::to_bits));
    }
}

fn softmax(row: &mut [f32]) {
    let order = |x: i32| if x < 0 { i32::MIN.wrapping_sub(x) } else { x };
    let (low, high) = row
        .iter()
        .map(|v| order(v.to_bits() as i32))
        .fold((i32::MAX, i32::MIN), |(a, b), x| (a.min(x), b.max(x)));
    let peak = f32::from_bits(order(high) as u32);
    let min = f32::from_bits(order(low) as u32);
    let mut sum = 0.0f32;
    const W: usize = 8;
    let (blocks, tail) = row.as_chunks_mut::<W>();
    if min - peak >= -80.0 {
        for b in blocks {
            let mut scales = [0f32; W];
            let mut r = [0f32; W];
            for i in 0..W {
                let x = b[i] - peak;
                let n = (x * core::f32::consts::LOG2_E - 0.5) as i32;
                r[i] = (x - n as f32 * 0.6933594) + n as f32 * 0.00021219444;
                scales[i] = f32::from_bits(((127 + n) as u32) << 23);
            }
            // The reciprocal multiply can round differently from r/5040
            // internally. Check the final f32 against the scalar polynomial
            // (experiments/2026-12-24-competitive-softmax.md).
            exp_block(b, &r, &scales);
            for &v in b.iter() {
                sum += v
            }
        }
    } else {
        for b in blocks {
            for z in b {
                *z = exp(*z - peak);
                sum += *z;
            }
        }
    }
    for z in tail {
        *z = exp(*z - peak);
        sum += *z;
    }
    let inv = 1. / sum;
    for v in row {
        *v *= inv
    }
}

#[test]
fn softmax_boundary_and_tail() {
    for x in [
        -1000f32, -80.00001, -80.0, -79.99999, -20., -1., -0., 0., 1., 80., 1000.,
    ] {
        for n in 1..=33 {
            let mut a = (0..n)
                .map(|i| if i % 4 == 0 { x } else { -(i as f32) / 7.0 })
                .collect::<Vec<_>>();
            let peak = a.iter().copied().fold(f32::NEG_INFINITY, f32::max);
            let mut expected = a.iter().map(|v| exp(*v - peak)).collect::<Vec<_>>();
            let inv = 1. / expected.iter().fold(0f32, |a, b| a + b);
            for v in &mut expected {
                *v *= inv
            }
            softmax(&mut a);
            assert_eq!(expected, a);
        }
    }
}

#[inline(never)]
pub(super) fn mix(
    keys: &[[u16; HEAD]],
    values: &[[u16; HEAD]],
    queries: &[Vector],
    dest: &mut [Vector],
    scores: &mut [[f32; CTX]; REPEAT],
) {
    assert_eq!(keys.len(), values.len());
    #[cfg(all(feature = "qwen-counters", target_os = "none"))]
    let mut last = crate::accel::stamp();
    let mut q = [[[0f32; 4]; HEAD]; 2];
    for (a, row) in queries.iter().enumerate() {
        for (j, &v) in row.iter().enumerate() {
            q[a / 4][j][a % 4] = v;
        }
    }
    #[cfg(all(feature = "qwen-counters", target_os = "none"))]
    crate::accel::record(13, &mut last);
    let mut key = [0f32; HEAD];
    for (t, k) in keys.iter().enumerate() {
        if t % 128 == 0 {
            crate::service();
        }
        unpack(k, &mut key);
        let p = dot(&q, &key);
        for a in 0..REPEAT {
            scores[a][t] = p[a]
        }
    }
    #[cfg(all(feature = "qwen-counters", target_os = "none"))]
    crate::accel::record(14, &mut last);
    for s in scores.iter_mut() {
        softmax(&mut s[..keys.len()]);
    }
    #[cfg(all(feature = "qwen-counters", target_os = "none"))]
    crate::accel::record(15, &mut last);
    let mut tile = [[0f32; HEAD]; 8];
    let mut out = [[0f32; HEAD]; 8];
    let mut weights = [[0f32; 8]; 8];
    for (i, rows) in values.chunks(8).enumerate() {
        if i % 16 == 0 {
            crate::service();
        }
        for (d, s) in tile.iter_mut().zip(rows) {
            unpack(s, d);
        }
        for d in &mut tile[rows.len()..] {
            d.fill(0.)
        }
        for (a, s) in scores.iter().enumerate() {
            weights[a][..rows.len()].copy_from_slice(&s[i * 8..i * 8 + rows.len()]);
            weights[a][rows.len()..].fill(0.);
        }
        add(&mut out, &tile, &weights);
    }
    dest.copy_from_slice(&out[..REPEAT]);
    #[cfg(all(feature = "qwen-counters", target_os = "none"))]
    crate::accel::record(16, &mut last);
}

#[cfg(not(target_arch = "arm"))]
fn dot(q: &Queries, k: &Vector) -> [f32; 8] {
    core::array::from_fn(|a| {
        let mut p = [0.; 4];
        for j in 0..HEAD {
            p[j % 4] += k[j] * q[a / 4][j][a % 4]
        }
        ((p[0] + p[1]) + (p[2] + p[3])) * 0.125
    })
}

#[cfg(not(target_arch = "arm"))]
fn add(out: &mut [Vector; 8], v: &[Vector; 8], weight: &[[f32; 8]; 8]) {
    for a in 0..8 {
        for t in 0..8 {
            for j in 0..HEAD {
                out[a][j] += weight[a][t] * v[t][j]
            }
        }
    }
}

// ARM1176 VFPv2 uses a non-fused multiply and accumulate. No call or
// interrupt can intervene between the two FPSCR writes. Each iteration
// reads 64 keys and 64 vectors of four queries and writes four results.
#[cfg(target_arch = "arm")]
#[inline(never)]
fn dot(q: &Queries, k: &Vector) -> [f32; 8] {
    let mut out = [0f32; 8];
    unsafe {
        core::arch::asm!(
            "vmrs {save},fpscr",
            ".irp len,3,2",
            "orr {tmp},{save},#(\\len << 16)",
            "vmsr fpscr,{tmp}",
            "mov {key},{k}",
            "vldmia {zero},{{s16-s31}}",
            ".rept 8",
            "vldmia {key}!,{{s0-s7}}",
            "vldmia {q}!,{{s8-s15}}",
            "vmla.f32 s16,s8,s0",
            "vmla.f32 s20,s12,s1",
            "vldmia {q}!,{{s8-s15}}",
            "vmla.f32 s24,s8,s2",
            "vmla.f32 s28,s12,s3",
            "vldmia {q}!,{{s8-s15}}",
            "vmla.f32 s16,s8,s4",
            "vmla.f32 s20,s12,s5",
            "vldmia {q}!,{{s8-s15}}",
            "vmla.f32 s24,s8,s6",
            "vmla.f32 s28,s12,s7",
            ".endr",
            "vmov s0,{inv}",
            "vadd.f32 s16,s16,s20",
            "vadd.f32 s24,s24,s28",
            "vadd.f32 s16,s16,s24",
            "vmul.f32 s16,s16,s0",
            "vstmia {d}!,{{s16-s19}}",
            ".endr",
            "vmsr fpscr,{save}",
            save=out(reg)_,tmp=out(reg)_,key=out(reg)_,k=in(reg)k.as_ptr(),
            q=inout(reg)q.as_ptr()=>_,d=inout(reg)out.as_mut_ptr()=>_,
            inv=in(reg)0.125f32.to_bits(),zero=in(reg)[0f32;16].as_ptr(),
            out("d0")_,out("d1")_,out("d2")_,out("d3")_,
            out("d4")_,out("d5")_,out("d6")_,out("d7")_,
            out("d8")_,out("d9")_,out("d10")_,out("d11")_,
            out("d12")_,out("d13")_,out("d14")_,out("d15")_,
            options(nostack),
        );
    }
    out
}

// The 8x64 value tile has zero padding beyond the last live time.
// Each pair of query heads shares one vector load, in time order.
#[cfg(target_arch = "arm")]
#[inline(never)]
fn add(out: &mut [Vector; 8], v: &[Vector; 8], weight: &[[f32; 8]; 8]) {
    unsafe {
        core::arch::asm!(
            "vmrs {save},fpscr",
            "orr {b},{save},#0x70000",
            "vmsr fpscr,{b}",
            "2:",
            "add {b},{a},#256",
            "mov {count},#8",
            "3:",
            "vldmia {a},{{s16-s23}}",
            "vldmia {b},{{s24-s31}}",
            ".rept 2",
            "vldmia {w}!,{{s0-s3}}",
            "add {w},{w},#16",
            "vldmia {w},{{s4-s7}}",
            "sub {w},{w},#16",
            "vldmia {p},{{s8-s15}}",
            "add {p},{p},#256",
            "vmla.f32 s16,s8,s0",
            "vmla.f32 s24,s8,s4",
            "vldmia {p},{{s8-s15}}",
            "add {p},{p},#256",
            "vmla.f32 s16,s8,s1",
            "vmla.f32 s24,s8,s5",
            "vldmia {p},{{s8-s15}}",
            "add {p},{p},#256",
            "vmla.f32 s16,s8,s2",
            "vmla.f32 s24,s8,s6",
            "vldmia {p},{{s8-s15}}",
            "add {p},{p},#256",
            "vmla.f32 s16,s8,s3",
            "vmla.f32 s24,s8,s7",
            ".endr",
            "sub {p},{p},#2048",
            "add {p},{p},#32",
            "sub {w},{w},#32",
            "vstmia {a}!,{{s16-s23}}",
            "vstmia {b}!,{{s24-s31}}",
            "subs {count},{count},#1",
            "bne 3b",
            "sub {p},{p},#256",
            "add {a},{a},#256",
            "add {w},{w},#64",
            "subs {n},{n},#1",
            "bne 2b",
            // Last query has no partner. Hold its eight weights once,
            // accumulating 16 adjacent output channels in time order.
            "vldmia {w},{{s0-s7}}",
            "mov {count},#4",
            "4:",
            "vldmia {a},{{s16-s31}}",
            ".irp i,0,1,2,3,4,5,6,7",
            "vldmia {p}!,{{s8-s15}}",
            "vmla.f32 s16,s8,s\\i",
            "vldmia {p},{{s8-s15}}",
            "add {p},{p},#224",
            "vmla.f32 s24,s8,s\\i",
            ".endr",
            "sub {p},{p},#2048",
            "add {p},{p},#64",
            "vstmia {a}!,{{s16-s31}}",
            "subs {count},{count},#1",
            "bne 4b",
            "vmsr fpscr,{save}",
            save=out(reg)_,b=out(reg)_, count=out(reg)_,a=inout(reg)out.as_mut_ptr()=>_,
            w=inout(reg)weight.as_ptr()=>_,p=inout(reg)v.as_ptr()=>_,n=inout(reg)3usize=>_,
            out("d0")_,out("d1")_,out("d2")_,out("d3")_,
            out("d4")_,out("d5")_,out("d6")_,out("d7")_,
            out("d8")_,out("d9")_,out("d10")_,out("d11")_,
            out("d12")_,out("d13")_,out("d14")_,out("d15")_,
            options(nostack),
        );
    }
}

#[test]
fn seven_queries_match_scalar() {
    use super::Attn;
    let mut rng = 1234567u32;
    let mut val = || {
        rng = rng.wrapping_mul(1664525).wrapping_add(1013904223);
        (rng as i32 as f32) * 2e-9
    };
    let mut rows = || {
        (0..CTX)
            .map(|_| core::array::from_fn(|_| super::bf(val())))
            .collect::<Vec<_>>()
    };
    let (k, v) = (rows(), rows());
    let q: [Vector; REPEAT] = core::array::from_fn(|_| core::array::from_fn(|_| val()));
    let mut attn = Attn {
        scores: [[0.; CTX]; REPEAT],
    };
    for n in [1, 2, 7, 8, 9, 15, 16, 17, 46, 73, 129, CTX] {
        let mut a = [[0f32; HEAD]; REPEAT];
        let mut b = a;
        attn.scalar(&k[..n], &v[..n], &q, &mut a);
        mix(&k[..n], &v[..n], &q, &mut b, &mut attn.scores);
        assert_eq!(a, b, "length {n}");
    }
}

// The bare-metal loop runs with interrupts masked. Only the instructions
// enclosed by the FPSCR save/restore use short-vector mode. The operands
// below are always whole, non-empty blocks of eight aligned floats.
#[cfg(all(target_arch = "arm", feature = "qwen-fast"))]
#[inline(never)]
pub(super) fn combine<const MUL: bool>(dst: &mut [f32], src: &[f32]) {
    assert!(dst.len() == src.len() && !dst.is_empty() && dst.len() % 8 == 0);
    unsafe {
        core::arch::asm!(
            "vmrs {save},fpscr",
            "orr {tmp},{save},#0x70000",
            "vmsr fpscr,{tmp}",
            "2:",
            "vldmia {x},{{s8-s15}}",
            "vldmia {y}!,{{s16-s23}}",
            ".if {multiply}",
            "vmul.f32 s24,s8,s16",
            ".else",
            "vadd.f32 s24,s8,s16",
            ".endif",
            "subs {n},{n},#8",
            "vstmia {x}!,{{s24-s31}}",
            "bne 2b",
            "vmsr fpscr,{save}",
            multiply=const MUL as usize,
            save=out(reg)_,tmp=out(reg)_,x=inout(reg)dst.as_mut_ptr()=>_,y=inout(reg)src.as_ptr()=>_,n=inout(reg)dst.len()=>_,
            out("d4")_,out("d5")_,out("d6")_,out("d7")_,
            out("d8")_,out("d9")_,out("d10")_,out("d11")_,
            out("d12")_,out("d13")_,out("d14")_,out("d15")_,
            options(nostack),
        );
    }
}

#[cfg(all(target_arch = "arm", feature = "qwen-fast"))]
#[inline(never)]
pub(super) fn rescale(x: &[f32], weight: &[f32], z: &mut [f32], inv: f32) {
    assert!(x.len() == weight.len() && x.len() == z.len() && !x.is_empty() && x.len() % 8 == 0);
    unsafe {
        core::arch::asm!(
            "vmrs {save},fpscr",
            "orr {tmp},{save},#0x70000",
            "vmsr fpscr,{tmp}",
            "2:",
            "vldmia {x}!,{{s8-s15}}",
            "vmul.f32 s24,s8,s0",
            "vldmia {w}!,{{s16-s23}}",
            "vmul.f32 s24,s24,s16",
            "subs {n},{n},#8",
            "vstmia {z}!,{{s24-s31}}",
            "bne 2b",
            "vmsr fpscr,{save}",
            save=out(reg)_,tmp=out(reg)_,x=inout(reg)x.as_ptr()=>_,w=inout(reg)weight.as_ptr()=>_,
            z=inout(reg)z.as_mut_ptr()=>_,n=inout(reg)x.len()=>_,
            in("s0")inv,out("d4")_,out("d5")_,out("d6")_,out("d7")_,
            out("d8")_,out("d9")_,out("d10")_,out("d11")_,
            out("d12")_,out("d13")_,out("d14")_,out("d15")_,
            options(nostack),
        );
    }
}

// The conversion and multiplication of eight independent values can
// overlap. Preserve the original order of all FP64 additions.
#[cfg(all(target_arch = "arm", feature = "qwen-fast"))]
#[inline(never)]
pub(super) fn squares(x: &[f32]) -> f64 {
    squares_impl::<{ cfg!(feature = "qwen-mac") }>(x)
}

#[cfg(all(target_arch = "arm", feature = "qwen-fast"))]
#[inline(always)]
pub(super) fn squares_impl<const MAC: bool>(x: &[f32]) -> f64 {
    assert!(!x.is_empty() && x.len() % 8 == 0);
    let mut sum = 0.0f64;
    unsafe {
        core::arch::asm!(
            "2:",
            "pld [{x},#128]",
            "vldmia {x}!,{{s0-s7}}",
            "vcvt.f64.f32 d4,s0",
            "vcvt.f64.f32 d5,s1",
            "vcvt.f64.f32 d6,s2",
            "vcvt.f64.f32 d7,s3",
            "vcvt.f64.f32 d8,s4",
            "vcvt.f64.f32 d9,s5",
            "vcvt.f64.f32 d10,s6",
            "vcvt.f64.f32 d11,s7",
            ".if {mac} == 0",
            ".irp i,4,5,6,7,8,9,10,11",
            "vmul.f64 d\\i,d\\i,d\\i",
            ".endr",
            ".endif",
            "subs {n},{n},#8",
            ".irp i,4,5,6,7,8,9,10,11",
            ".if {mac}",
            "vmla.f64 d12,d\\i,d\\i",
            ".else",
            "vadd.f64 d12,d12,d\\i",
            ".endif",
            ".endr",
            "bne 2b",
            mac=const MAC as usize,
            x=inout(reg)x.as_ptr()=>_, n=inout(reg)x.len()=>_,inout("d12")sum,
            out("d0")_,out("d1")_,out("d2")_,out("d3")_,
            out("d4")_,out("d5")_,out("d6")_,out("d7")_,
            out("d8")_,out("d9")_,out("d10")_,out("d11")_,
            options(nostack,readonly),
        );
    }
    sum
}

// Two independent RMSNorm rows. Conversions, products and additions
// alternate between rows. Neither sum is split into partial reductions.
#[cfg(all(target_arch = "arm", feature = "qwen-sums"))]
#[inline(never)]
pub(super) fn square_pair<const MAC: bool>(x: &[f32], y: &[f32]) -> [f64; 2] {
    assert!(!x.is_empty() && x.len() == y.len() && x.len() % 4 == 0);
    let (mut a, mut b) = (0.0f64, 0.0f64);
    // SAFETY: both pointers advance in groups of four f32, checked above.
    // VFP scalar mode is restored by every short-vector helper.
    unsafe {
        core::arch::asm!(
            "2:",
            "pld [{x},#128]",
            "pld [{y},#128]",
            "vldmia {x}!,{{s0-s3}}",
            "vldmia {y}!,{{s4-s7}}",
            "vcvt.f64.f32 d4,s0",
            "vcvt.f64.f32 d5,s4",
            "vcvt.f64.f32 d6,s1",
            "vcvt.f64.f32 d7,s5",
            "vcvt.f64.f32 d8,s2",
            "vcvt.f64.f32 d9,s6",
            "vcvt.f64.f32 d10,s3",
            "vcvt.f64.f32 d11,s7",
            ".if {mac} == 0",
            ".irp i,4,5,6,7,8,9,10,11",
            "vmul.f64 d\\i,d\\i,d\\i",
            ".endr",
            ".endif",
            "subs {n},{n},#4",
            ".if {mac}",
            "vmla.f64 d12,d4,d4",
            "vmla.f64 d13,d5,d5",
            "vmla.f64 d12,d6,d6",
            "vmla.f64 d13,d7,d7",
            "vmla.f64 d12,d8,d8",
            "vmla.f64 d13,d9,d9",
            "vmla.f64 d12,d10,d10",
            "vmla.f64 d13,d11,d11",
            ".else",
            "vadd.f64 d12,d12,d4",
            "vadd.f64 d13,d13,d5",
            "vadd.f64 d12,d12,d6",
            "vadd.f64 d13,d13,d7",
            "vadd.f64 d12,d12,d8",
            "vadd.f64 d13,d13,d9",
            "vadd.f64 d12,d12,d10",
            "vadd.f64 d13,d13,d11",
            ".endif",
            "bne 2b",
            mac=const MAC as usize,
            x=inout(reg)x.as_ptr()=>_, y=inout(reg)y.as_ptr()=>_,n=inout(reg)x.len()=>_,
            inout("d12")a, inout("d13")b,
            out("d0")_,out("d1")_,out("d2")_,out("d3")_,
            out("d4")_,out("d5")_,out("d6")_,out("d7")_,
            out("d8")_,out("d9")_,out("d10")_,out("d11")_,
            options(nostack,readonly),
        );
    }
    [a, b]
}

#[cfg(all(target_os = "none", feature = "qwen-short"))]
pub(crate) fn sum_three(out: &mut [f32], input: &[f32]) {
    assert!(out.len() == 128 && input.len() == 384);
    // The three 128-value planes are contiguous, read-only, and
    // separate from out. Preserve (a+b)+c without temporary stores.
    unsafe {
        core::arch::asm!(
            "vmrs {save},fpscr",
            "orr {tmp},{save},#0x70000",
            "vmsr fpscr,{tmp}",
            "2:",
            "vldmia {a}!,{{s8-s15}}",
            "vldmia {b}!,{{s16-s23}}",
            "vadd.f32 s8,s8,s16",
            "vldmia {c}!,{{s24-s31}}",
            "vadd.f32 s8,s8,s24",
            "subs {n},{n},#8",
            "vstmia {dst}!,{{s8-s15}}",
            "bne 2b",
            "vmsr fpscr,{save}",
            save=out(reg)_,tmp=out(reg)_,dst=inout(reg)out.as_mut_ptr()=>_,n=inout(reg)out.len()=>_,
            a=inout(reg)input.as_ptr()=>_,b=inout(reg)input.as_ptr().add(128)=>_,c=inout(reg)input.as_ptr().add(256)=>_,
            out("d4")_,out("d5")_,out("d6")_,out("d7")_,
            out("d8")_,out("d9")_,out("d10")_,out("d11")_,
            out("d12")_,out("d13")_,out("d14")_,out("d15")_,
            options(nostack),
        );
    }
}
