// FFN activation stream. r0: dst, r1: src, r2: k (896 or 4864),
// r3: n (1 or 2). Both widths have an even number of Q4 groups.
// The row must remain in left-to-right order under round-to-zero.
// Interleave two independent sums, never partial sums of one group.
.section .text.qw_pack_row,"ax",%progbits
.arm
.fpu vfp
.balign 32
.global qw_pack_row
.type qw_pack_row,%function
qw_pack_row:
    push {r4,r5}
    vpush {d8-d11}
    vmrs r4,fpscr
    orr r5,r4,#0xc00000
    vmsr fpscr,r5
    mov r5,#0x3d800000
    vmov s0,r5
    mov r5,#0x41000000
    vmov s1,r5
    cmp r3,#1
    beq 2f

.macro row_head, a, b
    .if .Lrow_idx == 0
        vmov.f32 s2,\a
        vmov.f32 s3,\b
    .else
        vadd.f32 s2,s2,\a
        vadd.f32 s3,s3,\b
    .endif
    .set .Lrow_idx, .Lrow_idx + 1
.endm

.macro pair_acc, a, b, high
    vadd.f32 s2,s2,\a
    vadd.f32 s3,s3,\b
    .if \high
        vmul.f32 \a,\a,s0
        vmul.f32 \b,\b,s0
    .endif
.endm

    // One group from each position. The destination alternates x,y.
    add r3,r1,r2,lsl #2
1:
    .set .Lrow_idx, 0
    .rept 4
        vldr s8,[r1]
        vldr s9,[r3]
        vldr s10,[r1,#4]
        vldr s11,[r3,#4]
        vldr s12,[r1,#8]
        vldr s13,[r3,#8]
        vldr s14,[r1,#12]
        vldr s15,[r3,#12]
        row_head s8,s9
        pair_acc s10,s11,0
        vldr s16,[r1,#16]
        vldr s17,[r3,#16]
        pair_acc s12,s13,0
        vldr s18,[r1,#20]
        vldr s19,[r3,#20]
        pair_acc s14,s15,0
        vldr s20,[r1,#24]
        vldr s21,[r3,#24]
        vldr s22,[r1,#28]
        vldr s23,[r3,#28]
        pair_acc s16,s17,1
        pair_acc s18,s19,1
        pair_acc s20,s21,1
        add r1,r1,#32
        add r3,r3,#32
        pair_acc s22,s23,1
        vstmia r0!,{s8-s23}
    .endr
    vmul.f32 s2,s2,s1
    vmul.f32 s3,s3,s1
    subs r2,r2,#32
    vstmia r0!,{s2-s3}
    bne 1b
    b 4f

    // Two adjacent 32-column groups of one position. Leave room for
    // each correction before moving on to the next pair of groups.
2:
    add r3,r1,#128
    add r5,r0,#132
3:
    .set .Lrow_idx, 0
    .rept 4
        vldmia r1!,{s8-s15}
        vldmia r3!,{s16-s23}
        row_head s8,s16
        pair_acc s9,s17,0
        pair_acc s10,s18,0
        pair_acc s11,s19,0
        pair_acc s12,s20,1
        pair_acc s13,s21,1
        pair_acc s14,s22,1
        pair_acc s15,s23,1
        vstmia r0!,{s8-s15}
        vstmia r5!,{s16-s23}
    .endr
    vmul.f32 s2,s2,s1
    vmul.f32 s3,s3,s1
    add r1,r1,#128
    add r3,r3,#128
    subs r2,r2,#64
    vstr s2,[r0]
    vstr s3,[r5]
    add r0,r0,#136
    add r5,r5,#136
    bne 3b
4:
    vmsr fpscr,r4
    vpop {d8-d11}
    pop {r4,r5}
    bx lr
.purgem row_head
.purgem pair_acc
.size qw_pack_row,.-qw_pack_row
