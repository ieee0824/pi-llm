@ ARM1176 rANS inner loop. Input x in [2^23,2^31), 12-bit table.
@ r0 state, r1 source, r2 codes, r3 table, [sp] count (positive multiple of 4).
@ r0/r1 return state/next source pointer as an AAPCS little-endian u64.
@ The caller reserves at least 2*count readable bytes and checks final state.
.text
.arm
.balign 32
.global sara_decode4
.type sara_decode4,%function
sara_decode4:
    push {r4-r10,lr}
    ldr r4, [sp,#32]
    mov r5,#255
    orr r5,r5,#3840
    mov r6,#1
1:
.rept 4
    and r7,r0,r5
    ldr r7,[r3,r7,lsl #2]
    lsr r8,r0,#12
    add r9,r6,r7,lsr #20
    and r10,r5,r7,lsr #8
    mla r0,r8,r9,r10
    strb r7,[r2],#1
    @ r0 >= 2^11: at most two renormalization bytes are ever needed.
    cmp r0,#32768
    ldrblo r8,[r1],#1
    orrlo r0,r8,r0,lsl #8
    cmp r0,#8388608
    ldrblo r8,[r1],#1
    orrlo r0,r8,r0,lsl #8
.endr
    subs r4,r4,#4
    bne 1b
    pop {r4-r10,pc}
.size sara_decode4,.-sara_decode4

@ Aligned SFM2 code bytes, signed fixed point x, count divisible by 8.
@ Two independent partial sums, combined exactly before conversion to FP32.
.balign 32
.global sara_dot8
.type sara_dot8,%function
sara_dot8:
    push {r4-r11,lr}
    add r12,r0,r2
    mov r2,#0
    mov r3,#0
    mov r4,#0
    mov r5,#0
2:
.rept 2
    ldr r10,[r0],#4
    ldmia r1!,{r6-r9}
    uxtb r11,r10
    uxtb lr,r10,ror #8
    sub r11,r11,#8
    sub lr,lr,#8
    smlal r2,r3,r6,r11
    uxtb r11,r10,ror #16
    smlal r4,r5,r7,lr
    sub lr,r11,#8
    mov r10,r10,lsr #24
    smlal r2,r3,r8,lr
    sub r10,r10,#8
    smlal r4,r5,r9,r10
.endr
    cmp r0,r12
    bne 2b
    adds r0,r2,r4
    adc r1,r3,r5
    pop {r4-r11,pc}
.size sara_dot8,.-sara_dot8
