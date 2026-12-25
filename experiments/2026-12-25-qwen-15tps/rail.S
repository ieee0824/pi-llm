// Prototype input stream for gemv4qwenrail3, tested on QEMU only.
// r0 -> 69 words per group, r1 -> 3 consecutive FP32 rows of r2 columns.
// Positive multiple of 32, call site verifies both buffer lengths.
.text
.arm
.fpu vfp
.balign 32
.global qw_rail_pack
.type qw_rail_pack,%function
qw_rail_pack:
    push {r4-r11,r12,lr}
    vpush {d8-d15}
    vmrs r11,fpscr
    orr r4,r11,#0x70000
    vmsr fpscr,r4
    add r3,r1,r2,lsl #3
    add r2,r1,r2,lsl #2
    mov lr,r2
    ldr r4,=0x457ec000
    vmov s0,r4
    ldr r4,=0x4b400000
    vmov s1,r4
    add r4,r4,#128
    vmov s2,r4
    ldr r8,=0xb540

.macro rail_scale ptr,inv,off
    vldmia \ptr!,{s8-s15}
    vabs.f32 s8,s8
    .rept 3
        vldmia \ptr!,{s16-s23}
        vabs.f32 s16,s16
        vadd.f32 s8,s8,s16
    .endr
    sub \ptr,\ptr,#128
    vadd.f32 s16,s8,s12
    vadd.f32 s8,s16,s18
    vadd.f32 s3,s8,s9
    vmov r4,s3
    cmp r4,#0x7f000000
    bhs 8f
    cmp r4,#0
    beq 4f
    vdiv.f32 \inv,s0,s3
    vdiv.f32 s7,s3,s0
    vmov r4,\inv
    cmp r4,#0x7f000000
    bhs 8f
    b 5f
4:
    vmov \inv,r4
    vmov s7,r4
5:
    vstr s7,[r0,#\off]
.endm

.macro rail_word a,b,c
    vmov r4,\a
    vmov r5,\b
    vmov r6,\c
    and r7,r5,#63
    rsb r7,r7,r8
    add r5,r7,r5,lsr #6
    add r4,r4,r5,lsl #16
    add r5,r6,r7,lsl #16
    sub r9,r9,r4,lsl #3
    sub r10,r10,r5,lsl #3
    stmia r0!,{r4,r5}
.endm
1:
    rail_scale r1,s4,264
    rail_scale r2,s5,268
    rail_scale r3,s6,272
    mov r9,#0x8000
    mov r10,#0x8000
    mov r12,#4
2:
    vldmia r1!,{s8-s15}
    vldmia r2!,{s16-s23}
    vldmia r3!,{s24-s31}
    vmul.f32 s8,s8,s4
    vmul.f32 s16,s16,s5
    vmul.f32 s24,s24,s6
    vadd.f32 s8,s8,s1
    vadd.f32 s16,s16,s2
    vadd.f32 s24,s24,s1
    rail_word s8,s16,s24
    rail_word s9,s17,s25
    rail_word s10,s18,s26
    rail_word s11,s19,s27
    rail_word s12,s20,s28
    rail_word s13,s21,s29
    rail_word s14,s22,s30
    rail_word s15,s23,s31
    subs r12,r12,#1
    bne 2b
    stmia r0!,{r9,r10}
    add r0,r0,#12
    cmp r1,lr
    blo 1b
    mov r0,#0
    b 9f
8:
    mov r0,#1
9:
    vmsr fpscr,r11
    vpop {d8-d15}
    pop {r4-r11,r12,pc}
.ltorg
.size qw_rail_pack,.-qw_rail_pack
.purgem rail_scale
.purgem rail_word
