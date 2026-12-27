// r0: gate[2][4864], r1: completed up[2][4608], r2: raw[4864][2].
// Keep all the arithmetic of qw_mul_checked, including vector length,
// finite-input checks, and restoring FPSCR on both return paths.
.ifdef FEED_SPAN
// r3 is the number of elements in one up row (3072 or 1536).
// r0 and r2 already point at the first element in this panel.
.section .text.qw_feed_span,"ax",%progbits
.arm
.fpu vfp
.balign 32
.global qw_feed_span
.type qw_feed_span,%function
qw_feed_span:
.else
.section .text.qw_feed_checked,"ax",%progbits
.arm
.fpu vfp
.balign 32
.global qw_feed_checked
.type qw_feed_checked,%function
qw_feed_checked:
.endif
    push {r4-r12,lr}
    vpush {d8-d15}
    vmrs lr,fpscr
.ifdef FEED_SPAN
    push {r3,lr}
    orr r12,lr,#0x70000
    vmsr fpscr,r12
    mov lr,r3,lsl #2
.else
    orr r3,lr,#0x70000
    vmsr fpscr,r3
    mov r3,#4608
.endif
    mov r12,#0xff000000
.macro feed_step, lane, last
    cmp r3,#24
    bls 2f
    pld [r0,#96]
    pld [r1,#96]
2:
    ldmia r1,{r4-r11}
    vldmia r0,{s\lane-s\last}
    vldmia r1,{s8-s15}
    vmul.f32 s\lane,s\lane,s8
    cmp r12,r4,lsl #1
    cmphi r12,r5,lsl #1
    cmphi r12,r6,lsl #1
    cmphi r12,r7,lsl #1
    cmphi r12,r8,lsl #1
    cmphi r12,r9,lsl #1
    cmphi r12,r10,lsl #1
    cmphi r12,r11,lsl #1
    bls 3f
.endm
1:
    feed_step 16,23
    add r0,r0,#19456
.ifdef FEED_SPAN
    add r1,r1,lr
.else
    add r1,r1,#18432
.endif
    feed_step 24,31
    vstmia r0,{s24-s31}
    sub r0,r0,#19456
.ifdef FEED_SPAN
    sub r1,r1,lr
.else
    sub r1,r1,#18432
.endif
    vstmia r0!,{s16-s23}
    add r1,r1,#32
    vmov r4,r6,d8
    vmov r5,r7,d12
    vmov r8,r10,d9
    vmov r9,r11,d13
    stmia r2!,{r4-r11}
    vmov r4,r6,d10
    vmov r5,r7,d14
    vmov r8,r10,d11
    vmov r9,r11,d15
    subs r3,r3,#8
    stmia r2!,{r4-r11}
    bne 1b
3:
.ifdef FEED_SPAN
    pop {r1,lr}
.endif
    vmsr fpscr,lr
    mov r0,r3
    vpop {d8-d15}
    pop {r4-r12,pc}
.ifdef FEED_SPAN
.size qw_feed_span,.-qw_feed_span
.else
.size qw_feed_checked,.-qw_feed_checked
.endif
