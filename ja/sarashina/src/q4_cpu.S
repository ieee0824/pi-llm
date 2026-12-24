.syntax unified
.arm
.text

@ Same q4x16 word as the QPU: columns 0..3 in the low nibbles,
@ columns 4..7 in the high nibbles. The next word of this row is 64 B later.
@ r0=first word of row group, r1=fixed inputs, r2=number of inputs.

@ Four inputs per load. On the Pi the LDM version wins. The QEMU
@ build uses two aligned doublewords. Both consume exactly 16 bytes.
.macro q4_load
.if q4_double
    ldrd r4,r5,[r1],#8
    ldrd r6,r7,[r1],#8
.else
    ldmia r1!,{r4-r7}
.endif
.endm

.balign 128
.global sara_q4_one
.type sara_q4_one,%function
sara_q4_one:
    push {r4-r11,lr}
    mov r10,#0
    mov r11,#0
    mov r3,#15
1:
    ldr r8,[r0],#64
    q4_load
    and r9,r3,r8
    smlal r10,r11,r4,r9
    and r9,r3,r8,lsr #8
    smlal r10,r11,r5,r9
    and r9,r3,r8,lsr #16
    smlal r10,r11,r6,r9
    and r9,r3,r8,lsr #24
    smlal r10,r11,r7,r9
    q4_load
    and r9,r3,r8,lsr #4
    smlal r10,r11,r4,r9
    and r9,r3,r8,lsr #12
    smlal r10,r11,r5,r9
    and r9,r3,r8,lsr #20
    smlal r10,r11,r6,r9
    mov r9,r8,lsr #28
    smlal r10,r11,r7,r9
    subs r2,r2,#8
    bne 1b
    mov r0,r10
    mov r1,r11
    pop {r4-r11,pc}
.size sara_q4_one,.-sara_q4_one

@ Interleaved inputs, r3 points to [i64; 2]. Retain two independent
@ sums so the second query can use each nibble before it is discarded.
.balign 256
.global sara_q4_two
.type sara_q4_two,%function
sara_q4_two:
    push {r3-r11,lr}
    mov r10,#0
    mov r11,#0
    mov r12,#0
    mov lr,#0
    mov r3,#15
1:
    ldr r8,[r0],#64
    q4_load
    and r9,r3,r8
    smlal r10,r11,r4,r9
    smlal r12,lr,r5,r9
    and r9,r3,r8,lsr #8
    smlal r10,r11,r6,r9
    smlal r12,lr,r7,r9
    q4_load
    and r9,r3,r8,lsr #16
    smlal r10,r11,r4,r9
    smlal r12,lr,r5,r9
    and r9,r3,r8,lsr #24
    smlal r10,r11,r6,r9
    smlal r12,lr,r7,r9
    q4_load
    and r9,r3,r8,lsr #4
    smlal r10,r11,r4,r9
    smlal r12,lr,r5,r9
    and r9,r3,r8,lsr #12
    smlal r10,r11,r6,r9
    smlal r12,lr,r7,r9
    q4_load
    and r9,r3,r8,lsr #20
    smlal r10,r11,r4,r9
    smlal r12,lr,r5,r9
    and r9,r3,r8,lsr #28
    smlal r10,r11,r6,r9
    smlal r12,lr,r7,r9
    subs r2,r2,#8
    bne 1b
    ldr r3,[sp]
    stmia r3,{r10-r12,lr}
    pop {r3-r11,pc}
.size sara_q4_two,.-sara_q4_two

.purgem q4_load
