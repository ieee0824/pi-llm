// r0 dst, r1 a, r2 b, r3 positive number of columns, multiple of 32.
// VFP11 scalar bank: level, rounding offset, peak, second offset, 2 inverses, 2 scales.
// VMOV copies the aligned mantissas into GPRs without converting to int.
.text
.arm
.fpu vfp
.balign 32
.global qw_pack8_vfp
.type qw_pack8_vfp,%function
qw_pack8_vfp:
    push {r4-r11,r12,lr}
    vpush {d8-d11}
    vmrs r11,fpscr
    orr r4,r11,#0x70000
    vmsr fpscr,r4
    ldr r4,=Q_LEVEL
    vmov s0,r4
    ldr r4,=0x4b400000
    vmov s1,r4
.if Q_SIGN
    // The low 16 bits, shifted left, cancel the other rounding offset.
    // Both constants are even so ties-to-even is unchanged.
    ldr r4,=0x4b40b4c0
    vmov s3,r4
.elseif Q_L1==2
    ldr r4,=0x42fe0000
    vmov s3,r4
.endif

// Unsigned comparison of bits<<1 ignores the sign. Reject invalid
// inputs before VFP operations and overflowed inverses before packing.
.macro q_peak ptr, inv, scale, high
.if !Q_L1 || \high
    mov r10,#0
    .rept 4
        ldmia \ptr!,{r4-r9,r12,lr}
        .irp val,r4,r5,r6,r7,r8,r9,r12,lr
            cmp r10,\val,lsl #1
            movlo r10,\val,lsl #1
        .endr
    .endr
    sub \ptr,\ptr,#128
    cmp r10,#0xff000000
    bhs 8f
    movs r10,r10,lsr #1
.endif
.if Q_L1==1 || (Q_L1==2 && !\high)
    // Four consecutive 8-vectors, then a binary tree inside the bank.
    // f32 scalar destinations s0-s7 are not controlled by VFP LEN.
    vldmia \ptr!,{s8-s15}
    vabs.f32 s8,s8
    .rept 3
        vldmia \ptr!,{s16-s23}
        vabs.f32 s16,s16
        vadd.f32 s8,s8,s16
    .endr
    sub \ptr,\ptr,#128
    vadd.f32 s16,s8,s12
    vadd.f32 s8,s16,s18
    vadd.f32 s2,s8,s9
    vmov r12,s2
    .if \high
        // Nonzero peak * 16 (four more exponent units).
        cmp r10,#0
        addne r10,r10,#0x02000000
        cmp r12,r10
        movlo r12,r10
    .endif
    cmp r12,#0x7f000000
    bhs 8f
    movs r10,r12
.endif
    vmov s2,r10
    beq 4f
.if Q_L1==2 && \high
    vdiv.f32 \inv,s3,s2
    vdiv.f32 \scale,s2,s3
.else
    vdiv.f32 \inv,s0,s2
    vdiv.f32 \scale,s2,s0
.endif
    vmov r12,\inv
    cmp r12,#0x7f000000
    blo 5f
    mov r12,r12,lsl #1
    cmp r12,#0xff000000
    bhs 8f
    b 5f
4:
    vmov \inv,r10
    vmov \scale,r10
5:
.endm

.macro q_sign a,b,shift
    adds \a,\a,\b,lsl #16
    rsbmi \a,\a,#0
    orrmi r9,r9,#(15<<\shift)
    sub r10,r10,\a,lsl #3
    addmi r10,r10,\a
.endm

.macro q_pair x, y, low, high
    vmov r4,r5,\x
    vmov r6,r7,\y
.if Q_SIGN
    q_sign r4,r6,\low
    q_sign r5,r7,\high
.else
    add r4,r4,r6,lsl #16
    add r5,r5,r7,lsl #16
    add r4,r4,lr
    add r5,r5,lr
    sub r10,r10,r4,lsl #3
    sub r10,r10,r5,lsl #3
.endif
    stmia r0!,{r4,r5}
.endm
1:
    q_peak r1,s4,s6,0
    q_peak r2,s5,s7,1
.if Q_SIGN
    mov r10,#0x8000
.else
    // 128*65536 - bits(1.5*2^23), modulo 2^32.
    ldr lr,=0xb5400000
    ldr r10,=0x80008000
.endif
    mov r12,#4
2:
    vldmia r1!,{s8-s15}
    vldmia r2!,{s16-s23}
    vmul.f32 s8,s8,s4
    vmul.f32 s16,s16,s5
    vadd.f32 s8,s8,s1
.if Q_SIGN
    vadd.f32 s16,s16,s3
    mov r9,#0
.else
    vadd.f32 s16,s16,s1
.endif
    q_pair d4,d8,0,8
    q_pair d5,d9,16,24
    q_pair d6,d10,4,12
    q_pair d7,d11,20,28
.if Q_SIGN
    str r9,[r0],#4
.endif
    subs r12,r12,#1
    bne 2b
    str r10,[r0],#4
    vstmia r0!,{s6-s7}
    subs r3,r3,#32
    bne 1b
    mov r0,#0
    b 9f
8:
    mov r0,#1
9:
    vmsr fpscr,r11
    vpop {d8-d11}
    pop {r4-r11,r12,pc}
.ltorg
.size qw_pack8_vfp,.-qw_pack8_vfp
.purgem q_peak
.purgem q_pair
.purgem q_sign
