# Three signed input vectors in two unsigned mul24 operands. The first
# and last vectors sit in the low halves. The second is 64*u - 65*v.
# 32 inputs per group, separate scales and abs sum <= 4095 per vector.
# Scale, layout and request order of QW41 weights are unchanged.
# A20:27 = four pairs of partial dots, B16:27 = 12 FP32 accumulators.
mov ra0,unif
mov ra1,unif
mov ra2,unif
mov ra4,unif
mov ra6,unif
mov rb28,unif
ldi rb29,16
ldi rb30,0x8000
ldi rb31,768
ldi r5rep,0x0f0f0f0f
mul24 r0,elem_num,4
add ra2,ra2,r0
:bundle
mov unif_addr,ra4
add ra2,ra2,rb31; mov t0s,ra2
mov ra15,ra6
.rep k,3
    add ra2,ra2,rb31; mov t0s,ra2
    .rep j,4
        mov rb16+4*k+j,0
    .endr
.endr
:group
sub.setf ra15,ra15,1
.rep w,4
    .rep j,16
        .if w==0 && j==15
            mov rb0+j,unif; ldtmu0
        .else
            mov rb0+j,unif
        .endif
    .endr
    .rep s,4
        .if w==0
            and ra18,r4,r5
            shr r2,r4,4
        .else
            and ra18,r4,r5; mov r0,ra20+2*s
            shr r2,r4,4; mov r1,ra21+2*s
        .endif
        and ra19,r2,r5; mul24 r2,ra18.8a,rb0
        add ra2,ra2,rb31; mov t0s,ra2
        .if w==0
            mov r0,r2; mul24 r2,ra18.8a,rb1
            mov r1,r2; mul24 r2,ra18.8b,rb2
        .else
            add r0,r0,r2; mul24 r2,ra18.8a,rb1
            add r1,r1,r2; mul24 r2,ra18.8b,rb2
        .endif
        add r0,r0,r2; mul24 r2,ra18.8b,rb3
        add r1,r1,r2; mul24 r2,ra18.8c,rb4
        add r0,r0,r2; mul24 r2,ra18.8c,rb5
        add r1,r1,r2; mul24 r2,ra18.8d,rb6
        add r0,r0,r2; mul24 r2,ra18.8d,rb7
        add r1,r1,r2; mul24 r2,ra19.8a,rb8
        add r0,r0,r2; mul24 r2,ra19.8a,rb9
        add r1,r1,r2; mul24 r2,ra19.8b,rb10
        add r0,r0,r2; mul24 r2,ra19.8b,rb11
        add r1,r1,r2; mul24 r2,ra19.8c,rb12
        add r0,r0,r2; mul24 r2,ra19.8c,rb13
        add r1,r1,r2; mul24 r2,ra19.8d,rb14
        add ra20+2*s,r0,r2; mul24 r2,ra19.8d,rb15
        add ra21+2*s,r1,r2; ldtmu0
    .endr
.endr
mov rb0,unif
mov rb1,unif
brr.anyz -, :final
mov rb2,unif
mov rb3,unif
mov rb4,unif
.rep tail,2
    .if tail
        :final
    .endif
    .rep s,4
        .if !tail
            add ra2,ra2,rb31; mov t0s,ra2
        .endif
        # Add 32768 - 8*sum(x). The low dot cannot carry or borrow.
        add r0,ra20+2*s,rb0
        add r1,ra21+2*s,rb1
        xor ra16,r0,rb30
        xor ra17,r1,rb30
        shr r2,ra16,rb29
        shr r3,ra17,rb29
        sub r2,r2,r3
        shl r2,r2,6
        sub ra10,r2,r3
        itof r0,ra16.16a
        itof r2,ra17.16a
        itof r1,ra10.16a
        fmul r0,r0,rb2
        fmul r2,r2,rb4
        fmul r1,r1,rb3
        fmul r0,r0,r4
        .if !tail && s==3
            brr -, :group
        .endif
        fadd rb16+3*s,rb16+3*s,r0; fmul r2,r2,r4
        fadd rb18+3*s,rb18+3*s,r2; fmul r1,r1,r4
        .if s==3
            fadd rb17+3*s,rb17+3*s,r1
        .else
            fadd rb17+3*s,rb17+3*s,r1; ldtmu0
        .endif
    .endr
.endr
mov r3,ra1
mov -,mutex_acq
.rep a,3
    mov vw_setup,vpm_setup(0,1,h32(0))
    .rep s,4
        mov vpm,rb16+3*s+a
    .endr
    mov vw_setup,vdw_setup_1(704)
    mov vw_setup,vdw_setup_0(4,16,dma_h32(0,0))
    mov vw_addr,r3
    add r3,r3,rb28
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
