# Pixel A FP32. Eight programs each take a contiguous run of 16-row tiles.
# Uniforms: tile count, output address, packed address,
# followed by one copy of the 96 input scalars per tile.
mov ra0, unif
mov ra1, unif
shl r0, elem_num, 2
add r0, r0, unif
mov rb0, 64

:tile
mov r1, 0
.rep i, 3
    add r0, r0, rb0; mov t0s, r0
.endr
.rep i, 96
    ldtmu0
    fmul r2, r4, unif
    .if i < 93
        add r0, r0, rb0; mov t0s, r0
    .endif
    fadd r1, r1, r2
.endr

# Serialize use of the shared VPM row and its DMA controller.
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
mov vpm, r1
mov vw_setup, vdw_setup_1(0)
mov vw_setup, vdw_setup_0(1, 16, dma_h32(0,0))
mov vw_addr, ra1
mov -, vw_wait
mov mutex_rel, 0
sub.setf ra0, ra0, 1
brr.anynz -, :tile
add ra1, ra1, rb0
nop
nop

thrend
nop
nop
