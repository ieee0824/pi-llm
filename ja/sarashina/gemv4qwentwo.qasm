# Two Q4 inputs are interleaved, with each upper four coefficients
# divided by 16 and 8 * sum(original input) after every 32 columns.
# Both outputs have independent partial sums. An approximate order.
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
ldi ra5, 0xbfffffc0
.rep i, 6
    mov -, unif
.endr
add rb5, ra5, unif
ldi rb8, 0x0f0f0f0f
ldi r5rep, 0xf0f0f0f0
ldi rb6, 256
ldi rb11, 1280
ldi rb12, 512
ldi rb17, 0x437f0001
mov ra16, 1
mul24 r1, elem_num, rb0
add ra2, ra2, r1
add ra3, ra3, r1
:bundle
mov unif_addr, ra4
add ra2, ra2, rb6; mov t0s, ra2
mov rb14, ra6
add ra2, ra2, rb6; mov t0s, ra2
mov ra20, 0
mov ra21, 0
add ra2, ra2, rb6; mov t0s, ra2
ldtmu0
:group
.rep tail, 2
    .rep word, 4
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
        .if word == 0
            and ra19, r4, r5; fmul r0, ra18.8af, unif
            sub.setf rb14, rb14, ra16
            fmul r1, ra18.8af, unif
            fmul r2, ra18.8bf, unif
        .else
            and ra19, r4, r5; fmul r2, ra18.8af, unif
            fadd r0, r0, r2; fmul r2, ra18.8af, unif
            fadd r1, r1, r2; fmul r2, ra18.8bf, unif
        .endif
        fadd r0, r0, r2; fmul r2, ra18.8bf, unif
        fadd r1, r1, r2; fmul r2, ra18.8cf, unif
        fadd r0, r0, r2; fmul r2, ra18.8cf, unif
        fadd r1, r1, r2; fmul r2, ra18.8df, unif
        fadd r0, r0, r2; fmul r2, ra18.8df, unif
        fadd r1, r1, r2; fmul r2, ra19.8af, unif
        fadd r0, r0, r2; fmul r2, ra19.8af, unif
        fadd r1, r1, r2; fmul r2, ra19.8bf, unif
        fadd r0, r0, r2; fmul r2, ra19.8bf, unif
        fadd r1, r1, r2; fmul r2, ra19.8cf, unif
        fadd r0, r0, r2; fmul r2, ra19.8cf, unif
        fadd r1, r1, r2; fmul r2, ra19.8df, unif
        fadd r0, r0, r2; fmul r2, ra19.8df, unif
        fadd r1, r1, r2; ldtmu0
    .endr
    .if tail == 0
        add ra2, ra2, rb6; mov t0s, ra2
    .endif
    fmul r0, r0, rb17
    fmul r1, r1, rb17
    fsub r0, r0, unif
    fsub r1, r1, unif; fmul r0, r0, r4
    .if tail == 0
        brr.anynz -, :group
    .endif
    fadd ra20, ra20, r0; fmul r1, r1, r4
    .if tail == 0
        fadd ra21, ra21, r1; ldtmu0
        nop
    .else
        fadd ra21, ra21, r1
    .endif
.endr
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
mov vpm, ra20
mov vpm, ra21
mov vw_setup, rb5
mov vw_setup, vdw_setup_0(2, 16, dma_h32(0,0))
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
