# Three positions, four 192-row slots. One activation broadcast serves
# four output vectors. Same per-row FP order as flow1 and flow2.
# A0:6 metadata, A7:9 row corrections, A10 word count, A11:15 masks
# and unpack sources, A16:27 partials. B0:23 inputs, B24:31 + A28:31
# group totals. Compact words 1..3 to keep the loop within the I-cache.
mov ra0, unif
mov ra1, unif
mov ra2, unif
mov ra3, unif
mov ra4, unif
mov ra13, unif
ldi ra6, 0x3d800000
ldi ra11, 0x0f0f0f0f
ldi ra12, 0xf0f0f0f0
ldi r5rep, 768
mul24 r0, elem_num, 4
add ra2,ra2,r0
:bundle
mov unif_addr,ra3
add ra2,ra2,r5; mov t0s,ra2
mov ra5,ra4
add ra2,ra2,r5; mov t0s,ra2
.rep j, 8
    mov rb24+j, 0
.endr
add ra2,ra2,r5; mov t0s,ra2
.rep j, 4
    mov ra28+j, 0
.endr
add ra2,ra2,r5; mov t0s,ra2
:group
sub ra5,ra5,1
mov ra10,3
.rep word, 2
    .if word == 1
        :again
        sub.setf ra10,ra10,1
    .endif
    .rep j, 8
        .rep a, 3
            .if j == 0 && word == 0
                mov r0+a,unif; mov rb0+a,unif
            .elseif j == 0
                fadd r0+a,ra7+a,unif; mov rb0+a,unif
            .elseif j < 4
                fadd r0+a,r0+a,unif; mov rb0+3*j+a,unif
            .elseif j < 7
                fadd r0+a,r0+a,unif; fmul rb0+3*j+a,ra6,unif
            .elseif word == 0 && a == 2
                fadd ra7+a,r0+a,unif; fmul rb0+3*j+a,ra6,unif; ldtmu0
            .else
                fadd ra7+a,r0+a,unif; fmul rb0+3*j+a,ra6,unif
            .endif
        .endr
    .endr
    .rep s,4
        .set P, 16+s*3
        and ra14,r4,ra11
        add ra2,ra2,r5; mov t0s,ra2
        .if word > 0
            mov r0,ra0+P
            mov r1,ra0+P+1
            mov r2,ra0+P+2
        .endif
        mov r3,ra12
        and ra15,r4,r3; fmul r3,ra14.8af,rb0
        .rep i,23
            .set k, (i+1)/3
            .if k == 0
                .set W, ra14.8af
            .elseif k == 1
                .set W, ra14.8bf
            .elseif k == 2
                .set W, ra14.8cf
            .elseif k == 3
                .set W, ra14.8df
            .elseif k == 4
                .set W, ra15.8af
            .elseif k == 5
                .set W, ra15.8bf
            .elseif k == 6
                .set W, ra15.8cf
            .else
                .set W, ra15.8df
            .endif
            .if word == 1 && s == 3 && i == 21
                brr.anynz -, :again
            .endif
            .if word == 0 && i < 3
                mov r0+i,r3; fmul r3,W,rb1+i
            .elseif i >= 21
                fadd ra0+P+i%3,r0+i%3,r3; fmul r3,W,rb1+i
            .else
                fadd r0+i%3,r0+i%3,r3; fmul r3,W,rb1+i
            .endif
        .endr
        fadd ra0+P+2,r2,r3; ldtmu0
    .endr
.endr
mov.setf -,ra5
ldi rb0,0x437f0001
ldi r0,0x41000000
brr.anyz -, :final
fmul ra7,ra7,r0
fmul ra8,ra8,r0
fmul ra9,ra9,r0
.rep tail,2
    .if tail
        :final
    .endif
    .rep s,4
        .if !tail
            add ra2,ra2,r5; mov t0s,ra2
        .endif
        .rep a,3
            fmul r0+a,ra16+3*s+a,rb0
        .endr
        fsub r0,r0,ra7
        fsub r1,r1,ra8; fmul r0,r0,r4
        fsub r2,r2,ra9; fmul r1,r1,r4
        .if !tail && s == 3
            brr -, :group
        .endif
        .if s < 3
            fadd rb24+3*s,rb24+3*s,r0; fmul r2,r2,r4
            fadd rb25+3*s,rb25+3*s,r1
            .if s == 2
                fadd ra28,ra28,r2; ldtmu0
            .else
                fadd rb26+3*s,rb26+3*s,r2; ldtmu0
            .endif
        .else
            fadd ra29,ra29,r0; fmul r2,r2,r4
            fadd ra30,ra30,r1
            fadd ra31,ra31,r2
        .endif
    .endr
.endr
mov rb0,ra13
mov r3,ra1
mov -,mutex_acq
.rep a,3
    mov vw_setup,vpm_setup(0,1,h32(0))
    .rep s,4
        .if s*3+a<8
            mov vpm,rb24+3*s+a
        .else
            mov vpm,ra20+3*s+a
        .endif
    .endr
    mov vw_setup,vdw_setup_1(704)
    mov vw_setup,vdw_setup_0(4,16,dma_h32(0,0))
    mov vw_addr,r3
    add r3,r3,rb0
    mov -,vw_wait
.endr
mov mutex_rel,0
ldi r3,3072
sub.setf ra0,ra0,1
brr.anynz -, :bundle
add ra1,ra1,r3
nop
nop
thrend
nop
nop
