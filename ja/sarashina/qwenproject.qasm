# FP32, K = 128 rows, D = 896 weights. Each of 8 QPUs computes
# 16 rows, streamed by input dimension. Preserve 8 partial sums.
mov ra0, unif
mov ra1, unif
mov ra2, unif
mov ra3, unif
mul24 r0, elem_num, 4
ldi rb0, 512
add ra0, ra0, r0
mov unif_addr, ra3
.rep i, 4
    add ra0, ra0, rb0; mov t0s, ra0
    mov ra8+i, 0
.endr
.rep i, WIDTH*8-4
    mov ra12+i, 0
.endr
ldtmu0
:chunk
.rep last, 2
    .rep j, 8
        .if !last || j<4
            add ra0, ra0, rb0; mov t0s, ra0
        .endif
        fmul r0, r4, unif
        .if WIDTH==2
            fadd ra8+j, ra8+j, r0; fmul r1, r4, unif
            .if !last || j<7
                fadd ra16+j, ra16+j, r1; ldtmu0
            .else
                fadd ra16+j, ra16+j, r1
            .endif
        .else
            .if !last || j<7
                fadd ra8+j, ra8+j, r0; ldtmu0
            .else
                fadd ra8+j, ra8+j, r0
            .endif
        .endif
    .endr
    .if !last
        sub.setf ra2, ra2, 1
        brr.anynz -, :chunk
        nop
        nop
        nop
    .endif
.endr
.rep a, WIDTH
    mov r0+a, ra8+a*8
    .rep i,7
        fadd r0+a, r0+a, ra9+a*8+i
    .endr
.endr
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
.rep a, WIDTH
    mov vpm, r0+a
.endr
mov vw_setup, vdw_setup_1(448)
mov vw_setup, vdw_setup_0(WIDTH,16,dma_h32(0,0))
mov vw_addr, ra1
mov -, vw_wait
mov mutex_rel, 0
thrend
nop
nop
