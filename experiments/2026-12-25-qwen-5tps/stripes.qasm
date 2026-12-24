.set BYTE_FLOAT, 1
.set BYTE_EXACT, 1
# Single-position QW41, transposed scales. Each 32-wide group is
# exactly four code lines and one scale line. 3 outstanding reads.
.macro prod8, lo, hi
    .ifset BYTE_FLOAT
        fmul r2, lo.8af, r0
        fsub r3, r2, ra7
        fmul r2, lo.8bf, r0
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb20, rb20, r1; fmul r2, lo.8cf, r0
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb21, rb21, r1; fmul r2, lo.8df, r0
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb22, rb22, r1; fmul r2, hi.8af, r0
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb23, rb23, r1; fmul r2, hi.8bf, r0
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb20, rb20, r1; fmul r2, hi.8cf, r0
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb21, rb21, r1; fmul r2, hi.8df, r0
        fsub r3, r2, ra7; fmul r1, r3, unif
        fadd rb22, rb22, r1; fmul r1, r3, unif
        fadd rb23, rb23, r1
    .else
        sub r2, lo.8ai, 8
        itof r2, r2
        fmul r1, r2, unif
        sub r2, lo.8bi, 8
        itof r2, r2
        fadd rb20, rb20, r1; fmul r1, r2, unif
        sub r2, lo.8ci, 8
        itof r2, r2
        fadd rb21, rb21, r1; fmul r1, r2, unif
        sub r2, lo.8di, 8
        itof r2, r2
        fadd rb22, rb22, r1; fmul r1, r2, unif
        sub r2, hi.8ai, 8
        itof r2, r2
        fadd rb23, rb23, r1; fmul r1, r2, unif
        sub r2, hi.8bi, 8
        itof r2, r2
        fadd rb20, rb20, r1; fmul r1, r2, unif
        sub r2, hi.8ci, 8
        itof r2, r2
        fadd rb21, rb21, r1; fmul r1, r2, unif
        sub r2, hi.8di, 8
        itof r2, r2
        fadd rb22, rb22, r1; fmul r1, r2, unif
        fadd rb23, rb23, r1
    .endif
.endm

mov ra0, unif
mov ra1, unif
mov ra2, unif
mov ra3, unif
mov ra4, unif
mov rb0, unif
mov rb11, unif
mov rb12, unif
mov rb13, unif
mov -, unif
sub ra6, unif, 1
ldi rb8, 0x0f0f0f0f
mov rb6, 64
.ifset BYTE_EXACT
    # VC4's unsigned normalized byte conversion is below n/255.
    # The first float above 255 restores all Q4 codes on this chip.
    ldi r0, 0x437f0001
.else
    ldi r0, 0x437f0000
.endif
ldi ra7, 0x41000000
mul24 r1, elem_num, rb0
add ra2, ra2, r1
add ra3, ra3, r1
:bundle
mov unif_addr, ra4
add ra2, ra2, rb11; mov t0s, ra2
mov ra14, ra6
add ra2, ra2, rb11; mov t0s, ra2
mov ra15, 0
add ra2, ra2, rb11; mov t0s, ra2
.ifset FOUR_READS
    nop
    add ra2, ra2, rb11; mov t0s, ra2
.endif
:group
.rep tail, 2
    .if tail == 0
        sub.setf ra14, ra14, 1
    .endif
    mov rb20, 0
    mov rb21, 0
    mov rb22, 0
    mov rb23, 0
    .rep word, 4
        ldtmu0
        and ra18, r4, rb8
        shr r1, r4, 4
        and ra19, r1, rb8
        .ifset FOUR_READS
            .if word == 0
                add ra3, ra3, rb12; mov t0s, ra3
            .else
                .if tail == 0
                    add ra2, ra2, rb11; mov t0s, ra2
                .endif
            .endif
        .else
        .if word == 1
            add ra3, ra3, rb12; mov t0s, ra3
        .else
            .if word == 0
                add ra2, ra2, rb13; mov t0s, ra2
            .else
                .if tail == 0
                    add ra2, ra2, rb11; mov t0s, ra2
                .endif
            .endif
        .endif
        .endif
        prod8 ra18, ra19
    .endr
    mov r1, rb20; ldtmu0
    mov r2, rb22
    .if tail == 0
        add ra2, ra2, rb11; mov t0s, ra2
    .endif
    fadd r1, r1, rb21
    fadd r2, r2, rb23
    .if tail == 0
        brr.anynz -, :group
    .endif
    fadd r1, r1, r2
    fmul r2, r1, r4
    fadd ra15, ra15, r2
.endr
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
mov vpm, ra15
mov vw_setup, vdw_setup_1(0)
mov vw_setup, vdw_setup_0(1, 16, dma_h32(0,0))
mov vw_addr, ra1
mov -, vw_wait
mov mutex_rel, 0
sub.setf ra0, ra0, 1
brr.anynz -, :bundle
add ra1, ra1, rb6
nop
nop
thrend
nop
nop
