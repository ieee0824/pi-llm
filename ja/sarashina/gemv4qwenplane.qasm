# QW41 plane layout: 768 rows = four slots x 12 workers x 16 lanes.
# Each worker draws x just once for four output vectors, 8 floats per
# position at a time. One or two query positions.
.ifset FIVE
    # One 768-row group plus two interleaved 64-row stripes.
    .set SLOTS, 5
    .set SUM0, rb19
    .set PART0, 20
.else
.ifset SIX
    .set SLOTS, 6
    .set SUM0, rb19
    .set PART0, 20
.else
    .set SLOTS, 4
    .set SUM0, rb21
    .set PART0, 22
.endif
.endif
.ifset FLOW
    .set DIRECT, 1
.else
    .set DIRECT, 0
.endif
.ifset FAST
    .set MERGE, 1
.else
    .set MERGE, 0
.endif
.ifset SECOND
    .set ALT, 1
.else
    .set ALT, 0
.endif
.ifset Q_STREAM
    .set STREAMING, 1
.else
    .set STREAMING, 0
.endif
.ifset Q_FOUR
    .set TAIL_FILL, SLOTS-4
.else
    .set TAIL_FILL, 1
.endif
mov ra0, unif
mov ra1, unif
mov ra2, unif
mov ra4, unif
mov ra6, unif
mov rb17, unif
.if SLOTS == 5
    mov ra3, unif
    ldi rb30, 256
    ldi rb29, 0x41000000
.endif
.if DIRECT
    ldi r5rep, 0xf0f0f0f0
    ldi rb31, 768
    ldi ra5, 0x3d800000
    .set STRIDE, rb31
    .set HIGH_NIBBLES, r5
.else
    ldi r5rep, 768
    .set STRIDE, r5
    .set HIGH_NIBBLES, r3
.endif
ldi rb16, 0x437f0001
ldi rb18, 0x0f0f0f0f
.if SLOTS == 4
    ldi rb19, 0xf0f0f0f0
    ldi rb20, 3072
.endif
.ifset Q_STREAM
    .if MERGE && !DIRECT && WIDTH == 2
        ldi ra7, 0x41000000
    .endif
    .if SLOTS == 4
        ldi rb29, 0x41000000
    .endif
    .if !DIRECT
        ldi rb30, 0x3d800000
    .endif
.endif
.ifset RANK
    # Keep the two highest values and their 192-row stripe numbers
    # per lane. All stripes are visited in ascending token ID order.
    ldi rb19, 0x7f800000
    mov rb20, 0
    mov ra10, 1
    mov ra7, 0
    .rep col, WIDTH
        ldi ra12+col, 0xff7fffff
        ldi ra16+col, 0xff7fffff
        mov ra20+col, -1
        mov ra30+col, -1
    .endr
.endif
mul24 r1, elem_num, 4
add ra2, ra2, r1
.if SLOTS == 5
    add ra3, ra3, r1
.endif
:bundle
mov unif_addr, ra4
add ra2, ra2, STRIDE; mov t0s, ra2
mov ra15, ra6
.ifset SECOND
    add ra2, ra2, STRIDE; mov t1s, ra2
.else
    add ra2, ra2, STRIDE; mov t0s, ra2
.endif
.ifset Q_FOUR
    nop
    add ra2, ra2, STRIDE; mov t0s, ra2
.endif
.rep j, WIDTH*SLOTS
    mov SUM0+j, 0
.endr
.ifset SECOND
    add ra2, ra2, STRIDE; mov t1s, ra2
.else
    add ra2, ra2, STRIDE; mov t0s, ra2
.endif
:group
.ifset SECOND
    .rep duo, SECOND
        nop
        add ra2, ra2, STRIDE; mov t0s, ra2
        nop
        add ra2, ra2, STRIDE; mov t1s, ra2
    .endr
.endif
.if !MERGE
    mov r3, rb19
.endif
.ifset COMPACT
    .set WORDS, 2
    mov ra11, 3
.else
    .set WORDS, 4
.endif
sub.setf ra15, ra15, 1
.rep word, WORDS
    .if WORDS == 2 && word == 1
        :again_word
        sub.setf ra11, ra11, 1
    .endif
    .if DIRECT
        # Keep the running 8*sum correction in A across input blocks.
        # The B port supplies a shared uniform to both ALUs.
        .rep pos, WIDTH
            .if word == 0
                mov r0+pos, unif; mov rb0+pos, unif
            .else
                fadd r0+pos, ra8+pos, unif; mov rb0+pos, unif
            .endif
        .endr
        .rep jj, 7
            .rep pos, WIDTH
                .if jj < 3
                    fadd r0+pos, r0+pos, unif; mov rb0+(jj+1)*WIDTH+pos, unif
                .elseif jj == 6
                    fadd ra8+pos, r0+pos, unif; fmul rb0+(jj+1)*WIDTH+pos, unif, ra5
                .else
                    fadd r0+pos, r0+pos, unif; fmul rb0+(jj+1)*WIDTH+pos, unif, ra5
                .endif
            .endr
        .endr
    .elseif MERGE || STREAMING
        # The add and multiply units consume the same uniform.
        mov r3, rb30
        .if MERGE && WIDTH == 2
            .if word == 0
                mov r0, 0; mov r1, 0
            .else
                mov r0, ra8; mov r1, rb31
            .endif
        .elseif word == 0
            mov r0, 0
            .if WIDTH == 2
                mov r1, 0
            .endif
        .else
            mov r0, ra8
            .if WIDTH == 2
                mov r1, ra9
            .endif
        .endif
        .rep j, 8
            .if j < 4
                fadd r0, r0, unif; mov rb0+j*WIDTH, unif
                .if WIDTH == 2
                    fadd r1, r1, unif; mov rb1+j*WIDTH, unif
                .endif
            .else
                fadd r0, r0, unif; fmul rb0+j*WIDTH, unif, r3
                .if WIDTH == 2
                    fadd r1, r1, unif; fmul rb1+j*WIDTH, unif, r3
                .endif
            .endif
        .endr
        .if MERGE && WIDTH == 2
            mov ra8, r0; mov rb31, r1
        .else
            mov ra8, r0
            .if WIDTH == 2
                mov ra9, r1
            .endif
        .endif
        mov r3, rb19
    .else
        .rep j, WIDTH*8
            mov rb0+j, unif
        .endr
    .endif
    .if word == 0
        ldtmu0
    .endif
    .rep slot, SLOTS
        .set off, PART0 + slot*WIDTH
        .if MERGE && word > 0
            and ra18, r4, rb18; mov r0, ra0+off
        .else
            and ra18, r4, rb18
        .endif
        .ifset SECOND
            .if word != 3 || slot < 4-SECOND*2
                .if slot%2 == 0
                    add ra2, ra2, STRIDE; mov t0s, ra2
                .else
                    add ra2, ra2, STRIDE; mov t1s, ra2
                .endif
            .else
                nop
            .endif
        .else
            .if SLOTS == 5 && slot == 0
                add ra3, ra3, rb30; mov t0s, ra3
            .else
                add ra2, ra2, STRIDE; mov t0s, ra2
            .endif
        .endif
        .if word > 0
            .if !MERGE
                mov r0, ra0+off
            .endif
            .if WIDTH == 2 && (!DIRECT || slot == 0)
                mov r1, ra1+off
            .endif
        .endif
        and ra19, r4, HIGH_NIBBLES; fmul r2, ra18.8af, rb0
        .if WIDTH == 1
            .if word == 0
                fmul r0, ra18.8bf, rb1
            .else
                fadd r0, r0, r2; fmul r2, ra18.8bf, rb1
            .endif
            fadd r0, r0, r2; fmul r2, ra18.8cf, rb2
            fadd r0, r0, r2; fmul r2, ra18.8df, rb3
            fadd r0, r0, r2; fmul r2, ra19.8af, rb4
            fadd r0, r0, r2; fmul r2, ra19.8bf, rb5
            fadd r0, r0, r2; fmul r2, ra19.8cf, rb6
            fadd r0, r0, r2; fmul r2, ra19.8df, rb7
            .if ALT && slot%2 == 0
                fadd ra0+off, r0, r2; ldtmu1
            .else
                fadd ra0+off, r0, r2; ldtmu0
            .endif
        .else
            .if word == 0
                mov r0, r2; fmul r2, ra18.8af, rb1
                mov r1, r2; fmul r2, ra18.8bf, rb2
            .else
                fadd r0, r0, r2; fmul r2, ra18.8af, rb1
                fadd r1, r1, r2; fmul r2, ra18.8bf, rb2
            .endif
            fadd r0, r0, r2; fmul r2, ra18.8bf, rb3
            fadd r1, r1, r2; fmul r2, ra18.8cf, rb4
            fadd r0, r0, r2; fmul r2, ra18.8cf, rb5
            fadd r1, r1, r2; fmul r2, ra18.8df, rb6
            fadd r0, r0, r2; fmul r2, ra18.8df, rb7
            fadd r1, r1, r2; fmul r2, ra19.8af, rb8
            fadd r0, r0, r2; fmul r2, ra19.8af, rb9
            fadd r1, r1, r2; fmul r2, ra19.8bf, rb10
            fadd r0, r0, r2; fmul r2, ra19.8bf, rb11
            fadd r1, r1, r2; fmul r2, ra19.8cf, rb12
            fadd r0, r0, r2; fmul r2, ra19.8cf, rb13
            .if WORDS == 2 && word == 1 && slot == SLOTS-1
                brr.anynz -, :again_word
            .endif
            fadd r1, r1, r2; fmul r2, ra19.8df, rb14
            fadd ra0+off, r0, r2; fmul r2, ra19.8df, rb15
            .if DIRECT && word > 0 && slot < SLOTS-1
                fadd ra1+off, r1, r2; mov r1, ra3+off; ldtmu0
            .elseif ALT && slot%2 == 0
                fadd ra1+off, r1, r2; ldtmu1
            .else
                fadd ra1+off, r1, r2; ldtmu0
            .endif
        .endif
    .endr
.endr
.if WORDS == 2
    mov.setf -, ra15
.endif
brr.anyz -, :final
.if SLOTS == 6
    ldi r3, 0x41000000
    fmul r2, ra8, r3
    .if WIDTH == 2
        fmul r3, ra9, r3
    .else
        nop
    .endif
.elseif STREAMING
    fmul r2, ra8, rb29
    .if WIDTH == 2
        .if MERGE && !DIRECT
            fmul r3, rb31, ra7
        .else
            fmul r3, ra9, rb29
        .endif
    .else
        nop
    .endif
.else
    mov r2, unif
    .if WIDTH == 2
        mov r3, unif
    .else
        nop
    .endif
.endif
.if SLOTS != 6
    nop
.endif
.rep tail, 2
    .if tail == 1
        :final
    .endif
    .rep slot, SLOTS
        .set off, slot*WIDTH
        .if tail == 0 || slot < TAIL_FILL
            .if SLOTS == 5 && slot == 0
                add ra3, ra3, rb30; mov t0s, ra3
            .elseif ALT && slot%2 == 1
                add ra2, ra2, STRIDE; mov t1s, ra2
            .else
                add ra2, ra2, STRIDE; mov t0s, ra2
            .endif
        .endif
        fmul r0, ra0+PART0+off, rb16
        .if WIDTH == 2
            fsub r0, r0, r2; fmul r1, ra1+PART0+off, rb16
            fsub r1, r1, r3; fmul r0, r0, r4
            fadd SUM0+off, SUM0+off, r0; fmul r1, r1, r4
            .if slot == SLOTS-1
                fadd SUM0+1+off, SUM0+1+off, r1
            .else
                .if ALT && slot%2 == 0
                    fadd SUM0+1+off, SUM0+1+off, r1; ldtmu1
                .else
                    fadd SUM0+1+off, SUM0+1+off, r1; ldtmu0
                .endif
            .endif
        .else
            fsub r0, r0, r2
            fmul r0, r0, r4
            .if slot == SLOTS-1
                fadd SUM0+off, SUM0+off, r0
            .else
                .if ALT && slot%2 == 0
                    fadd SUM0+off, SUM0+off, r0; ldtmu1
                .else
                    fadd SUM0+off, SUM0+off, r0; ldtmu0
                .endif
            .endif
        .endif
    .endr
    .if tail == 0
        brr -, :group
        nop
        nop
        nop
    .endif
.endr
.ifset RANK
    .rep slot, 4
        .rep col, WIDTH
            mov r0, SUM0+slot*WIDTH+col
            and r1, r0, rb19
            xor.setf -, r1, rb19
            mov.ifz ra7, 1
            fsub.setf -, ra16+col, r0
            mov.ifn ra16+col, r0
            mov.ifn ra30+col, rb20
            fsub.setf -, ra12+col, r0
            mov.ifn ra16+col, ra12+col
            mov.ifn ra30+col, ra20+col
            mov.ifn ra12+col, r0
            mov.ifn ra20+col, rb20
        .endr
        add rb20, ra10, rb20
    .endr
    sub.setf ra0, ra0, 1
    brr.anynz -, :bundle
    nop
    nop
    nop
    mov -, mutex_acq
    mov vw_setup, vpm_setup(0, 1, h32(0))
    .rep col, WIDTH
        mov vpm, ra12+col
        mov vpm, ra20+col
        mov vpm, ra16+col
        mov vpm, ra30+col
    .endr
    mov vpm, ra7
    mov vw_setup, vdw_setup_1(704)
    mov vw_setup, vdw_setup_0(WIDTH*4+1,16,dma_h32(0,0))
    mov vw_addr, ra1
    mov -, vw_wait
    mov mutex_rel, 0
.else
mov -, mutex_acq
.rep a,WIDTH
    mov vw_setup, vpm_setup(0, 1, h32(0))
    .rep i,SLOTS
        mov vpm, SUM0+i*WIDTH+a
    .endr
    mov vw_setup, vdw_setup_1(704)
    mov vw_setup, vdw_setup_0(SLOTS,16,dma_h32(0,0))
    .if a == 0
        mov vw_addr, ra1
    .else
        add vw_addr, ra1, rb17
    .endif
    mov -, vw_wait
.endr
mov mutex_rel, 0
.if SLOTS != 5
.if SLOTS == 6
    ldi r3, 4608
.endif
sub.setf ra0, ra0, 1
brr.anynz -, :bundle
.if SLOTS == 6
    add ra1, ra1, r3
.else
    add ra1, ra1, rb20
.endif
nop
nop
.endif
.endif
thrend
nop
nop
