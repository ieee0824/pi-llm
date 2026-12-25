# Two signed activation vectors in each unsigned 24-bit operand.
# The weights stay QW41, with a full FP32 scale every 32 values.
# A20:23 = packed products, A24:27 = four independent weight sums.
# B0:7 = inputs across four slots, B21:28 = eight FP32 totals.
mov ra0,unif
mov ra1,unif
mov ra2,unif
mov ra4,unif
mov ra6,unif
mov rb17,unif
ldi rb31,768
ldi rb10,0x00ff00ff
ldi rb11,16
ldi rb12,23
ldi rb13,0x8000
ldi rb20,3072
ldi r5rep,0x0f0f0f0f
mul24 r0,elem_num,4
add ra2,ra2,r0
:bundle
mov unif_addr,ra4
add ra2,ra2,rb31; mov t0s,ra2
mov ra15,ra6
add ra2,ra2,rb31; mov t0s,ra2
.rep j,4
    mov rb21+j,0
.endr
add ra2,ra2,rb31; mov t0s,ra2
.rep j,4
    mov rb25+j,0
.endr
add ra2,ra2,rb31; mov t0s,ra2
:group
sub.setf ra15,ra15,1
.rep w,4
    .rep j,8
        .if w==0 && j==7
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
            and ra18,r4,r5; mov r0,ra20+s
            shr r2,r4,4; mov r1,ra24+s
        .endif
        and ra19,r2,r5; mul24 r2,ra18.8a,rb0
        add ra2,ra2,rb31; mov t0s,ra2
        .if w==0
            mov r1,ra18
            add ra24+s,r1,ra19
        .else
            add r1,r1,ra18
            add ra24+s,r1,ra19
        .endif
        .if w==0
            mov r0,r2; mul24 r2,ra18.8b,rb1
        .else
            add r0,r0,r2; mul24 r2,ra18.8b,rb1
        .endif
        add r0,r0,r2; mul24 r2,ra18.8c,rb2
        add r0,r0,r2; mul24 r2,ra18.8d,rb3
        add r0,r0,r2; mul24 r2,ra19.8a,rb4
        add r0,r0,r2; mul24 r2,ra19.8b,rb5
        add r0,r0,r2; mul24 r2,ra19.8c,rb6
        add r0,r0,r2; mul24 r2,ra19.8d,rb7
        add ra20+s,r0,r2; ldtmu0
    .endr
.endr
brr.anyz -, :final
mov rb0,unif
mov rb1,unif
mov rb2,unif
.rep tail,2
    .if tail
        :final
    .endif
    .rep s,4
        .if !tail
            add ra2,ra2,rb31; mov t0s,ra2
        .endif
        # Sum four bytes in two steps. Each byte is at most 120.
        shr r0,ra24+s,8
        and r1,ra24+s,rb10
        and r0,r0,rb10
        add r0,r0,r1
        shr r1,r0,rb11
        add r0,r0,r1
        shl r0,r0,rb12
        # U32 = 0x80008000 - 8*sum(P). Remove the 128 offset,
        # undo the bias and convert each signed half to FP32.
        add r1,ra20+s,rb0
        sub r0,r1,r0
        xor ra16,r0,rb13
        nop
        itof r0,ra16.16a
        itof r1,ra16.16b
        fmul r0,r0,rb1
        fmul r1,r1,rb2
        .if !tail && s==3
            brr -, :group
        .endif
        fmul r0,r0,r4
        fadd rb21+2*s,rb21+2*s,r0; fmul r1,r1,r4
        .if s==3
            fadd rb22+2*s,rb22+2*s,r1
        .else
            fadd rb22+2*s,rb22+2*s,r1; ldtmu0
        .endif
    .endr
.endr
mov -,mutex_acq
.rep a,2
    mov vw_setup,vpm_setup(0,1,h32(0))
    .rep j,4
        mov vpm,rb21+j*2+a
    .endr
    mov vw_setup,vdw_setup_1(704)
    mov vw_setup,vdw_setup_0(4,16,dma_h32(0,0))
    .if a==0
        mov vw_addr,ra1
    .else
        add vw_addr,ra1,rb17
    .endif
    mov -,vw_wait
.endr
mov mutex_rel,0
sub.setf ra0,ra0,1
brr.anynz -, :bundle
add ra1,ra1,rb20
nop
nop
thrend
nop
nop
