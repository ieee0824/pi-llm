.ifset PAIR_Q4
# For each coefficient, finish the previous position's final product
# while multiplying the next coefficient. The input stream is interleaved
# by position. Each dot product still uses four independent partial sums.
.macro q4_positions, code, prev, part
    sub r2, code, 8
    itof r2, r2
    .if prev < 0
        fmul r1, r2, unif
    .else
        .ifset QUAD_Q4
            fadd ra9+prev, ra9+prev, r1; fmul r1, r2, unif
        .else
            fadd ra24+prev, ra24+prev, r1; fmul r1, r2, unif
        .endif
    .endif
    fadd ra20+part, ra20+part, r1; fmul r1, r2, unif
    .ifset QUAD_Q4
        fadd ra24+part, ra24+part, r1; fmul r1, r2, unif
        fadd ra28+part, ra28+part, r1; fmul r1, r2, unif
    .endif
.endm
.endif

# Direct SFM2 P4V2 GEMV. A 64-byte fetch holds 16 lanes of 8
# consecutive codes. Keep the same four partial sums and input order
# as gemv.qasm. The TMU never has more than three requests pending.
# Uniforms 0..4: 16-row bundles, destination, code base, scales, input.
mov ra0, unif
mov ra1, unif
mov ra2, unif
mov ra3, unif
mov ra4, unif
# 5..10: lane offset in bytes (4), scale stride in bytes, batch, input and output
# strides in bytes, number of quantization groups per row.
mov rb0, unif
mov rb1, unif
mov ra5, unif
mov rb2, unif
mov rb3, unif
mov ra6, unif
# 11..14: regular and final group sizes in units of 32 elements,
# steps to the next bundle's first code and scale.
mov ra7, unif
mov ra8, unif
mov rb4, unif
mov rb5, unif
# 15..16: remaining bundle count on the first tail bundle, and
# adjustment from end of head to start of tail. Both 0 if no split.
mov rb9, unif
mov rb10, unif
.ifset PAIR_Q4
    # Uniform 17: one output vector in bytes. Batch counts pairs,
    # input and output strides describe two complete vectors each.
    mov rb11, unif
.endif
ldi rb8, 0x0f0f0f0f
mov rb6, 64
mov rb7, 4
mul24 r0, elem_num, rb0
mul24 r1, elem_num, rb1
add ra2, ra2, r0
add ra3, ra3, r1
:bundle
sub.setf -, ra0, rb9
add.ifz ra2, ra2, rb10
mov ra10, ra4
mov ra11, ra1
mov ra12, ra5
:batch
mov unif_addr, ra10
mov r0, ra2
mov ra13, ra3
mov ra14, ra6
mov ra15, 0
.ifset PAIR_Q4
    mov ra17, 0
    .ifset QUAD_Q4
        # Save the batch cursors in B. A9..A12 are now available to
        # accumulate the fourth dot product alongside A20..A31.
        mov rb12, ra10
        mov rb13, ra11
        mov rb14, ra12
        mov rb15, 0
        mov rb16, 0
    .endif
.endif
:group
sub.setf ra14, ra14, 1
mov r3, ra7
mov.ifz r3, ra8
mov ra16, r3
mov ra20, 0
mov ra21, 0
mov ra22, 0
mov ra23, 0
.ifset PAIR_Q4
    mov ra24, 0
    mov ra25, 0
    mov ra26, 0
    mov ra27, 0
    .ifset QUAD_Q4
        mov ra28, 0
        mov ra29, 0
        mov ra30, 0
        mov ra31, 0
        mov ra9, 0
        mov ra10, 0
        mov ra11, 0
        mov ra12, 0
    .endif
.endif
.ifset TMU_AHEAD
    # Initial request for this group only. On subsequent chunks the
    # first word is already queued by the preceding chunk.
    add r0, r0, rb6; mov t0s, r0
.endif
:chunk
.ifset TMU_AHEAD
    .rep i, 2
        add r0, r0, rb6; mov t0s, r0
    .endr
.else
    .rep i, 3
        add r0, r0, rb6; mov t0s, r0
    .endr
.endif
.rep i, 4
    .ifset FOLD_TMU
        .if i == 0
            ldtmu0
        .endif
    .else
        ldtmu0
    .endif
    and ra18, r4, rb8
    shr r1, r4, 4
    and ra19, r1, rb8
    .if i < 1
        add r0, r0, rb6; mov t0s, r0
    .endif
    .ifset TMU_AHEAD
        .if i == 1
            # Requests 3 and 4 remain in flight. Select one extra read,
            # either another code word or the current group's scale.
            # The branch consumes these same flags after the dot products.
            sub.setf ra16, ra16, 1; mov r3, r0
            mov.ifz r3, ra13
            add.ifnz r0, r0, rb6; mov t0s, r3
        .endif
    .endif
    .ifset PAIR_Q4
        q4_positions ra18.8ai, -1, 0
        q4_positions ra18.8bi, 0, 1
        q4_positions ra18.8ci, 1, 2
        q4_positions ra18.8di, 2, 3
        q4_positions ra19.8ai, 3, 0
        q4_positions ra19.8bi, 0, 1
        q4_positions ra19.8ci, 1, 2
        q4_positions ra19.8di, 2, 3
        .ifset QUAD_Q4
            fadd ra12, ra12, r1
        .else
            fadd ra27, ra27, r1
        .endif
    .else
    .ifset DUAL_Q4
        # A and B supply the previous sum and current input. Only
        # floating-point instructions share an issue slot. Combining
        # an integer byte unpack with FMUL changes its interpretation.
        sub r2, ra18.8ai, 8
        itof r2, r2
        fmul r1, r2, unif
        sub r2, ra18.8bi, 8
        itof r2, r2
        fadd ra20, ra20, r1; fmul r1, r2, unif
        sub r2, ra18.8ci, 8
        itof r2, r2
        fadd ra21, ra21, r1; fmul r1, r2, unif
        sub r2, ra18.8di, 8
        itof r2, r2
        fadd ra22, ra22, r1; fmul r1, r2, unif
        sub r2, ra19.8ai, 8
        itof r2, r2
        fadd ra23, ra23, r1; fmul r1, r2, unif
        sub r2, ra19.8bi, 8
        itof r2, r2
        fadd ra20, ra20, r1; fmul r1, r2, unif
        sub r2, ra19.8ci, 8
        itof r2, r2
        fadd ra21, ra21, r1; fmul r1, r2, unif
        sub r2, ra19.8di, 8
        .ifset FILL_BRANCH
            .if i == 3
                # ra16 and flags came from the second word. Finish the
                # last three ALUs on both paths before the PC changes.
                brr.anynz -, :chunk
            .endif
        .endif
        itof r2, r2
        fadd ra22, ra22, r1; fmul r1, r2, unif
        .ifset FOLD_TMU
            .if i < 3
                fadd ra23, ra23, r1; ldtmu0
            .else
                fadd ra23, ra23, r1
            .endif
        .else
            fadd ra23, ra23, r1
        .endif
    .else
        sub r2, ra18.8ai, 8
        itof r2, r2
        fmul r2, r2, unif
        fadd ra20, ra20, r2
        sub r2, ra18.8bi, 8
        itof r2, r2
        fmul r2, r2, unif
        fadd ra21, ra21, r2
        sub r2, ra18.8ci, 8
        itof r2, r2
        fmul r2, r2, unif
        fadd ra22, ra22, r2
        sub r2, ra18.8di, 8
        itof r2, r2
        fmul r2, r2, unif
        fadd ra23, ra23, r2
        sub r2, ra19.8ai, 8
        itof r2, r2
        fmul r2, r2, unif
        fadd ra20, ra20, r2
        sub r2, ra19.8bi, 8
        itof r2, r2
        fmul r2, r2, unif
        fadd ra21, ra21, r2
        sub r2, ra19.8ci, 8
        itof r2, r2
        fmul r2, r2, unif
        fadd ra22, ra22, r2
        sub r2, ra19.8di, 8
        itof r2, r2
        fmul r2, r2, unif
        fadd ra23, ra23, r2
    .endif
    .endif
.endr
.ifset TMU_AHEAD
.else
    sub.setf ra16, ra16, 1
.endif
.ifset FILL_BRANCH
.else
    brr.anynz -, :chunk
    nop
    nop
    nop
.endif
.ifset TMU_AHEAD
.else
    mov t0s, ra13
.endif
add ra13, ra13, rb7
mov r1, ra20
mov r2, ra22
fadd r1, r1, ra21
fadd r2, r2, ra23
.ifset FOLD_TMU
    fadd r1, r1, r2; ldtmu0
.else
    fadd r1, r1, r2
    ldtmu0
.endif
fmul r2, r1, r4
fadd ra15, ra15, r2
.ifset PAIR_Q4
    mov r1, ra24
    mov r2, ra26
    fadd r1, r1, ra25
    fadd r2, r2, ra27
    fadd r1, r1, r2
    fmul r2, r1, r4
    fadd ra17, ra17, r2
    .ifset QUAD_Q4
        mov r1, ra28
        mov r2, ra30
        fadd r1, r1, ra29
        fadd r2, r2, ra31
        fadd r1, r1, r2
        fmul r2, r1, r4
        fadd rb15, rb15, r2
        mov r1, ra9
        mov r2, ra11
        fadd r1, r1, ra10
        fadd r2, r2, ra12
        fadd r1, r1, r2
        fmul r2, r1, r4
        fadd rb16, rb16, r2
    .endif
.endif
sub.setf -, ra14, 0
brr.anynz -, :group
.ifset QUAD_Q4
    mov ra10, rb12
    mov ra11, rb13
    mov ra12, rb14
.else
    nop
    nop
    nop
.endif

# One complete VPM row and a single locked DMA per SIMD vector.
mov -, mutex_acq
mov vw_setup, vpm_setup(0, 1, h32(0))
mov vpm, ra15
mov vw_setup, vdw_setup_1(0)
mov vw_setup, vdw_setup_0(1, 16, dma_h32(0,0))
mov vw_addr, ra11
mov -, vw_wait
.ifset PAIR_Q4
    mov vw_setup, vpm_setup(0, 1, h32(0))
    mov vpm, ra17
    mov vw_setup, vdw_setup_1(0)
    mov vw_setup, vdw_setup_0(1, 16, dma_h32(0,0))
    add vw_addr, ra11, rb11
    mov -, vw_wait
    .ifset QUAD_Q4
        add r3, ra11, rb11
        add r3, r3, rb11
        mov vw_setup, vpm_setup(0, 1, h32(0))
        mov vpm, rb15
        mov vw_setup, vdw_setup_1(0)
        mov vw_setup, vdw_setup_0(1, 16, dma_h32(0,0))
        mov vw_addr, r3
        mov -, vw_wait
        mov vw_setup, vpm_setup(0, 1, h32(0))
        mov vpm, rb16
        mov vw_setup, vdw_setup_1(0)
        mov vw_setup, vdw_setup_0(1, 16, dma_h32(0,0))
        add vw_addr, r3, rb11
        mov -, vw_wait
    .endif
.endif
mov mutex_rel, 0
sub.setf ra12, ra12, 1
brr.anynz -, :batch
add ra10, ra10, rb2
add ra11, ra11, rb3
nop

sub.setf ra0, ra0, 1
brr.anynz -, :bundle
add ra1, ra1, rb6
add ra2, ra2, rb4
add ra3, ra3, rb5

thrend
nop
nop
