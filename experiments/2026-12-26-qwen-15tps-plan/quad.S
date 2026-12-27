@ H12. Keep the source test and the first failing 8-word block identical
@ to qw_mul_checked. Only use the wide path for complete 32-word tiles.
@ PAIR_WRITES is set by the caller. This study always uses early multiply.
.syntax unified
.arm
.fpu vfp
.text
.balign 32
.global qw_mul_checked
.type qw_mul_checked, %function
qw_mul_checked:
.if PAIR_WRITES
    push {r4-r12,lr}
    vpush {d8-d15}
.else
    push {r4-r10,lr}
    vpush {d8-d11}
.endif
    vmrs lr,fpscr
    orr r3,lr,#0x70000
    vmsr fpscr,r3
    mov r12,#0xff000000
.if PAIR_WRITES
    mov r11,r1
.endif
.macro up_eight dest, last, fail, duo, odd
    ldmia r0,{r3-r10}
.if \duo
    vldmia r11!,{\dest-\last}
.else
    vldmia r1,{\dest-\last}
.endif
    vldmia r0!,{s8-s15}
    vmul.f32 \dest,\dest,s8
    cmp r12,r3,lsl #1
    cmphi r12,r4,lsl #1
    cmphi r12,r5,lsl #1
    cmphi r12,r6,lsl #1
    cmphi r12,r7,lsl #1
    cmphi r12,r8,lsl #1
    cmphi r12,r9,lsl #1
    cmphi r12,r10,lsl #1
    bls \fail
.if !\duo
    vstmia r1!,{s16-s23}
.elseif \odd
    vstmia r1!,{s16-s31}
.endif
.endm
    tst r2,#31
    bne 4f
2:
    cmp r2,#32
    bls 5f
    .irp n,128,160,192,224
        pld [r0,#\n]
        pld [r1,#\n]
    .endr
5:
    up_eight s16,s23,3f,PAIR_WRITES,0
.if PAIR_WRITES
    up_eight s24,s31,6f,1,1
.else
    up_eight s16,s23,6f,0,1
.endif
    up_eight s16,s23,7f,PAIR_WRITES,0
.if PAIR_WRITES
    up_eight s24,s31,8f,1,1
.else
    up_eight s16,s23,8f,0,1
.endif
    subs r2,r2,#32
    bne 2b
3:
    vmsr fpscr,lr
.if PAIR_WRITES
    vpop {d8-d15}
    mov r0,r2
    pop {r4-r12,pc}
.else
    vpop {d8-d11}
    mov r0,r2
    pop {r4-r10,pc}
.endif
6:
.if PAIR_WRITES
    vstmia r1,{s16-s23}
.endif
    sub r2,r2,#8
    b 3b
7:
    sub r2,r2,#16
    b 3b
8:
.if PAIR_WRITES
    vstmia r1,{s16-s23}
.endif
    sub r2,r2,#24
    b 3b
4:
    up_eight s16,s23,3b,0,0
    subs r2,r2,#8
    bne 4b
    b 3b
    .size qw_mul_checked,.-qw_mul_checked
    .purgem up_eight
