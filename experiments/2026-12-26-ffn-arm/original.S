    .global qw_mul_checked
    .type qw_mul_checked, %function
qw_mul_checked:
    push {r4-r10,lr}
    vpush {d8-d11}
    vmrs lr,fpscr
    orr r3,lr,#0x70000
    vmsr fpscr,r3
    mov r12,#0xff000000
2:
    pld [r0,#96]
    pld [r1,#96]
    ldmia r0,{r3-r10}
    vldmia r1,{s16-s23}
    .if 1
    @ No store before the last finite test. FPSCR is restored on failure.
    vldmia r0!,{s8-s15}
    vmul.f32 s16,s16,s8
    .endif
    cmp r12,r3,lsl #1
    cmphi r12,r4,lsl #1
    cmphi r12,r5,lsl #1
    cmphi r12,r6,lsl #1
    cmphi r12,r7,lsl #1
    cmphi r12,r8,lsl #1
    cmphi r12,r9,lsl #1
    cmphi r12,r10,lsl #1
    bls 3f
    .if !1
    vldmia r0!,{s8-s15}
    vmul.f32 s16,s16,s8
    .endif
    subs r2,r2,#8
    vstmia r1!,{s16-s23}
    bne 2b
3:
    vmsr fpscr,lr
    vpop {d8-d11}
    mov r0,r2
    pop {r4-r10,pc}
    .size qw_mul_checked,.-qw_mul_checked
