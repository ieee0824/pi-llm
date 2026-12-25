// VFP11 SiLU, r0 = src, r1 = dst (disjoint or identical), r2 = length
// (positive multiple of 8), r3 = four reduction + seven polynomial constants.
// Returns the number of untouched elements; the caller handles exceptional
// groups using the original scalar reduction and may resume after them.
.text
.arm
.fpu vfp
.balign 32
.global qw_gate_run
.type qw_gate_run,%function
qw_gate_run:
    push {r4-r11,r12,lr}
    vpush {d8-d15}
    vmrs lr,fpscr
    orr r12,lr,#0x70000
    vmsr fpscr,r12

.macro fits8
    cmp r12,r4,lsl #1
    cmphs r12,r5,lsl #1
    cmphs r12,r6,lsl #1
    cmphs r12,r7,lsl #1
    cmphs r12,r8,lsl #1
    cmphs r12,r9,lsl #1
    cmphs r12,r10,lsl #1
    cmphs r12,r11,lsl #1
.endm
1:
    // Unsigned magnitude comparison also stops on NaNs and infinities.
    ldmia r0,{r4-r11}
    ldr r12,=0x85400000
    fits8
    blo 2f
    vldmia r3!,{s0-s3}
    vldmia r0,{s8-s15}
    vmul.f32 s16,s8,s0
    vadd.f32 s24,s16,s1
    // 12582912+127 has unit spacing. The mantissa already contains
    // the biased exponent. Preserve these bits before recovering n.
    vmov r4,r5,d12
    vmov r6,r7,d13
    vmov r8,r9,d14
    vmov r10,r11,d15
    vsub.f32 s24,s24,s1
    vsub.f32 s16,s16,s24
    vneg.f32 s8,s8
    // VFPv2 MAC is non-fused. Keep the two rounding points.
    vmls.f32 s8,s24,s2
    vmla.f32 s8,s24,s3
    .irp r,r4,r5,r6,r7,r8,r9,r10,r11
        mov \r,\r,lsl #23
    .endr
    vmov d12,r4,r5
    vmov d13,r6,r7
    vmov d14,r8,r9
    vmov d15,r10,r11
    // Ties-to-even and truncation after +/-0.5 can disagree at a
    // half-integer and at the predecessor of 0.5. Reject both cases.
    vmov r4,r5,d8
    vmov r6,r7,d9
    vmov r8,r9,d10
    vmov r10,r11,d11
    ldr r12,=0x7dfffffd
    fits8
    blo 2f
    vldmia r3,{s0-s6}
    sub r3,r3,#16
    vmul.f32 s16,s8,s0
    vadd.f32 s16,s16,s1
    .irp coef,s2,s3,s4,s5,s6,s6
        vmul.f32 s16,s16,s8
        vadd.f32 s16,s16,\coef
    .endr
    vmul.f32 s16,s16,s24
    vldmia r0!,{s8-s15}
    vadd.f32 s16,s16,s6
    vdiv.f32 s8,s8,s16
    vstmia r1!,{s8-s15}
    subs r2,r2,#8
    bne 1b
2:
    mov r0,r2
    vmsr fpscr,lr
    vpop {d8-d15}
    pop {r4-r11,r12,pc}
.ltorg
.size qw_gate_run,.-qw_gate_run
.purgem fits8
