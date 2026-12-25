// r0 = &y[768], r1 = first scaled product. For each bundle:
// [48 groups][2 positions][16 lanes]. Keep the original left fold.
// One pass per position avoids interleaving the two rounding chains.
.section .text.qw_merge_spill,"ax",%progbits
.arm
.fpu vfp
.balign 32
.global qw_merge_spill
.type qw_merge_spill,%function
qw_merge_spill:
    push {r4-r7}
    vpush {d8-d15}
    vmrs r4,fpscr
    orr r5,r4,#0xc00000
    vmsr fpscr,r5
    mov r5,#8
1:
    mov r6,r0
    mov r7,r1
    mov r12,#2
2:
    vldmia r6,{s0-s15}
    mov r2,#48
    mov r3,r7
3:
    vldmia r3,{s16-s31}
    add r3,r3,#128
    vadd.f32 s0,s0,s16
    vadd.f32 s1,s1,s17
    vadd.f32 s2,s2,s18
    vadd.f32 s3,s3,s19
    vadd.f32 s4,s4,s20
    vadd.f32 s5,s5,s21
    vadd.f32 s6,s6,s22
    vadd.f32 s7,s7,s23
    vadd.f32 s8,s8,s24
    vadd.f32 s9,s9,s25
    vadd.f32 s10,s10,s26
    vadd.f32 s11,s11,s27
    vadd.f32 s12,s12,s28
    vadd.f32 s13,s13,s29
    vadd.f32 s14,s14,s30
    vadd.f32 s15,s15,s31
    subs r2,r2,#1
    bne 3b
    vstmia r6,{s0-s15}
    add r6,r6,#3584
    add r7,r7,#64
    subs r12,r12,#1
    bne 2b
    add r0,r0,#64
    add r1,r1,#6144
    subs r5,r5,#1
    bne 1b
    vmsr fpscr,r4
    vpop {d8-d15}
    pop {r4-r7}
    bx lr
.size qw_merge_spill,.-qw_merge_spill
