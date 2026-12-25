# Online GQA. One 16-lane job owns all 64 dimensions of one query.
# One QPU may receive a second job; no cross-QPU sums or shared state.
# Uniforms: jobs; for each job: live positions, Q, K, V, output.
mov ra0, unif
mov rb2, 1
ldi rb0, 16
ldi rb1, 0xffff0000
ldi rb6, 64
ldi rb7, 0x3e38aa3b
ldi rb9, 0xc2a00000
.ifset SLACK
    ldi rb8, SLACK
.endif
ldi rb10, 124
:next_query
mov ra1, unif
mul24 r0, elem_num, 8
add ra8, unif, r0
mul24 r1, elem_num, 4
add ra2, unif, r1
add ra3, unif, r1
mov ra4, unif
add ra8, ra8, 4; mov t0s, ra8
ldi ra6, 0xff7fffff
add ra8, ra8, rb10; mov t0s, ra8
mov ra7, 0
add ra8, ra8, 4; mov t0s, ra8
mov ra20, 0; ldtmu0
mov t0s, ra8
mov ra8, r4; ldtmu0
mov ra9, r4; ldtmu0
mov ra10, r4; ldtmu0
mov ra11, r4
mov ra21, 0
mov ra22, 0
mov ra23, 0
.ifset PIPELINE
    .set STEPS, 2
    sub.setf ra1, ra1, 1
    brr.anyz -, :last
.else
    .set STEPS, 1
    :time
.endif
add ra2, ra2, rb6; mov t0s, ra2
add ra3, ra3, rb6; mov t0s, ra3
add ra2, ra2, rb6; mov t0s, ra2
.rep tail, STEPS
.ifset PIPELINE
    .if tail == 0
        :time
    .else
        :last
    .endif
.endif
.set ahead, STEPS == 2 && tail == 0
ldtmu0
add ra3, ra3, rb6; mov t0s, ra3
shl r0, r4, rb0
and r1, r4, rb1; fmul r2, r0, ra8
fmul r3, r1, ra9; ldtmu0
.if ahead
    add ra2, ra2, rb6; mov t0s, ra2
.endif
shl rb12, r4, rb0
fadd r2, r2, r3
and rb13, r4, rb1; ldtmu0
.if ahead
    add ra3, ra3, rb6; mov t0s, ra3
.endif
shl r0, r4, rb0
and r1, r4, rb1; fmul r0, r0, ra10
fmul r1, r1, ra11; ldtmu0
.if ahead
    add ra2, ra2, rb6; mov t0s, ra2
.endif
fadd r3, r0, r1
fadd r0, r2, r3
shl rb14, r4, rb0
mov r1, r0<<8
fadd r0, r0, r1
and rb15, r4, rb1
mov r1, r0<<4
fadd r0, r0, r1
nop
mov r1, r0<<2
fadd r0, r0, r1
nop
mov r1, r0<<1
fadd r0, r0, r1
fmul r0, r0, rb7
# All lanes agree after reducing the complete vector. Only change the
# scale of a partial numerator and denominator together. The final
# position can always take the general path, even with a lagged base.
.ifset SLACK
    .set QUICK, tail == 0
.else
    .set QUICK, 0
.endif
.if QUICK
    fsub r2, r0, ra6
    fsub.setf -, rb8, r2
    fsub.ifn r2, 0, r2
    brr.anyn -, :rebase
    fmax sfu_exp, r2, rb9
    sub.setf ra1, ra1, rb2
    nop
    fadd ra7, ra7, r4; fmul r1, rb12, r4
    fadd ra20, ra20, r1; fmul r1, rb13, r4
    brr.anynz -, :time
    fadd ra21, ra21, r1; fmul r1, rb14, r4
    fadd ra22, ra22, r1; fmul r1, rb15, r4
    fadd ra23, ra23, r1
.else
# alpha rescales the old sum; beta is the weight of this position.
# Do not accumulate an SFU approximation to exp2(0) on every step.
fsub.setf r2, r0, ra6
fmax ra6, r0, ra6
fsub r3, 0, r2
fmin r1, r2, r3
fmax sfu_exp, r1, rb9
mov r2, 1.0
mov r3, 1.0
mov.ifnn r2, r4
mov.ifn r3, r4
mov.ifz r2, 1.0
sub.setf ra1, ra1, rb2
fmul ra20, ra20, r2
fmul ra21, ra21, r2
fmul ra22, ra22, r2
fmul ra23, ra23, r2
fmul r2, ra7, r2
fadd ra7, r2, r3; fmul r0, rb12, r3
fadd ra20, ra20, r0; fmul r0, rb13, r3
.if tail == 0
    brr.anynz -, :time
.endif
fadd ra21, ra21, r0; fmul r0, rb14, r3
fadd ra22, ra22, r0; fmul r0, rb15, r3
fadd ra23, ra23, r0
.endif
.endr
mov sfu_recip, ra7
sub.setf ra0, ra0, 1
nop
fmul r1, r4, ra7
fsub r1, 2.0, r1
fmul r1, r4, r1
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
fmul vpm, ra20, r1
fmul vpm, ra21, r1
fmul vpm, ra22, r1
fmul vpm, ra23, r1
.ifset PARTIAL
    # 64 normalized values followed by the base-2 maximum and the
    # sum at this scale, each broadcast to the whole SIMD register.
    mov vpm, ra6
    mov vpm, ra7
    mov vw_setup, vdw_setup_1(0)
    mov vw_setup, vdw_setup_0(6, 16, dma_h32(0,0))
.else
    mov vw_setup, vdw_setup_1(0)
    mov vw_setup, vdw_setup_0(4, 16, dma_h32(0,0))
.endif
mov vw_addr, ra4
mov -, vw_wait
mov mutex_rel, 0
brr.anynz -, :next_query
nop
nop
nop
thrend
nop
nop
.ifset SLACK
:rebase
    # r4 = exp2(base - score), the new position has exact weight 1.
    mov ra6, r0; fmul r0, ra7, r4
    fadd ra7, r0, 1.0; fmul r0, ra20, r4
    fadd ra20, r0, rb12; fmul r0, ra21, r4
    brr.anynz -, :time
    fadd ra21, r0, rb13; fmul r0, ra22, r4
    fadd ra22, r0, rb14; fmul r0, ra23, r4
    fadd ra23, r0, rb15
    brr -, :last
    nop
    nop
    nop
.endif
