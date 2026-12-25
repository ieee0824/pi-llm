//! Four adjacent RoPE pairs per VFP operation. Always restore FPSCR
//! before returning, even when the following code also uses short vectors.
use super::super::{u32at, ROPE};
use super::{Attn, CTX, D, HEAD, KV, QKV};
use core::fmt::Write;
const _: () = assert!(HEAD == 64 && QKV == 1152 && D + KV == 16 * 64 && KV == 128);

core::arch::global_asm!(
    r#"
    .text
    .arm
    .fpu vfp
    .balign 32
    .global qw_turn
    .type qw_turn, %function
qw_turn:
    push {r4-r10,lr}
    vpush {d8-d15}
    vmrs r10,fpscr
    bic r3,r10,#0x00370000
    orr r3,r3,#0x00030000
    vmsr fpscr,r3
    mov r8,#8
1:
    vldmia r2!, {s8-s15}
    mov r4,r0
    add r5,r0,#128
    mov r6,r1
    add r7,r1,#128
    mov r9,#16
2:
    vldmia r4,{s16-s19}
    vldmia r5,{s20-s23}
    vldmia r6,{s24-s27}
    vldmia r7,{s28-s31}
    vadd.f32 s16,s16,s24
    vadd.f32 s20,s20,s28
    vmul.f32 s24,s16,s8
    vmul.f32 s28,s16,s12
    vmls.f32 s24,s20,s12
    vmla.f32 s28,s20,s8
    add r6,r6,#256
    add r7,r7,#256
    vstmia r4,{s24-s27}
    vstmia r5,{s28-s31}
    add r4,r4,#256
    add r5,r5,#256
    subs r9,r9,#1
    bne 2b
    add r0,r0,#16
    add r1,r1,#16
    subs r8,r8,#1
    bne 1b
    vmsr fpscr,r10
    vpop {d8-d15}
    pop {r4-r10,pc}
    .size qw_turn,.-qw_turn

    .balign 32
    .global qw_scatter
    .type qw_scatter, %function
qw_scatter:
    push {r4-r11,lr}
    mov r12,#0xff000000
    add r3,r0,#64
1:
    .rept 4
    ldmia r0!,{r4,r6,r8,r10}
    ldmia r3!,{r5,r7,r9,r11}
    cmp r12,r4,lsl #1
    cmphi r12,r5,lsl #1
    cmphi r12,r6,lsl #1
    cmphi r12,r7,lsl #1
    cmphi r12,r8,lsl #1
    cmphi r12,r9,lsl #1
    cmphi r12,r10,lsl #1
    cmphi r12,r11,lsl #1
    bls 2f
    stmia r1!,{r4-r11}
    .endr
    add r0,r0,#64
    add r3,r3,#64
    subs r2,r2,#32
    bne 1b
2:
    mov r0,r2
    pop {r4-r11,pc}
    .size qw_scatter,.-qw_scatter
"#,
    options(raw)
);

extern "C" {
    fn qw_turn(x: *mut f32, bias: *const f32, angles: *const f32);
    fn qw_scatter(src: *const f32, y: *mut f32, n: usize) -> usize;
}
pub(super) fn prepare(z: &mut [f32], bias: &[f32], pos: usize) {
    assert!(z.len() == QKV && bias.len() == QKV && pos < CTX);
    let mut angles = [[0f32; 8]; 8];
    for i in 0..32 {
        let p = (pos * 32 + i) * 8;
        angles[i / 4][i % 4] = f32::from_bits(u32at(ROPE, p));
        angles[i / 4][i % 4 + 4] = f32::from_bits(u32at(ROPE, p + 4));
    }
    // 16 consecutive Q/K heads, each two disjoint 32-element halves.
    // V has only the bias addition and no rotation.
    unsafe { qw_turn(z.as_mut_ptr(), bias.as_ptr(), angles.as_ptr().cast()) }
    super::super::vector::combine::<false>(&mut z[D + KV..], &bias[D + KV..]);
}
pub(super) fn scatter(src: &[f32], y: &mut [f32]) -> Result<(), u32> {
    assert!(src.len() == y.len() && !src.is_empty() && src.len() % 32 == 0);
    // Reads exactly two 16-element rows per step. A nonfinite word
    // rejects the entire output before the next layer may read it.
    match unsafe { qw_scatter(src.as_ptr(), y.as_mut_ptr(), y.len()) } {
        0 => Ok(()),
        _ => Err(14),
    }
}
pub(super) fn check(out: &mut impl Write) -> Result<(), u32> {
    let mut bias = [0f32; QKV];
    for (i, x) in bias.iter_mut().enumerate() {
        *x = (i % 43) as f32 / 19. - 1.1
    }
    for t in [0, 1, 98, 1023, CTX - 1] {
        let mut z = [0f32; QKV];
        for (i, x) in z.iter_mut().enumerate() {
            *x = ((i * 17 + t) % 311) as f32 / 75. - 1.65
        }
        let mut base = z;
        Attn::prepare(&mut base, &bias, t, D + KV);
        prepare(&mut z, &bias, t);
        for (i, (a, b)) in base.iter().zip(&z).enumerate() {
            if a.to_bits() != b.to_bits() {
                let _ = write!(
                    out,
                    "FAULT rotary t={t} i={i} want={:08x} got={:08x}\r\n",
                    a.to_bits(),
                    b.to_bits()
                );
                return Err(21);
            }
        }
    }
    let mut row = [0.; 64];
    let mut out = [0.; 64];
    for (i, x) in row.iter_mut().enumerate() {
        *x = i as f32;
    }
    scatter(&row, &mut out)?;
    for (i, v) in out.iter().enumerate() {
        if *v != row[i / 32 * 32 + i % 2 * 16 + i % 32 / 2] {
            return Err(22);
        }
    }
    for i in 0..64 {
        row[i] = if i % 2 == 0 {
            f32::NEG_INFINITY
        } else {
            f32::NAN
        };
        if scatter(&row, &mut out).is_ok() {
            return Err(23);
        }
        row[i] = 0.;
    }
    Ok(())
}
