@ Input: r0 = two disjoint 896-word rows from Attention, even values
@ followed by odd values in each 32-word block. Output: r1 = 896 pairs.
@ Return 0 or a non-zero remaining element count for a non-finite value.
.syntax unified
.arm
.text
.balign 32
.global qw_bridge_o
.type qw_bridge_o, %function
qw_bridge_o:
    push {{r4-r11,lr}}
    add r2,r0,#3584
    mov r3,#0xff000000
    mov lr,#896
1:
    .if {hint}
    cmp lr,#64
    bls 3f
    pld [r0,#256]
    pld [r2,#256]
    pld [r0,#320]
    pld [r2,#320]
3:
    .endif
    .rept 8
    ldmia r0!,{{r4,r8}}
    ldmia r2!,{{r5,r9}}
    add r12,r0,#56
    ldmia r12,{{r6,r10}}
    add r12,r2,#56
    ldmia r12,{{r7,r11}}
    cmp r3,r4,lsl #1
    cmphi r3,r5,lsl #1
    cmphi r3,r6,lsl #1
    cmphi r3,r7,lsl #1
    cmphi r3,r8,lsl #1
    cmphi r3,r9,lsl #1
    cmphi r3,r10,lsl #1
    cmphi r3,r11,lsl #1
    bls 2f
    stmia r1!,{{r4-r11}}
    .endr
    add r0,r0,#64
    add r2,r2,#64
    subs lr,lr,#32
    bne 1b
2:
    mov r0,lr
    pop {{r4-r11,pc}}
    .size qw_bridge_o,.-qw_bridge_o
