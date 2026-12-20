@ ARMv6 DSP: two adjacent INT8 matrix rows per pass. Each SMLAD consumes
@ two independent signed products. Keep partial sums and operands in registers.
.text
.balign 32
.global dual_dot
.type dual_dot,%function
dual_dot:
    push {r4-r11,lr}
    add r3,r0,r2
    mov r4,#0
    mov r5,#0
1:
    .rept 4
    ldr r6,[r0],#4
    ldr r7,[r3],#4
    ldmia r1!,{r8,r9}
    sxtb16 r10,r6
    sxtb16 r11,r7
    sxtb16 r6,r6,ror #8
    smlad r4,r10,r8,r4
    sxtb16 r7,r7,ror #8
    smlad r5,r11,r8,r5
    smlad r4,r6,r9,r4
    smlad r5,r7,r9,r5
    .endr
    subs r2,r2,#16
    bne 1b
    mov r0,r4
    mov r1,r5
    pop {r4-r11,pc}
.size dual_dot,.-dual_dot
