# Two-position Qwen GQA. Split every set of seven query heads into
# 3+2+2. A triple consumes just one K/V stream, keeping the same reduction
# order as three single heads. Uniforms: triple?, then len/Q/K/V/Y for
# a triple, or the normal duo program's uniforms for a pair or single.
mov.setf -, unif
brr.anyz -, :regular_job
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
.rep col, 3
    add ra5, ra5, 4; mov t0s, ra5
    ldi rb16+col, 0xff7fffff
    add ra5, ra5, rb10; mov t0s, ra5
    mov rb19+col, 0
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
brr.anyz -, :triple_last
add ra2, ra2, rb6; mov t0s, ra2
add ra3, ra3, rb6; mov t0s, ra3
add ra2, ra2, rb6; mov t0s, ra2
.rep tail, 2
.if tail == 0
:triple_time
.else
:triple_last
.endif
ldtmu0
add ra3, ra3, rb6; mov t0s, ra3
shl r0, r4, rb0
and r1, r4, rb1; fmul r2, r0, ra8
fmul r3, r1, ra9; ldtmu0
.if tail == 0
    add ra2, ra2, rb6; mov t0s, ra2
.endif
fadd ra0, r2, r3; fmul r2, r0, ra12
shl rb12, r4, rb0; fmul r3, r1, ra13
fadd ra6, r2, r3; fmul r2, r0, ra16
and rb13, r4, rb1; fmul r3, r1, ra17
fadd ra7, r2, r3; ldtmu0
.if tail == 0
    add ra3, ra3, rb6; mov t0s, ra3
.endif
shl r0, r4, rb0
and r1, r4, rb1; fmul r2, r0, ra10
fmul r3, r1, ra11; ldtmu0
.if tail == 0
    add ra2, ra2, rb6; mov t0s, ra2
.endif
fadd rb22, r2, r3; fmul r2, r0, ra14
shl rb14, r4, rb0; fmul r3, r1, ra15
fadd rb23, r2, r3; fmul r2, r0, ra18
and rb15, r4, rb1; fmul r3, r1, ra19
fadd r2, r2, r3
fadd r0, rb22, ra0
fadd r1, rb23, ra6
fadd r2, r2, ra7
.rep shift, 4
    .rep index, 3
        mov r3, (r0+index)<<(8>>shift)
        fadd r0+index, r0+index, r3
    .endr
.endr
fmul r0, r0, rb7
fmul ra6, r1, rb7
fmul ra7, r2, rb7
.rep col, 3
    .if col
        mov r0, ra5+col
    .endif
    fsub.setf r2, r0, rb16+col
    fmax rb16+col, r0, rb16+col
    fsub r3, 0, r2
    fmin r1, r2, r3
    fmax sfu_exp, r1, rb9
    mov r2, 1.0
    mov r3, 1.0
    mov.ifnn r2, r4
    mov.ifn r3, r4
    mov.ifz r2, 1.0
    .if col == 2
        sub.setf ra1, ra1, rb2
    .endif
    fmul ra20+4*col, ra20+4*col, r2
    fmul ra21+4*col, ra21+4*col, r2
    fmul ra22+4*col, ra22+4*col, r2
    fmul ra23+4*col, ra23+4*col, r2
    fmul r2, rb19+col, r2
    fadd rb19+col, r2, r3; fmul r0, rb12, r3
    fadd ra20+4*col, ra20+4*col, r0; fmul r0, rb13, r3
    .if tail == 0 && col == 2
        brr.anynz -, :triple_time
    .endif
    fadd ra21+4*col, ra21+4*col, r0; fmul r0, rb14, r3
    fadd ra22+4*col, ra22+4*col, r0; fmul r0, rb15, r3
    fadd ra23+4*col, ra23+4*col, r0
.endr
.endr
.rep col, 3
    mov sfu_recip, rb19+col
    nop
    nop
    fmul r1, r4, rb19+col
    fsub r1, 2.0, r1
    fmul rb3+col, r4, r1
.endr
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
.rep col, 3
    .rep offset, 4
        fmul vpm, ra20+4*col+offset, rb3+col
    .endr
.endr
mov vw_setup, vdw_setup_1(0)
mov vw_setup, vdw_setup_0(12, 16, dma_h32(0,0))
mov vw_addr, ra4
mov -, vw_wait
mov mutex_rel, 0
thrend
nop
nop
:regular_job
.include "qwenattnduo.qasm"
