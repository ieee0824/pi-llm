# Diagnostic only. 12 QPUs * 16 lanes * 3360 words = a 4608 x 896
# QW41 gate including its 32-bit scales. Each worker owns one DMA row.
# Uniforms: output base, first 64 bytes, byte step.
mov ra0, unif
mov ra1, unif
mov rb1, unif
shl r0, elem_num, 2
add r0, ra1, r0
mov r1, 0
ldi ra2, 419
# Four requests per TMU. Never consume a speculative last line.
.rep i, 4
    add r0, r0, rb1; mov t0s, r0
    add r0, r0, rb1; mov t1s, r0
.endr
:next
.rep i, 4
    ldtmu0
    xor r1, r1, r4
    add r0, r0, rb1; mov t0s, r0
    ldtmu1
    xor r1, r1, r4
    add r0, r0, rb1; mov t1s, r0
.endr
sub.setf ra2, ra2, 1
brr.anynz -, :next
nop
nop
nop
.rep i, 4
    ldtmu0
    xor r1, r1, r4
    ldtmu1
    xor r1, r1, r4
.endr
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
mov vpm, r1
mov vw_setup, vdw_setup_1(0)
mov vw_setup, vdw_setup_0(1,16,dma_h32(0,0))
mov vw_addr, ra0
mov -, vw_wait
mov mutex_rel, 0
thrend
nop
nop
