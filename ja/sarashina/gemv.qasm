# Sarashina SFM2 GEMV. The TMU reads decoded bytes in their original order.
# A lane owns an output row. One word holds 4 consecutive biased codes.
# Uniforms 0..4: 16-row bundles, destination, code base, scales, input.
mov ra0, unif
mov ra1, unif
mov ra2, unif
mov ra3, unif
mov ra4, unif
# 5..10: k in bytes, scale stride in bytes, batch, input and output
# strides in bytes, number of quantization groups per row.
mov rb0, unif
mov rb1, unif
mov ra5, unif
mov rb2, unif
mov rb3, unif
mov ra6, unif
# 11..14: regular and final group sizes in units of 32 elements,
# steps to the next bundle's first code and scale.
mov ra7, unif
mov ra8, unif
mov rb4, unif
mov rb5, unif
mov rb6, 64
mov rb7, 4
mul24 r0, elem_num, rb0
mul24 r1, elem_num, rb1
add ra2, ra2, r0
add ra3, ra3, r1
:bundle
mov ra10, ra4
mov ra11, ra1
mov ra12, ra5
:batch
mov unif_addr, ra10
mov r0, ra2
mov ra13, ra3
mov ra14, ra6
mov ra15, 0
:group
sub.setf ra14, ra14, 1
mov r3, ra7
mov.ifz r3, ra8
mov ra16, r3
mov ra20, 0
mov ra21, 0
mov ra22, 0
mov ra23, 0
:chunk
.rep i, 3
    add r0, r0, rb7; mov t0s, r0
.endr
.rep i, 8
    ldtmu0
    mov ra18, r4
    .if i < 5
        add r0, r0, rb7; mov t0s, r0
    .else
        nop
    .endif
    sub r2, ra18.8ai, 8
    itof r2, r2
    fmul r2, r2, unif
    fadd ra20, ra20, r2
    sub r2, ra18.8bi, 8
    itof r2, r2
    fmul r2, r2, unif
    fadd ra21, ra21, r2
    sub r2, ra18.8ci, 8
    itof r2, r2
    fmul r2, r2, unif
    fadd ra22, ra22, r2
    sub r2, ra18.8di, 8
    itof r2, r2
    fmul r2, r2, unif
    fadd ra23, ra23, r2
.endr
sub.setf ra16, ra16, 1
brr.anynz -, :chunk
nop
nop
nop
mov t0s, ra13
add ra13, ra13, rb7
mov r1, ra20
mov r2, ra22
fadd r1, r1, ra21
fadd r2, r2, ra23
fadd r1, r1, r2
ldtmu0
fmul r2, r1, r4
fadd ra15, ra15, r2
sub.setf -, ra14, 0
brr.anynz -, :group
nop
nop
nop

# One complete VPM row and a single locked DMA per SIMD vector.
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
mov vpm, ra15
mov vw_setup, vdw_setup_1(0)
mov vw_setup, vdw_setup_0(1, 16, dma_h32(0,0))
mov vw_addr, ra11
mov -, vw_wait
mov mutex_rel, 0
sub.setf ra12, ra12, 1
brr.anynz -, :batch
add ra10, ra10, rb2
add ra11, ra11, rb3
nop

sub.setf ra0, ra0, 1
brr.anynz -, :bundle
add ra1, ra1, rb6
add ra2, ra2, rb4
add ra3, ra3, rb5

thrend
nop
nop
