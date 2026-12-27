# QW41 plane layout: 768 rows = four slots x 12 workers x 16 lanes.
# Each worker draws x just once for four output vectors, 8 floats per
# position at a time. One or two query positions.
.ifset TWIN
    # Two independent 768-row panels. 4 requests ahead means
    # the stream being enqueued is always opposite the one in r4.
    # 16 partial dots in A16:31, sums in B16:29 and A10,A12.
    .set SLOTS, 8
    .set SUM0, rb16
    .set PART0, 16
.else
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
    .ifset THREE
        .set SLOTS, 3
    .else
        .ifset SPLIT_PAIR
            .set SLOTS, 2
        .else
            .set SLOTS, 4
        .endif
    .endif
    .set SUM0, rb21
    .set PART0, 22
.endif
.endif
.endif
.ifset WIDE_PANEL
    .set TWO_BASES, 0
.else
    .set TWO_BASES, SLOTS == 8
.endif
.ifset FLOW
    .set DIRECT, 1
.else
    .set DIRECT, 0
.endif
.ifset FUSE
    .set FIRST_FUSE, 1
    .include "qwenfuse.qinc"
.else
    .set FIRST_FUSE, 0
.endif
.ifset EARLY_NORM
    .set EARLY, 1
.else
    .set EARLY, 0
.endif
# 20 requests/group, shared by four slots. Maintain four outstanding
# on TMU0 and one on TMU1 across groups. Issue j+5 after consuming j.
.ifset DEEP5
    .set FIVE_AHEAD, 1
.else
    .set FIVE_AHEAD, 0
.endif
.ifset CARRY
    .set NEXT_DOT, 1
.else
    .set NEXT_DOT, 0
.endif
.ifset ISSUE
    # The final raw uniform can also retire the first read. Schedule
    # both group branches across useful work, preserving FP order.
    .set FILL, 1
.else
    .set FILL, 0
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
# Eight simultaneous requests. Eight scale vectors suffice for the
# eight-slot panel. The four-slot variant also drains its last word.
.ifset LAST_WORD_DRAIN
    .set DRAIN, 1
.else
    .set DRAIN, 0
.endif
.ifset DUPLEX
    .set DUAL, DUPLEX
.else
    .set DUAL, 0
.endif
.ifset FOLDED
    .set PAIR_FACTORS, 1
.else
    .set PAIR_FACTORS, 0
.endif
.ifset BY_TYPE
    .set SCALE_TMU, 1
.else
    .set SCALE_TMU, 0
.endif
.ifset SPREAD
    .set INTERLEAVE, 1
.else
    .set INTERLEAVE, 0
.endif
.ifset Q_STREAM
    .set STREAMING, 1
.else
    .set STREAMING, 0
.endif
.if DUAL
    .set TAIL_FILL, 0
.else
.ifset Q_FOUR
    .set TAIL_FILL, SLOTS-4
.else
    .if SLOTS==2
        .set TAIL_FILL, 0
    .else
        .set TAIL_FILL, SLOTS-3
    .endif
.endif
.endif
mov ra0, unif
mov ra1, unif
mov ra2, unif
mov ra4, unif
mov ra6, unif
.if SLOTS == 8
    mov ra7, unif
    .if TWO_BASES
        mov ra3, unif
    .endif
.else
    mov rb17, unif
.endif
.ifset WARM_X
    mov ra7, unif
    ldi rb30, 264
.endif
.if SLOTS == 5
    mov ra3, unif
    ldi rb30, 256
    ldi rb29, 0x41000000
.endif
.if PAIR_FACTORS
    mov ra3, unif
.endif
.ifset LOAD_SEED
    mov ra3, unif
.endif
.if DIRECT
    ldi r5rep, 0xf0f0f0f0
    .ifset CLUSTERED
        # Consecutive reads of the same 16 rows are now 1..12
        # vectors apart. Restore the physical panel gap after a bundle.
        mov rb31, unif
        mov ra3, unif
    .else
    .ifset SPLIT_K
        ldi rb31, 256/SLOTS
    .else
    .ifset LEXICAL
        # Consume one 32-bit slot per TMU request. Four consecutive
        # requests finish one word for all four IDs (16 bytes).
        ldi rb31, 4
    .else
        ldi rb31, 768
    .endif
    .endif
    .endif
    .ifset SPAN_WARM
        # The two inputs are pre-scaled. A5 is free for the initial
        # TMU1 address supplied by the host, distinct from the weights.
        mov ra5, unif
    .else
        ldi ra5, 0x3d800000
    .endif
    .set STRIDE, rb31
    .set HIGH_NIBBLES, r5
.else
    ldi r5rep, 768
    .set STRIDE, r5
    .set HIGH_NIBBLES, r3
.endif
.if SLOTS == 8
    .set LO, ra13
    .set HI, ra14
    .set LMASK, rb30
    .set NORM, rb0
    ldi LMASK, 0x0f0f0f0f
.else
    .set LO, ra18
    .set HI, ra19
    .set LMASK, rb18
    .set NORM, rb16
    ldi NORM, 0x437f0001
    ldi LMASK, 0x0f0f0f0f
.endif
.if SLOTS <= 4
    .ifset START_DOWN
        # Advance by 64 output rows, not a whole panel. The multiplier
        # stream has walked 20*groups vectors and must move back too.
        mov rb19, unif
        ldi rb20, 256
    .else
        ldi rb19, 0xf0f0f0f0
        .ifset PANEL_DMA
            ldi rb20, 6144
        .else
            ldi rb20, 768*SLOTS
        .endif
    .endif
.endif
.ifset Q_STREAM
    .if MERGE && !DIRECT && WIDTH == 2
        ldi ra7, 0x41000000
    .endif
    .if EARLY && SLOTS < 8
        mov rb29, 1
    .elseif SLOTS <= 4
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
.ifset LEXICAL
    # A lane scans all 28 groups before moving to the next panel.
    ldi r1, 4*560
    mul24 r1, elem_num, r1
.else
    mul24 r1, elem_num, 4
.endif
add ra2, ra2, r1
.ifset SPAN_WARM
    .if SPAN_WARM == 16
        add ra5, ra5, r1
    .endif
.endif
.ifset LOAD_SEED
    # Reenter with a single bundle. Restore the exact unscaled FP32
    # running sum, never add two independently accumulated partials.
    add ra3, ra3, r1
    .rep pos, WIDTH
        .rep slot, 4
            nop
            add ra3, ra3, STRIDE; mov t0s, ra3
        .endr
        ldtmu0
        .rep slot, 3
            mov SUM0+WIDTH*slot+pos, r4; ldtmu0
        .endr
        mov SUM0+WIDTH*3+pos, r4
    .endr
    .set ZEROS, 0
.else
    .set ZEROS, WIDTH*SLOTS
.endif
.if SLOTS == 5 || TWO_BASES || PAIR_FACTORS
    add ra3, ra3, r1
.endif
.ifset WARM_X
    add ra7, ra7, r1
    mov r0, ra4
    add ra7, ra7, r0
.endif
:bundle
mov unif_addr, ra4
.ifset SPAN_WARM
    mov ra3, ra5
.endif
add ra2, ra2, STRIDE; mov t0s, ra2
mov ra15, ra6
.ifset WARM_X
    mov ra10, ra7
.endif
.if ALT || DUAL == 1
    add ra2, ra2, STRIDE; mov t1s, ra2
.else
    add ra2, ra2, STRIDE; mov t0s, ra2
.endif
.ifset Q_FOUR
    nop
    add ra2, ra2, STRIDE; mov t0s, ra2
.endif
.rep j, ZEROS
    .if j == 14
        mov ra10, 0
    .elseif j == 15
        mov ra12, 0
    .else
        mov SUM0+j, 0
    .endif
.endr
.if ALT || DUAL == 1
    add ra2, ra2, STRIDE; mov t1s, ra2
.elseif SLOTS != 2
    .ifset LOAD_SEED
        nop
    .endif
    add ra2, ra2, STRIDE; mov t0s, ra2
.endif
.if DUAL
    .rep prime, 4
        nop
        .if DUAL == 4 || prime % 2
            add ra2, ra2, STRIDE; mov t1s, ra2
        .else
            add ra2, ra2, STRIDE; mov t0s, ra2
        .endif
    .endr
.endif
.if FIVE_AHEAD
    nop
    add ra2, ra2, STRIDE; mov t1s, ra2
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
.if EARLY
    .if SLOTS == 8
        .ifset SPAN_WARM
            # 2 x (32 inputs and one correction). The last iteration
            # points at itself, so every read stays inside this job.
            ldi rb0, 264
            sub.setf ra15, ra15, 1
            add.ifnz ra3, ra3, rb0; ldtmu0
        .else
            sub.setf ra15, ra15, 1
            ldtmu0
        .endif
    .else
        sub.setf ra15, ra15, rb29; ldtmu0
    .endif
    .ifset WARM_X
        # The final group rereads itself, never the following buffer.
        add.ifnz ra10, ra10, rb30
    .endif
.elseif !INTERLEAVE
    sub.setf ra15, ra15, 1
.endif
.rep word, WORDS+DRAIN
    .if word == 4
        :drain_word
    .endif
    .if SCALE_TMU && word == 2 && !PAIR_FACTORS
        # The next four TMU0 addresses are the last 8 weights. The
        # independent TMU1 FIFO fetches the four scales behind them.
        add ra3, ra2, rb20
    .endif
    .if WORDS == 2 && word == 1
        :again_word
        sub.setf ra11, ra11, 1
    .endif
    .if FIRST_FUSE && WIDTH == 1
        fuse_single
    .elseif FIRST_FUSE
        fuse_pair
    .elseif DIRECT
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
                .elseif FILL && jj == 6 && pos == WIDTH-1 && word == 0
                    fadd ra8+pos, r0+pos, unif; fmul rb0+(jj+1)*WIDTH+pos, unif, ra5; ldtmu0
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
    .if word == 0 && !FILL && !FIRST_FUSE
        ldtmu0
    .endif
    .if word==0 && INTERLEAVE
        :resumed
        ldi r5rep, 0xf0f0f0f0
        sub.setf ra15, ra15, 1
    .endif
    .rep active_slot, SLOTS-FIRST_FUSE
        .set slot, active_slot+FIRST_FUSE
        .set off, PART0 + slot*WIDTH
        .set WAIT_ONE, (FIVE_AHEAD && (word*4+slot)%5 == 3) || (DUAL == 4 && slot >= 3 && slot < 7) || (DUAL == 1 && slot%2 == 0)
        .if MERGE && word > 0
            and LO, r4, LMASK; mov r0, ra0+off
        .else
            and LO, r4, LMASK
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
            .if word == 4
                # Don't issue a conditional TMU write. The hardware
                # would enqueue an invalid request on a false condition.
                nop
            .elseif (DUAL == 4 && slot >= 4) || (DUAL == 1 && slot%2 == 1)
                add ra2, ra2, STRIDE; mov t1s, ra2
            .elseif FIVE_AHEAD && (word*4+slot)%5 == 4
                add ra2, ra2, STRIDE; mov t1s, ra2
            .elseif SCALE_TMU && word == 3
                .if slot == 0
                    add ra2, ra2, rb20
                .else
                    nop
                .endif
            .elseif TWO_BASES && slot < 4
                add ra3, ra3, STRIDE; mov t0s, ra3
            .elseif SLOTS == 5 && slot == 0
                add ra3, ra3, rb30; mov t0s, ra3
            .else
                add ra2, ra2, STRIDE; mov t0s, ra2
            .endif
        .endif
        .if FIVE_AHEAD && word == 3 && slot == 3
            # The final group skips just the first request for the next
            # group. Keep one issue between writing LO and unpacking it.
            :no_next_word
            .if WIDTH == 2
                mov r1, ra29
            .else
                nop
            .endif
        .endif
        .if SCALE_TMU && word == 2 && (!PAIR_FACTORS || slot%2 == 0)
            add ra3, ra3, STRIDE; mov t1s, ra3
        .endif
        .if word > 0
            .if !MERGE
                mov r0, ra0+off
            .endif
            .if WIDTH == 2 && (!DIRECT || (slot == 0 && !NEXT_DOT))
                mov r1, ra1+off
            .endif
        .endif
        and HI, r4, HIGH_NIBBLES; fmul r2, LO.8af, rb0
        .if WIDTH == 1
            .if word == 0
                fmul r0, LO.8bf, rb1
            .else
                fadd r0, r0, r2; fmul r2, LO.8bf, rb1
            .endif
            fadd r0, r0, r2; fmul r2, LO.8cf, rb2
            fadd r0, r0, r2; fmul r2, LO.8df, rb3
            fadd r0, r0, r2; fmul r2, HI.8af, rb4
            fadd r0, r0, r2; fmul r2, HI.8bf, rb5
            .if DRAIN && word == 2 && slot == SLOTS-1
                brr.anyz -, :drain_word
            .endif
            .if WORDS == 2 && word == 1 && slot == SLOTS-1
                brr.anynz -, :again_word
            .endif
            fadd r0, r0, r2; fmul r2, HI.8cf, rb6
            .if FIVE_AHEAD && word == 3 && slot == 2
                brr.anyz -, :no_next_word
            .endif
            .if DRAIN && word == 3 && slot == SLOTS-1
                brr -, :scale_next
            .elseif FILL && word == 3 && slot == SLOTS-1
                brr.anyz -, :final
            .endif
            fadd r0, r0, r2; fmul r2, HI.8df, rb7
            .if FIRST_FUSE && WAIT_ONE && slot == SLOTS-1
                fadd ra0+off, r0, r2; mov r0, ra0+PART0; ldtmu1
            .elseif FIRST_FUSE && slot == SLOTS-1 && word < 3
                fadd ra0+off, r0, r2; mov r0, ra0+PART0; ldtmu0
            .elseif EARLY && slot == SLOTS-1
                fadd ra0+off, r0, r2; mov r3, NORM; ldtmu0
            .elseif WAIT_ONE || (ALT && slot%2 == 0) || (SCALE_TMU && word == 3 && slot == 3)
                fadd ra0+off, r0, r2; ldtmu1
            .else
                fadd ra0+off, r0, r2; ldtmu0
            .endif
        .else
            .if word == 0
                mov r0, r2; fmul r2, LO.8af, rb1
                mov r1, r2; fmul r2, LO.8bf, rb2
            .else
                fadd r0, r0, r2; fmul r2, LO.8af, rb1
                .if NEXT_DOT && slot == 0
                    fadd r1, r3, r2; fmul r2, LO.8bf, rb2
                .else
                    fadd r1, r1, r2; fmul r2, LO.8bf, rb2
                .endif
            .endif
            fadd r0, r0, r2; fmul r2, LO.8bf, rb3
            fadd r1, r1, r2; fmul r2, LO.8cf, rb4
            fadd r0, r0, r2; fmul r2, LO.8cf, rb5
            fadd r1, r1, r2; fmul r2, LO.8df, rb6
            fadd r0, r0, r2; fmul r2, LO.8df, rb7
            fadd r1, r1, r2; fmul r2, HI.8af, rb8
            fadd r0, r0, r2; fmul r2, HI.8af, rb9
            fadd r1, r1, r2; fmul r2, HI.8bf, rb10
            fadd r0, r0, r2; fmul r2, HI.8bf, rb11
            fadd r1, r1, r2; fmul r2, HI.8cf, rb12
            fadd r0, r0, r2; fmul r2, HI.8cf, rb13
            .if WORDS == 2 && word == 1 && slot == SLOTS-1
                brr.anynz -, :again_word
            .endif
            fadd r1, r1, r2; fmul r2, HI.8df, rb14
            .if FIVE_AHEAD && word == 3 && slot == 2
                brr.anyz -, :no_next_word
            .endif
            fadd ra0+off, r0, r2; fmul r2, HI.8df, rb15
            .if FILL && word == 3 && slot == SLOTS-1
                brr.anyz -, :final
            .endif
            .if FIVE_AHEAD && word == 3 && slot == 2
                fadd ra1+off, r1, r2; ldtmu0
            .elseif WAIT_ONE && word > 0 && slot < SLOTS-1
                fadd ra1+off, r1, r2; mov r1, ra3+off; ldtmu1
            .elseif DIRECT && word > 0 && slot < SLOTS-1
                fadd ra1+off, r1, r2; mov r1, ra3+off; ldtmu0
            .elseif WAIT_ONE && FIRST_FUSE && slot == SLOTS-1
                fadd ra1+off, r1, r2; mov r1, ra1+PART0; ldtmu1
            .elseif FIRST_FUSE && slot == SLOTS-1 && word < 3
                fadd ra1+off, r1, r2; mov r1, ra1+PART0; ldtmu0
            .elseif NEXT_DOT && slot == SLOTS-1 && word < 3
                # Direct input preparation only touches r0 and r1. Keep
                # slot zero's second dot in r3 over the word boundary.
                fadd ra1+off, r1, r2; mov r3, ra1+PART0; ldtmu0
            .elseif WAIT_ONE || (ALT && slot%2 == 0) || (SCALE_TMU && word == 3 && slot == 3)
                fadd ra1+off, r1, r2; ldtmu1
            .else
                fadd ra1+off, r1, r2; ldtmu0
            .endif
        .endif
    .endr
    .if DRAIN && word == 3
        fmul r2, ra8, rb29
    .endif
.endr
.if SLOTS == 8
    ldi NORM, 0x437f0001
.endif
.if WORDS == 2
    mov.setf -, ra15
.endif
.if !FILL
    brr.anyz -, :final
.endif
.if EARLY && WIDTH == 2
    mov r2, unif; mov r3, NORM
    mov ra9, unif; fmul r0, ra0+PART0, r3
.elseif EARLY && SLOTS == 8
    # The compact inner loop reloads the first partial in all three
    # iterations. B0 only becomes available after that loop retires.
    mov r2, unif; mov r3, NORM
    fmul r0, ra0+PART0, r3
.elseif EARLY
    mov r2, unif; fmul r0, ra0+PART0, r3
.elseif FIRST_FUSE
    mov r2, unif
    .if WIDTH == 2
        mov r3, unif
    .endif
.elseif SLOTS >= 6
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
    .elseif !FILL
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
.if (SLOTS < 6 || FIRST_FUSE) && !FILL
    nop
.endif
.if DRAIN
    :scale_next
.endif
.rep tail, 2
    .if tail == 1
        :final
    .endif
    .rep slot, SLOTS
        .set off, slot*WIDTH
        .if PAIR_FACTORS && slot%2 == 0
            mov ra7, r4
        .endif
        .if tail == 0 || slot < TAIL_FILL
            .if TWO_BASES && slot < 4
                add ra3, ra3, STRIDE; mov t0s, ra3
            .elseif SLOTS == 5 && slot == 0
                add ra3, ra3, rb30; mov t0s, ra3
            .elseif (DUAL == 4 && slot >= 4) || (DUAL == 1 && slot%2 == 1)
                add ra2, ra2, STRIDE; mov t1s, ra2
            .elseif (FIVE_AHEAD && slot == 3) || (ALT && slot%2 == 1)
                add ra2, ra2, STRIDE; mov t1s, ra2
            .else
                add ra2, ra2, STRIDE; mov t0s, ra2
            .endif
        .endif
        .if !EARLY
            fmul r0, ra0+PART0+off, NORM
        .endif
        .if WIDTH == 2
            fsub r0, r0, r2; fmul r1, ra1+PART0+off, NORM
            .if FILL && !INTERLEAVE && tail == 0 && slot == SLOTS-1
                brr -, :group
            .endif
            .if PAIR_FACTORS
                .if slot%2 == 0
                    fsub r1, r1, r3; fmul r0, r0, ra7.16af
                    fadd SUM0+off, SUM0+off, r0; fmul r1, r1, ra7.16af
                .else
                    fsub r1, r1, r3; fmul r0, r0, ra7.16bf
                    fadd SUM0+off, SUM0+off, r0; fmul r1, r1, ra7.16bf
                .endif
                .if slot == 1
                    fadd SUM0+1+off, SUM0+1+off, r1; ldtmu1
                .else
                    fadd SUM0+1+off, SUM0+1+off, r1
                .endif
            .else
            .if EARLY
                fsub r1, r1, ra9; fmul r0, r0, r4
            .else
                fsub r1, r1, r3; fmul r0, r0, r4
            .endif
            .if INTERLEAVE && !tail
                # Once r2/r3 hold the current zero corrections, the A8/9
                # partials and all 16 inputs are free. Read four uniforms
                # between each scale vector. The last return is word zero.
                fadd SUM0+off, SUM0+off, r0; fmul r1, r1, r4
                fadd SUM0+1+off, SUM0+1+off, r1
                .if slot == 0
                    mov r0, unif; mov rb0, unif
                    mov r1, unif; mov rb1, unif
                    fadd ra8, r0, unif; mov rb2, unif
                    fadd ra9, r1, unif; mov rb3, unif; ldtmu0
                .elseif slot == 1
                    # A8/9 and A5 cannot be read together. Borrow the
                    # nibble mask register until the next group starts.
                    ldi r5rep, 0x3d800000
                    fadd r0, ra8, unif; mov rb4, unif
                    fadd r1, ra9, unif; mov rb5, unif
                    fadd ra8, r0, unif; mov rb6, unif
                    fadd ra9, r1, unif; mov rb7, unif; ldtmu0
                .else
                    fadd r0, ra8, unif; fmul rb0+slot*4, unif, r5
                    .if slot == 3
                        brr -, :resumed
                    .endif
                    fadd r1, ra9, unif; fmul rb1+slot*4, unif, r5
                    fadd ra8, r0, unif; fmul rb2+slot*4, unif, ra5
                    fadd ra9, r1, unif; fmul rb3+slot*4, unif, ra5; ldtmu0
                .endif
            .elseif off == 14
                fadd ra10, ra10, r0; fmul r1, r1, r4
                .ifset SPAN_WARM
                    fadd ra12, ra12, r1; ldtmu1
                .else
                    fadd ra12, ra12, r1
                .endif
            .elseif slot == SLOTS-1
                fadd SUM0+off, SUM0+off, r0; fmul r1, r1, r4
                .ifset WARM_X
                    fadd SUM0+1+off, SUM0+1+off, r1; ldtmu1
                .else
                    fadd SUM0+1+off, SUM0+1+off, r1
                .endif
            .else
                fadd SUM0+off, SUM0+off, r0; fmul r1, r1, r4
                .if EARLY && ((FIVE_AHEAD && slot == 2) || (DUAL == 4 && slot >= 3) || (DUAL == 1 && slot%2 == 0))
                    fadd SUM0+1+off, SUM0+1+off, r1; fmul r0, ra2+PART0+off, r3; ldtmu1
                .elseif EARLY
                    fadd SUM0+1+off, SUM0+1+off, r1; fmul r0, ra2+PART0+off, r3; ldtmu0
                .elseif SCALE_TMU || (ALT && slot%2 == 0) || (FIVE_AHEAD && slot == 2)
                    fadd SUM0+1+off, SUM0+1+off, r1; ldtmu1
                .else
                    fadd SUM0+1+off, SUM0+1+off, r1; ldtmu0
                .endif
            .endif
            .endif
        .else
            .if FILL && tail == 0 && slot == SLOTS-1
                brr -, :group
            .endif
            fsub r0, r0, r2
            .if PAIR_FACTORS
                .if slot%2 == 0
                    fmul r0, r0, ra7.16af
                .else
                    fmul r0, r0, ra7.16bf
                .endif
                .if slot == 1
                    fadd SUM0+off, SUM0+off, r0; ldtmu1
                .else
                    fadd SUM0+off, SUM0+off, r0
                .endif
            .else
            fmul r0, r0, r4
            .if slot == SLOTS-1
                fadd SUM0+off, SUM0+off, r0
            .else
                .if EARLY && ((FIVE_AHEAD && slot == 2) || (DUAL == 4 && slot >= 3) || (DUAL == 1 && slot%2 == 0))
                    fadd SUM0+off, SUM0+off, r0; fmul r0, ra1+PART0+off, r3; ldtmu1
                .elseif EARLY
                    fadd SUM0+off, SUM0+off, r0; fmul r0, ra1+PART0+off, r3; ldtmu0
                .elseif (DUAL == 4 && slot >= 3) || (DUAL == 1 && slot%2 == 0)
                    fadd SUM0+off, SUM0+off, r0; ldtmu1
                .elseif SCALE_TMU || (ALT && slot%2 == 0) || (FIVE_AHEAD && slot == 2)
                    fadd SUM0+off, SUM0+off, r0; ldtmu1
                .else
                    fadd SUM0+off, SUM0+off, r0; ldtmu0
                .endif
            .endif
            .endif
        .endif
    .endr
    .if tail == 0 && !FILL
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
    .ifset LEXICAL
    ldi r0, (768-4)*560
    add ra2, ra2, r0
    .else
    nop
    nop
    .endif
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
.if SLOTS == 8
    mov rb0, ra7
.endif
mov -, mutex_acq
.ifset PANEL_DMA
    # 2 x 4 slots: one horizontal DMA for both positions. The ARM
    # consumer reads [panel][position][768] directly.
    mov vw_setup, vpm_setup(0, 1, h32(0))
    .rep a,2
        .rep i,4
            mov vpm, SUM0+i*WIDTH+a
        .endr
    .endr
    mov vw_setup, vdw_setup_1(704)
    mov vw_setup, vdw_setup_0(8,16,dma_h32(0,0))
    mov vw_addr, ra1
    mov -, vw_wait
.else
.rep a,WIDTH
    mov vw_setup, vpm_setup(0, 1, h32(0))
    .rep i,SLOTS
        .if i*WIDTH+a == 14
            mov vpm, ra10
        .elseif i*WIDTH+a == 15
            mov vpm, ra12
        .else
            mov vpm, SUM0+i*WIDTH+a
        .endif
    .endr
    .ifset SPLIT_K
        # Two workers may alternate vectors within a 64-row strip.
        mov vw_setup, vdw_setup_1(256/SLOTS-64)
    .else
        mov vw_setup, vdw_setup_1(704)
    .endif
    mov vw_setup, vdw_setup_0(SLOTS,16,dma_h32(0,0))
    .if a == 0
        mov vw_addr, ra1
    .elseif SLOTS == 8
        add vw_addr, ra1, rb0
    .else
        add vw_addr, ra1, rb17
    .endif
    mov -, vw_wait
.endr
.endif
mov mutex_rel, 0
.if SLOTS != 5
.ifset ADJACENT
    # Two pointers walked the even/odd 768-row panels in parallel.
    # Each pointer must skip the panel just consumed by the other.
    ldi rb0, 768*896*5/8
.endif
.if SLOTS >= 6
    ldi r3, 768*SLOTS
.endif
.ifset CLUSTERED
    mov r0, ra3
.endif
sub.setf ra0, ra0, 1
brr.anynz -, :bundle
.if SLOTS >= 6
    add ra1, ra1, r3
.else
    add ra1, ra1, rb20
.endif
.ifset ADJACENT
add ra2, ra2, rb0
add ra3, ra3, rb0
.else
.ifset LEXICAL
ldi r0, (768-4)*560
add ra2, ra2, r0
.else
.ifset START_DOWN
add ra2, ra2, rb19
.else
.ifset CLUSTERED
add ra2, ra2, r0
.else
nop
.endif
.endif
nop
.endif
.endif
.endif
.endif
thrend
nop
nop
