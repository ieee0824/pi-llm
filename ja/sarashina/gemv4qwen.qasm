# Interleaved QW41. Four consecutive workers read a strip of 64 rows.
# Each group has four words of eight nibbles, then the FP32 scale.
# r0 corrects the VC4 normalized byte to the exact nibble. QPU self
# test checks all sixteen values before inference.
mov ra0, unif
mov ra1, unif
mov ra2, unif
mov ra3, unif
mov ra4, unif
mov rb0, unif
.rep i, 4
    mov -, unif
.endr
sub ra6, unif, 1
ldi rb8, 0x0f0f0f0f
ldi rb6, 256
ldi rb11, 1280
ldi rb12, 512
ldi r0, 0x437f0001
ldi ra7, 0x41000000
ldi rb16, 0x41000000
mul24 r1, elem_num, rb0
add ra2, ra2, r1
add ra3, ra3, r1
ldi ra12, vdw_setup_0(4, 16, dma_h32(0,0))
ldi rb13, 0x007fff80
ldi rb15, 1024
mov ra9, 0
mov ra10, 0
mov ra11, 0
mov ra13, 4
:bundle
mov unif_addr, ra4
add ra2, ra2, rb6; mov t0s, ra2
mov rb14, ra6
add ra2, ra2, rb6; mov t0s, ra2
mov ra15, 0
add ra2, ra2, rb6; mov t0s, ra2
ldtmu0
:group
.rep tail, 2
    .rep word, 4
        # Drain the oldest read before refilling the 3-entry window.
        and ra18, r4, rb8
        .if word == 0
            add ra2, ra2, rb12; mov t0s, ra2
        .elseif word == 1
            add ra3, ra3, rb11; mov t0s, ra3
        .elseif tail == 0
            add ra2, ra2, rb6; mov t0s, ra2
        .else
            nop
        .endif
        shr r1, r4, 4; fmul r2, ra18.8af, r0
        and ra19, r1, rb8
        fsub r3, r2, rb16; fmul r2, ra18.8bf, r0
        # Product j is multiplied as j+1 is centered. On the first
        # word the first four products initialize the accumulators.
        .if word == 0
            fsub r3, r2, ra7; fmul rb20, r3, unif
            mov r1, 1; fmul r2, ra18.8cf, r0
            fsub r3, r2, ra7; fmul rb21, r3, unif
            sub.setf rb14, rb14, r1; fmul r2, ra18.8df, r0
            fsub r3, r2, ra7; fmul rb22, r3, unif
            fmul r2, ra19.8af, r0
            fsub r3, r2, ra7; fmul rb23, r3, unif
            fmul r2, ra19.8bf, r0
        .else
            fsub r3, r2, ra7; fmul r1, r3, unif
            fadd rb20, rb20, r1; fmul r2, ra18.8cf, r0
            fsub r3, r2, ra7; fmul r1, r3, unif
            fadd rb21, rb21, r1; fmul r2, ra18.8df, r0
            fsub r3, r2, ra7; fmul r1, r3, unif
            fadd rb22, rb22, r1; fmul r2, ra19.8af, r0
            fsub r3, r2, ra7; fmul r1, r3, unif
            fadd rb23, rb23, r1; fmul r2, ra19.8bf, r0
        .endif
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb20, rb20, r1; fmul r2, ra19.8cf, r0
        fsub r3, r2, ra7; fmul r1, r3, unif
        .if word == 3
            fadd ra21, rb21, r1; fmul r2, ra19.8df, r0
        .else
            fadd rb21, rb21, r1; fmul r2, ra19.8df, r0
        .endif
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb22, rb22, r1; fmul r1, r3, unif
        .if word == 3
            fadd ra23, rb23, r1; ldtmu0
        .else
            fadd rb23, rb23, r1; ldtmu0
        .endif
    .endr
    .if tail == 0
        add ra2, ra2, rb6; mov t0s, ra2
    .endif
    fadd r1, rb20, ra21
    fadd r2, rb22, ra23
    .if tail == 0
        brr.anynz -, :group
    .endif
    fadd r1, r1, r2
    fmul r2, r1, r4
    .if tail == 0
        fadd ra15, ra15, r2; ldtmu0
    .else
        fadd ra15, ra15, r2
    .endif
.endr
# Save the last four successive 16-row bundles. If either the tile
# or the queue is finished, flush the populated suffix of VPM rows 0:4.
sub.setf ra0, ra0, 1
sub ra13, ra13, 1
mov r2, 0
mov.ifnz r2, ra13
mov ra8, ra9
sub.setf -, r2, 0
brr.anynz -, :bundle
mov ra9, ra10
mov ra10, ra11
mov ra11, ra15
# Each unused row reduces UNITS by 1 and increases starting Y by 1.
mul24 r2, ra13, rb13
sub r2, ra12, r2
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
mov vpm, ra8
mov vpm, ra9
mov vpm, ra10
mov vpm, ra11
mov vw_setup, vdw_setup_1(192)
mov vw_setup, r2
mov vw_addr, ra1
mov -, vw_wait
mov mutex_rel, 0
sub.setf -, ra0, 0
brr.anynz -, :bundle
add ra1, ra1, rb15
mov ra13, 4
nop
thrend
nop
nop
