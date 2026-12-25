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
.ifset Q_SCAN
    mov rb6, unif
    mov rb11, unif
    mov rb12, unif
    mov rb15, unif
.else
    .ifset CROSS
        mov rb1, unif
    .else
        mov -, unif
    .endif
    .rep i, 3
        mov -, unif
    .endr
.endif
sub ra6, unif, 1
ldi rb8, 0x0f0f0f0f
.ifset Q_SCAN
    .set PASSES, 2
    mov rb18, unif
.else
ldi rb6, 256
.ifset HALF_SCALE
    ldi rb11, 2560
    .set PASSES, 3
.else
    ldi rb11, 1280
    .set PASSES, 2
.endif
ldi rb12, 512
.endif
.ifset CENTER_GROUP
    ldi r5rep, 0xf0f0f0f0
    ldi rb17, 0x437f0001
    ldi rb18, 0x3d800000
    mov ra16, 1
.else
    ldi r0, 0x437f0001
.endif
.ifset HIGH_MASK
    # Keep the high nibble in place. The unpacked byte is 16 times
    # larger, hence the exponent reduced by four. All lanes use one literal.
    ldi r5rep, 0x417f0001
    ldi rb17, 0xf0f0f0f0
    .set HIGH_FACTOR, r5
.else
    .set HIGH_FACTOR, r0
.endif
ldi ra7, 0x41000000
ldi rb16, 0x41000000
mul24 r1, elem_num, rb0
.ifset Q_GATHER
    # A single bundle of independent candidate IDs. Read the base
    # address and the stride of each row, preserving all code planes.
    add t0s, ra2, r1
    add t0s, ra3, r1
    ldtmu0
    mov ra2, r4; ldtmu0
    mov rb6, r4
    add rb12, r4, r4
    shl r1, r4, 2
    add ra3, ra2, r1
    add rb11, r1, r4
.else
    add ra2, ra2, r1
    add ra3, ra3, r1
.endif
ldi ra12, vdw_setup_0(4, 16, dma_h32(0,0))
ldi rb13, 0x007fff80
.ifset Q_SCAN
.else
    ldi rb15, 1024
.endif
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
.rep pass, PASSES
    # With paired scales: even, non-final odd, final odd.
    .set tail, pass == PASSES-1
    .set odd, PASSES == 3 && pass != 0
    .if tail
        :last_group
    .endif
    .rep word, 4
        # Drain the oldest read before refilling the 3-entry window.
        and ra18, r4, rb8
        .if word == 0
            add ra2, ra2, rb12; mov t0s, ra2
        .elseif word == 1 && !odd
            add ra3, ra3, rb11; mov t0s, ra3
        .elseif tail == 0
            add ra2, ra2, rb6; mov t0s, ra2
        .else
            nop
        .endif
        .ifset CENTER_GROUP
            # Each group consumes 32 original x and one 8*sum(x).
            # Collect low and high nibbles in two independent sums.
            # Only the high half is divided by 16 before combining.
            .if word == 0
                and ra19, r4, r5; fmul r0, ra18.8af, unif
                sub.setf rb14, rb14, ra16
                fmul r3, ra18.8bf, unif
            .else
                and ra19, r4, r5; fmul r3, ra18.8af, unif
                fadd r0, r0, r3; fmul r3, ra18.8bf, unif
            .endif
            fadd r0, r0, r3; fmul r3, ra18.8cf, unif
            fadd r0, r0, r3; fmul r3, ra18.8df, unif
            .if word == 0
                fadd r0, r0, r3; fmul r1, ra19.8af, unif
                fmul r3, ra19.8bf, unif
            .else
                fadd r0, r0, r3; fmul r3, ra19.8af, unif
                fadd r1, r1, r3; fmul r3, ra19.8bf, unif
            .endif
            fadd r1, r1, r3; fmul r3, ra19.8cf, unif
            fadd r1, r1, r3; fmul r3, ra19.8df, unif
            fadd r1, r1, r3; ldtmu0
        .else
        .ifset HIGH_MASK
            and ra19, r4, rb17; fmul r2, ra18.8af, r0
        .else
            shr r1, r4, 4; fmul r2, ra18.8af, r0
            and ra19, r1, rb8
        .endif
        fsub r3, r2, rb16; fmul r2, ra18.8bf, r0
        # Product j is multiplied as j+1 is centered. On the first
        # word the first four products initialize the accumulators.
        .if word == 0
            fsub r3, r2, ra7; fmul rb20, r3, unif
            mov r1, 1; fmul r2, ra18.8cf, r0
            fsub r3, r2, ra7; fmul rb21, r3, unif
            sub.setf rb14, rb14, r1; fmul r2, ra18.8df, r0
            fsub r3, r2, ra7; fmul rb22, r3, unif
            fmul r2, ra19.8af, HIGH_FACTOR
            fsub r3, r2, ra7; fmul rb23, r3, unif
            fmul r2, ra19.8bf, HIGH_FACTOR
        .else
            fsub r3, r2, ra7; fmul r1, r3, unif
            fadd rb20, rb20, r1; fmul r2, ra18.8cf, r0
            fsub r3, r2, ra7; fmul r1, r3, unif
            fadd rb21, rb21, r1; fmul r2, ra18.8df, r0
            fsub r3, r2, ra7; fmul r1, r3, unif
            fadd rb22, rb22, r1; fmul r2, ra19.8af, HIGH_FACTOR
            fsub r3, r2, ra7; fmul r1, r3, unif
            fadd rb23, rb23, r1; fmul r2, ra19.8bf, HIGH_FACTOR
        .endif
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb20, rb20, r1; fmul r2, ra19.8cf, HIGH_FACTOR
        fsub r3, r2, ra7; fmul r1, r3, unif
        .if word == 3
            fadd ra21, rb21, r1; fmul r2, ra19.8df, HIGH_FACTOR
        .else
            fadd rb21, rb21, r1; fmul r2, ra19.8df, HIGH_FACTOR
        .endif
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb22, rb22, r1; fmul r1, r3, unif
        .if word == 3
            .if odd
                fadd ra23, rb23, r1
            .else
                fadd ra23, rb23, r1; ldtmu0
            .endif
        .else
            fadd rb23, rb23, r1; ldtmu0
        .endif
        .endif
    .endr
    .if !tail && !odd
        add ra2, ra2, rb6; mov t0s, ra2
    .endif
    .if PASSES == 3 && !odd
        mov ra24, r4
    .endif
    .ifset CENTER_GROUP
        fmul r2, r1, rb18
        fadd r0, r0, r2
        fmul r2, r0, rb17
        .if tail == 0
            brr.anynz -, :group
        .endif
        fsub r2, r2, unif
    .else
        fadd r1, rb20, ra21
        fadd r2, rb22, ra23
        .if PASSES == 3 && !odd
            brr.anyz -, :last_group
        .elseif !tail
            brr.anynz -, :group
        .endif
        fadd r1, r1, r2
    .endif
    .ifset CENTER_GROUP
        fmul r2, r2, r4
    .else
        .if odd
            fmul r2, r1, ra24.16bf
        .elseif PASSES == 3
            fmul r2, r1, ra24.16af
        .else
            fmul r2, r1, r4
        .endif
    .endif
    .if tail == 0
        fadd ra15, ra15, r2; ldtmu0
    .else
        fadd ra15, ra15, r2
    .endif
.endr
# Save the last four successive 16-row bundles. If either the tile
# or the queue is finished, flush the populated suffix of VPM rows 0:4.
.ifset CROSS
    # The middle workers cross from gate to up after one strip.
    add ra2, ra2, rb1
    add ra3, ra3, rb1
    mov rb1, 0
.endif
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
.ifset Q_SCAN
    mov vw_setup, rb18
.else
    mov vw_setup, vdw_setup_1(192)
.endif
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
