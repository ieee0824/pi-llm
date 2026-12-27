# Interleaved QW41 prefill. Two or four adjacent input positions share
# the same weight. The final four accumulators of each dot live in B.
# r3 and r2 alternate: center the next coefficient on the add unit as
# the previous one is multiplied on the mul unit.
.ifset CONTIGUOUS
    .set SLOTS, 1
.else
    .ifset TWIN
        .set SLOTS, 8
    .else
        .ifset SIX
            .set SLOTS, 6
        .else
            .ifset THREE
                .set SLOTS, 3
            .else
                .set SLOTS, 4
            .endif
        .endif
    .endif
.endif
.macro dot_byte, word, part, current, next, following
    .ifset Q_BURST
        .if part < 2
            .set CORRECT, r0
        .else
            .set CORRECT, r5
        .endif
    .else
        .set CORRECT, r0
    .endif
    .if word == 0 && part < 4
        fsub next, next, ra7; fmul rb16+part, current, unif
        .rep a, WIDTH-1
            fmul rb20+4*a+part, current, unif
        .endr
        fmul current, following, CORRECT
    .else
        .if part == 7
            fmul r1, current, unif
        .else
            fsub next, next, ra7; fmul r1, current, unif
        .endif
        .rep a, WIDTH-1
            fadd rb16+4*a+part%4, rb16+4*a+part%4, r1; fmul r1, current, unif
        .endr
        .if part < 6
            fadd rb12+4*WIDTH+part%4, rb12+4*WIDTH+part%4, r1; fmul current, following, CORRECT
        .elseif part == 6
            fadd rb12+4*WIDTH+2, rb12+4*WIDTH+2, r1
        .else
            fadd rb12+4*WIDTH+3, rb12+4*WIDTH+3, r1; ldtmu0
        .endif
    .endif
.endm
mov ra0, unif
mov ra1, unif
mov ra2, unif
mov ra3, unif
mov ra4, unif
mov rb0, unif
.ifset Q_PLANE
    mov rb12, unif
    .ifset ADJACENT
        # Four 32-column groups, each with five 768-byte planes.
        # Skip the other three slots when staying on one output row.
        .set BUNDLES, 4
        ldi rb1, 3*4*5*768
    .else
        .set BUNDLES, SLOTS
    .endif
    mov ra17, BUNDLES
.else
    .ifset CROSS
        mov rb1, unif
    .else
        mov -, unif
    .endif
.endif
mov ra5, unif
mov rb2, unif
mov rb3, unif
sub ra6, unif, 1
mov -, unif
mov -, unif
mov rb4, unif
mov rb5, unif
mov -, unif
mov -, unif
mov rb11, unif
ldi rb8, 0x0f0f0f0f
.ifset Q_BURST
    ldi r5rep, 0x417f0001
    ldi rb13, 0xf0f0f0f0
    # DMA gap = destination pitch (4*m) minus 16 floats.
    ldi ra16, 0xbfffffc0
.endif
.ifset Q_PLANE
    .ifset CLUSTERED
        # Read a full plane, 5 planes, or a pair of planes. The
        # 192-row step between output vectors (rb15) never changes.
        mov rb6, unif
        mov rb9, unif
        mov rb10, unif
    .else
        ldi rb6, 768*SLOTS
    .endif
.else
    ldi rb6, 256
.endif
.ifset HALF_SCALE
    # Two groups refer to the same pair of FP16 scale factors.
    # This path retains the existing TMU depth and requests that
    # word twice. Only single-position decode omits the second read.
    ldi ra8, 2560
    ldi ra9, 16
    mov rb9, 0
    mov rb15, 0
.else
    .ifset Q_PLANE
        .ifset CLUSTERED
        .else
            ldi rb9, 3840*SLOTS
        .endif
    .else
        ldi rb9, 1280
    .endif
.endif
.ifset Q_PLANE
    .ifset CLUSTERED
    .else
        ldi rb10, 1536*SLOTS
    .endif
    ldi rb15, 768
.else
    ldi rb10, 512
.endif
ldi r0, 0x437f0001
ldi ra7, 0x41000000
ldi rb14, 0x41000000
mov rb7, 1
.ifset Q_BURST
    add rb11, ra16, rb11
.endif
mul24 r1, elem_num, rb0
add ra2, ra2, r1
add ra3, ra3, r1
:bundle
mov ra10, ra4
mov ra11, ra1
mov ra12, ra5
:batch
.ifset ADJACENT
    mov ra8, 4
.endif
mov unif_addr, ra10
mov ra13, ra2
mov ra14, ra3
add ra13, ra13, rb6; mov t0s, ra13
mov ra15, ra6
add ra13, ra13, rb6; mov t0s, ra13
.rep a, WIDTH
    mov ra20+a, 0
.endr
add ra13, ra13, rb6; mov t0s, ra13
:group
.rep tail, 2
    .if tail == 0
        .ifset ADJACENT
            sub.setf ra8, ra8, rb7; ldtmu0
        .else
            sub.setf ra15, ra15, rb7; ldtmu0
        .endif
    .else
        ldtmu0
    .endif
    .rep word, 4
        and ra18, r4, rb8
        .if word == 0
            add ra13, ra13, rb10; mov t0s, ra13
        .elseif word == 1
            add ra14, ra14, rb9; mov t0s, ra14
            .ifset ADJACENT
                .if tail == 0
                    add.ifz ra13, ra13, rb1
                    add.ifz ra14, ra14, rb1
                    mov.ifz ra8, 4
                    sub.setf ra15, ra15, rb7
                .endif
            .endif
        .elseif tail == 0
            add ra13, ra13, rb6; mov t0s, ra13
        .else
            nop
        .endif
        .ifset Q_BURST
            and ra19, r4, rb13; fmul r2, ra18.8af, r0
        .else
            shr r1, r4, 4; fmul r2, ra18.8af, r0
            and ra19, r1, rb8
        .endif
        fsub r3, r2, rb14; fmul r2, ra18.8bf, r0
        dot_byte word, 0, r3, r2, ra18.8cf
        dot_byte word, 1, r2, r3, ra18.8df
        dot_byte word, 2, r3, r2, ra19.8af
        dot_byte word, 3, r2, r3, ra19.8bf
        dot_byte word, 4, r3, r2, ra19.8cf
        dot_byte word, 5, r2, r3, ra19.8df
        dot_byte word, 6, r3, r2, ra19
        dot_byte word, 7, r2, r3, ra19
    .endr
    .if tail == 0
        add ra13, ra13, rb6; mov t0s, ra13
    .endif
    .ifset HALF_SCALE
        ror ra24, r4, rb15
        sub rb15, ra9, rb15
        sub rb9, ra8, rb9
    .endif
    .rep a, WIDTH
        mov r1, rb16+4*a
        mov r2, rb18+4*a
        fadd r1, r1, rb17+4*a
        fadd r2, r2, rb19+4*a
        .if tail == 0 && a == WIDTH-1
            brr.anynz -, :group
        .endif
        fadd r1, r1, r2
        .ifset HALF_SCALE
            fmul r2, r1, ra24.16af
        .else
            fmul r2, r1, r4
        .endif
        fadd ra20+a, ra20+a, r2
    .endr
.endr
mov r3, ra11
mov -, mutex_acq
.ifset Q_BURST
    mov vw_setup, vpm_setup(0, 1, h32(0))
    .rep a, WIDTH
        mov vpm, ra20+a
    .endr
    mov vw_setup, rb11
    mov vw_setup, vdw_setup_0(WIDTH, 16, dma_h32(0,0))
    mov vw_addr, r3
    mov -, vw_wait
.else
.rep a, WIDTH
    mov vw_setup, vpm_setup(0, 1, h32(0))
    mov vpm, ra20+a
    mov vw_setup, vdw_setup_1(0)
    mov vw_setup, vdw_setup_0(1, 16, dma_h32(0,0))
    mov vw_addr, r3
    add r3, r3, rb11
    mov -, vw_wait
.endr
.endif
mov mutex_rel, 0
sub.setf ra12, ra12, 1
brr.anynz -, :batch
add ra10, ra10, rb2
add ra11, ra11, rb3
nop
.ifset Q_PLANE
    # SLOTS x 192 rows occupy a plane. Jump to the next block at wrap.
    sub.setf ra17, ra17, 1
    mov r1, rb4
    mov.ifz r1, rb12
    mov.ifz ra17, BUNDLES
    sub.setf ra0, ra0, 1
    brr.anynz -, :bundle
    add ra1, ra1, rb15
    add ra2, ra2, r1
    add ra3, ra3, r1
.else
    .ifset CROSS
        add ra2, ra2, rb1
        add ra3, ra3, rb1
        mov rb1, 0
    .endif
    sub.setf ra0, ra0, 1
    brr.anynz -, :bundle
    add ra1, ra1, rb6
    add ra2, ra2, rb4
    add ra3, ra3, rb5
.endif
thrend
nop
nop
