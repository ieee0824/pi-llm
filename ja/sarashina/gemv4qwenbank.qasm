# Four independent 16-row outputs share one 32-element activation file.
# Within each group the four vectors follow in order. Four Q4 planes
# and a scale are contiguous across all lanes of participating workers.
mov ra0, unif
mov ra1, unif
mov ra2, unif
mov ra4, unif
mov r5rep, unif
mov ra5, unif
mov ra6, unif
mov ra7, unif
ldi ra16, 0xf0f0f0f0
ldi ra17, 0x0f0f0f0f
ldi ra10, 0x437f0001
mul24 r1, elem_num, 4
add ra2, ra2, r1
:bundle
mov unif_addr, ra4
add ra2, ra2, r5; mov t0s, ra2
mov ra15, ra6
add ra2, ra2, r5; mov t0s, ra2
.rep i, 4
    mov ra20+i, 0
.endr
add ra2, ra2, r5; mov t0s, ra2
:group
.rep i,32
    mov rb0+i, unif
.endr
sub.setf ra15, ra15, 1
mov r3, ra16; ldtmu0
mov ra8, unif
.rep slot,5
    .if slot == 3
        brr.anyz -, :final
        nop
        nop
        nop
    .elseif slot == 4
        :final
    .endif
    .rep word,4
        and ra18, r4, ra17
        .if slot != 4 || word < 2
            add ra2, ra2, r5; mov t0s, ra2
        .else
            nop
        .endif
        and ra19, r4, r3; fmul r2, ra18.8af, rb0+8*word
        .if word == 0
            fmul r0, ra18.8bf, rb1+8*word
        .else
            fadd r0, r0, r2; fmul r2, ra18.8bf, rb1+8*word
        .endif
        fadd r0, r0, r2; fmul r2, ra18.8cf, rb2+8*word
        fadd r0, r0, r2; fmul r2, ra18.8df, rb3+8*word
        fadd r0, r0, r2; fmul r2, ra19.8af, rb4+8*word
        fadd r0, r0, r2; fmul r2, ra19.8bf, rb5+8*word
        fadd r0, r0, r2; fmul r2, ra19.8cf, rb6+8*word
        fadd r0, r0, r2; fmul r2, ra19.8df, rb7+8*word
        fadd r0, r0, r2; ldtmu0
    .endr
    .if slot != 4
        add ra2, ra2, r5; mov t0s, ra2
    .endif
    fmul r2, r0, ra10
    .if slot == 3
        brr -, :group
    .endif
    fsub r2, r2, ra8
    fmul r2, r2, r4
    .if slot < 3
        fadd ra20+slot, ra20+slot, r2; ldtmu0
    .else
        fadd ra23, ra23, r2
    .endif
.endr
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
.rep i,4
    mov vpm, ra20+i
.endr
mov vw_setup, ra7
mov vw_setup, vdw_setup_0(4,16,dma_h32(0,0))
mov vw_addr, ra1
mov -, vw_wait
mov mutex_rel, 0
sub.setf ra0, ra0, 1
brr.anynz -, :bundle
mov r1, ra5
add ra1, ra1, r1
nop
thrend
nop
nop
