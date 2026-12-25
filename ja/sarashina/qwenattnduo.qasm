# Qwen grouped-query attention. Share each K/V row between two adjacent
# heads of the SAME KV group, at the SAME position. Each head has its own
# stable running statistics. No changes to BF16 storage or causal masks.
# Uniforms: pair?, [len, Q, K, V, Y, has_single?], [single jobs, ...].
mov.setf -, unif
brr.anyz -, :plain
nop
nop
nop
mov rb2, 1
ldi rb0, 16
ldi rb1, 0xffff0000
ldi rb6, 64
ldi rb7, 0x3e38aa3b
ldi rb9, 0xc2a00000
ldi rb10, 124
mov ra1, unif
mul24 r0, elem_num, 8
add ra5, unif, r0
mul24 r1, elem_num, 4
add ra2, unif, r1
add ra3, unif, r1
mov ra4, unif
.rep col, 2
    add ra5, ra5, 4; mov t0s, ra5
    ldi ra6+10*col, 0xff7fffff
    add ra5, ra5, rb10; mov t0s, ra5
    mov ra7+10*col, 0
    add ra5, ra5, 4; mov t0s, ra5
    mov ra20+4*col, 0; ldtmu0
    add ra5, ra5, rb10; mov t0s, ra5
    mov ra8+4*col, r4; ldtmu0
    mov ra9+4*col, r4; ldtmu0
    mov ra10+4*col, r4; ldtmu0
    mov ra11+4*col, r4
    mov ra21+4*col, 0
    mov ra22+4*col, 0
    mov ra23+4*col, 0
.endr
sub.setf ra1, ra1, 1
brr.anyz -, :dual_last
add ra2, ra2, rb6; mov t0s, ra2
add ra3, ra3, rb6; mov t0s, ra3
add ra2, ra2, rb6; mov t0s, ra2
.rep tail, 2
.if tail == 0
:dual_time
.else
:dual_last
.endif
ldtmu0
add ra3, ra3, rb6; mov t0s, ra3
shl r0, r4, rb0
and r1, r4, rb1; fmul r2, r0, ra8
fmul r3, r1, ra9; ldtmu0
.if tail == 0
    add ra2, ra2, rb6; mov t0s, ra2
.endif
shl rb12, r4, rb0; fmul r0, r0, ra12
and rb13, r4, rb1; fmul r1, r1, ra13
fadd ra18, r2, r3; ldtmu0
.if tail == 0
    add ra3, ra3, rb6; mov t0s, ra3
.endif
fadd ra19, r0, r1
shl r0, r4, rb0
and r1, r4, rb1; fmul r2, r0, ra10
fmul r3, r1, ra11; ldtmu0
.if tail == 0
    add ra2, ra2, rb6; mov t0s, ra2
.endif
fadd r0, r2, r3; fmul r2, r0, ra14
shl rb14, r4, rb0; fmul r3, r1, ra15
fadd r0, r0, ra18
fadd r1, r2, r3
and rb15, r4, rb1
fadd r1, r1, ra19
.rep shift, 4
    mov r2, r0<<(8>>shift)
    mov r3, r1<<(8>>shift)
    fadd r0, r0, r2
    fadd r1, r1, r3
.endr
fmul r0, r0, rb7
fmul ra18, r1, rb7
.rep col, 2
    .if col
        mov r0, ra18
    .endif
    fsub.setf r2, r0, ra6+10*col
    fmax ra6+10*col, r0, ra6+10*col
    fsub r3, 0, r2
    fmin r1, r2, r3
    fmax sfu_exp, r1, rb9
    mov r2, 1.0
    mov r3, 1.0
    mov.ifnn r2, r4
    mov.ifn r3, r4
    mov.ifz r2, 1.0
    .if col
        sub.setf ra1, ra1, rb2
    .endif
    fmul ra20+4*col, ra20+4*col, r2
    fmul ra21+4*col, ra21+4*col, r2
    fmul ra22+4*col, ra22+4*col, r2
    fmul ra23+4*col, ra23+4*col, r2
    fmul r2, ra7+10*col, r2
    fadd ra7+10*col, r2, r3; fmul r0, rb12, r3
    fadd ra20+4*col, ra20+4*col, r0; fmul r0, rb13, r3
    .if tail == 0 && col == 1
        brr.anynz -, :dual_time
    .endif
    fadd ra21+4*col, ra21+4*col, r0; fmul r0, rb14, r3
    fadd ra22+4*col, ra22+4*col, r0; fmul r0, rb15, r3
    fadd ra23+4*col, ra23+4*col, r0
.endr
.endr
.rep col, 2
    mov sfu_recip, ra7+10*col
    nop
    nop
    fmul r1, r4, ra7+10*col
    fsub r1, 2.0, r1
    fmul rb3+col, r4, r1
.endr
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
.rep col, 2
    .rep offset, 4
        fmul vpm, ra20+4*col+offset, rb3+col
    .endr
.endr
mov vw_setup, vdw_setup_1(0)
mov vw_setup, vdw_setup_0(8, 16, dma_h32(0,0))
mov vw_addr, ra4
mov -, vw_wait
mov mutex_rel, 0
mov.setf -, unif
brr.anynz -, :plain
nop
nop
nop
thrend
nop
nop
:plain
.set PIPELINE, 1
.include "qwenattn.qasm"
