@ ARM1176 rANS inner loop. Input x in [2^23,2^31), 12-bit table.
@ r0 state, r1 source, r2 codes, r3 table, [sp] count (positive multiple of 4).
@ r0/r1 return state/next source pointer as an AAPCS little-endian u64.
@ The caller reserves at least 2*count readable bytes and checks final state.
.text
.arm
#ifdef SARA_CRC_ARM
@ Running (uncomplemented) CRC, word-aligned input, word count, four
@ tables. Rust keeps 128 B after the last complete 32 B line for PLD.
@ Count is a positive multiple of 8. No loads past a line in either loop.
.balign 32
.global sara_crc_lines
.type sara_crc_lines,%function
sara_crc_lines:
    push {r4-r11}
    add r2,r1,r2,lsl #2
    add r4,r3,#1024
    add r5,r3,#2048
    add r6,r3,#3072
    mov r7,#1020
.balign 32
1:
    pld [r1,#128]
#if SARA_CRC_ARM == 2
    ldr r12,[r1],#4
    .set crc_left,8
#endif
.rept 8
#if SARA_CRC_ARM == 2
    eor r0,r0,r12
    and r8,r7,r0,lsl #2
    and r9,r7,r0,lsr #6
    ldr r8,[r6,r8]
    and r10,r7,r0,lsr #14
    ldr r9,[r5,r9]
    and r11,r7,r0,lsr #22
    ldr r10,[r4,r10]
    eor r8,r8,r9
    ldr r11,[r3,r11]
    .set crc_left,crc_left-1
    .if crc_left
    ldr r12,[r1],#4
    .endif
    eor r8,r8,r10
    eor r0,r8,r11
#else
    ldr r12,[r1],#4
    eor r0,r0,r12
    and r8,r7,r0,lsl #2
    and r9,r7,r0,lsr #6
    and r10,r7,r0,lsr #14
    and r11,r7,r0,lsr #22
    ldr r8,[r6,r8]
    ldr r9,[r5,r9]
    ldr r10,[r4,r10]
    ldr r11,[r3,r11]
    eor r8,r8,r9
    eor r10,r10,r11
    eor r0,r8,r10
#endif
.endr
    cmp r1,r2
    bne 1b
    pop {r4-r11}
    bx lr
.size sara_crc_lines,.-sara_crc_lines
#endif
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

#if defined(SARA_RANS_PROBE) || defined(SARA_EAGER)
@ Compare the existing two conditional appends to a rare branch. Unlike
@ the original, take the first byte whenever x < 2^23, and test again only
@ for the rare case. For the eager variant read the byte between dependent
@ instructions and advance the pointer only if the byte is consumed.
.macro step eager
    and r7,r0,r5
    ldr r7,[r3,r7,lsl #2]
    lsr r8,r0,#12
    .if \eager
        ldrb r12,[r1]
    .endif
    add r9,r6,r7,lsr #20
    and r10,r5,r7,lsr #8
    mla r0,r8,r9,r10
    strb r7,[r2],#1
    cmp r0,#8388608
    .if \eager
        addlo r1,r1,#1
        orrlo r0,r12,r0,lsl #8
    .else
        ldrblo r8,[r1],#1
        orrlo r0,r8,r0,lsl #8
    .endif
    cmp r0,#8388608
    blo .Lsecond\@
.Lafter\@:
    .pushsection .text.sara_rare,"ax",%progbits
.Lsecond\@:
    ldrb r8,[r1],#1
    orr r0,r8,r0,lsl #8
    b .Lafter\@
    .popsection
.endm

.macro serial name,eager
    .balign 32
    .global \name
    .type \name,%function
\name:
    push {r4-r10,lr}
    ldr r4,[sp,#32]
    mov r5,#255
    orr r5,r5,#3840
    mov r6,#1
1:
    .rept 4
        step \eager
    .endr
    subs r4,r4,#4
    bne 1b
    pop {r4-r10,pc}
    .size \name,.-\name
.endm
#ifdef SARA_RANS_PROBE
serial sara_decode_rare,0
#endif
serial sara_decode_eager,1
#endif

#ifdef SARA_DUAL_RANS
@ Decode equal portions of the two halves of an existing rANS stream.
@ r0 on entry points to [xA, srcA, dstA, xB, srcB, dstB]. Two bytes
@ per output are reserved by the caller in both input ranges.
.balign 32
.global sara_decode_pair
.type sara_decode_pair,%function
sara_decode_pair:
    push {r4-r11,lr}
    push {r0}
    mov lr,r2
    mov r6,r1
    mov r12,r0
    ldmia r12,{r0-r5}
    mov r7,#255
    orr r7,r7,#3840
    mov r11,#1
1:
    and r8,r7,r0
    and r9,r7,r3
    ldr r8,[r6,r8,lsl #2]
    ldr r9,[r6,r9,lsl #2]
    mov r0,r0,lsr #12
    mov r3,r3,lsr #12
    add r10,r11,r8,lsr #20
    and r12,r7,r8,lsr #8
    mla r0,r10,r0,r12
    add r10,r11,r9,lsr #20
    and r12,r7,r9,lsr #8
    mla r3,r10,r3,r12
    strb r8,[r2],#1
    strb r9,[r5],#1
    ldrb r8,[r1]
    ldrb r9,[r4]
    cmp r0,#8388608
    addlo r1,r1,#1
    orrlo r0,r8,r0,lsl #8
    cmp r3,#8388608
    addlo r4,r4,#1
    orrlo r3,r9,r3,lsl #8
    cmp r0,#8388608
    cmphs r3,#8388608
    blo 3f
2:
    subs lr,lr,#1
    bne 1b
    pop {r12}
    stmia r12,{r0-r5}
    pop {r4-r11,pc}
3:
    cmp r0,#8388608
    ldrblo r8,[r1],#1
    orrlo r0,r8,r0,lsl #8
    cmp r3,#8388608
    ldrblo r9,[r4],#1
    orrlo r3,r9,r3,lsl #8
    b 2b
.size sara_decode_pair,.-sara_decode_pair
#endif

#ifdef SARA_PREPACK
@ P4V1 packs four low nibbles and the next four into the corresponding
@ high nibbles in a word. No byte in the SFM2 logical tile can exceed 15.
@ Both functions accept r0=src, r1=dst, r2=positive packed length / bytes,
@ multiple of 32. Rust checks both slice lengths and word alignment.
.text
.arm
.balign 32
.global sara_pack4
.type sara_pack4,%function
sara_pack4:
    push {r4-r11,r12,lr}
    mov r3,#0
1:
.rept 2
    ldmia r0!,{r4-r11}
    orr r3,r3,r4
    orr r3,r3,r5
    orr r3,r3,r6
    orr r3,r3,r7
    orr r3,r3,r8
    orr r3,r3,r9
    orr r3,r3,r10
    orr r3,r3,r11
    orr r4,r4,r5,lsl #4
    orr r6,r6,r7,lsl #4
    orr r8,r8,r9,lsl #4
    orr r10,r10,r11,lsl #4
    stmia r1!,{r4,r6,r8,r10}
.endr
    subs r2,r2,#32
    bne 1b
    ldr r0,=0xf0f0f0f0
    and r0,r3,r0
    pop {r4-r11,r12,pc}
.size sara_pack4,.-sara_pack4
.ltorg

#ifdef SARA_PACK_LANES
@ P4V2/P4V3. r0 points to the first of 4 or 2 K-byte input rows,
@ r1 to the matching lanes of one of K/8 output vectors (stride 64).
@ Each iteration consumes 32 source bytes without loading past a row.
@ Check all high nibbles before returning; a failed tile cannot be used.
.balign 32
.global sara_pack_lanes
.type sara_pack_lanes,%function
sara_pack_lanes:
    push {r4-r11,r12,lr}
    add lr,r0,r2
    mov r3,#0
1:
#ifdef SARA_PACK_TWO
    ldmia r0!,{r4-r7}
    add r12,r0,r2
    ldmdb r12,{r8-r11}
#else
    ldmia r0!,{r4,r5}
    add r12,r0,r2
    ldmdb r12,{r6,r7}
    add r12,r12,r2
    ldmdb r12,{r8,r9}
    add r12,r12,r2
    ldmdb r12,{r10,r11}
#endif
    orr r3,r3,r4
    orr r3,r3,r5
    orr r3,r3,r6
    orr r3,r3,r7
    orr r3,r3,r8
    orr r3,r3,r9
    orr r3,r3,r10
    orr r3,r3,r11
    orr r4,r4,r5,lsl #4
    orr r6,r6,r7,lsl #4
    orr r8,r8,r9,lsl #4
    orr r10,r10,r11,lsl #4
#ifdef SARA_PACK_TWO
    stmia r1,{r4,r8}
    add r1,r1,#64
    stmia r1,{r6,r10}
#else
    stmia r1,{r4,r6,r8,r10}
#endif
    add r1,r1,#64
    cmp r0,lr
    bne 1b
    ldr r0,=0xf0f0f0f0
    and r0,r3,r0
    pop {r4-r11,r12,pc}
.size sara_pack_lanes,.-sara_pack_lanes
.ltorg
#endif

.balign 32
.global sara_unpack4
.type sara_unpack4,%function
sara_unpack4:
    push {r4-r11,r12,lr}
    ldr r3,=0x0f0f0f0f
1:
.rept 2
    ldmia r0!,{r4,r6,r8,r10}
    and r5,r3,r4,lsr #4
    and r7,r3,r6,lsr #4
    and r9,r3,r8,lsr #4
    and r11,r3,r10,lsr #4
    and r4,r4,r3
    and r6,r6,r3
    and r8,r8,r3
    and r10,r10,r3
    stmia r1!,{r4-r11}
.endr
    subs r2,r2,#32
    bne 1b
    pop {r4-r11,r12,pc}
.size sara_unpack4,.-sara_unpack4
.ltorg

#ifdef SARA_COLLECT_WORDS
@ r0=dst, r1=src, r2=positive element count divisible by eight.
@ abs(bits)<<1 places the IEEE exponent in bits 31..24. HI stays
@ true for the entire group only if all exponents are below 255.
@ The board's VFPv2 uses FZ. Match the old (+0 + value) operation
@ for both signs of zero and every subnormal, even negative ones.
.balign 32
.global sara_collect
.type sara_collect,%function
sara_collect:
    push {r4-r11,r12,lr}
    mov r3,#0xff000000
    mov r12,#0x01000000
1:
    ldmia r1!,{r4-r11}
    cmp r3,r4,lsl #1
    cmphi r3,r5,lsl #1
    cmphi r3,r6,lsl #1
    cmphi r3,r7,lsl #1
    cmphi r3,r8,lsl #1
    cmphi r3,r9,lsl #1
    cmphi r3,r10,lsl #1
    cmphi r3,r11,lsl #1
    bls 2f
.irp reg,r4,r5,r6,r7,r8,r9,r10,r11
    cmp r12,\reg,lsl #1
    movhi \reg,#0
.endr
    stmia r0!,{r4-r11}
    subs r2,r2,#8
    bne 1b
    mov r0,#0
    pop {r4-r11,r12,pc}
2:
    mov r0,#1
    pop {r4-r11,r12,pc}
.size sara_collect,.-sara_collect
#endif

#ifdef SARA_SCALE_WORDS
@ r0=lo, r1=hi=lo+n, r2=output, r3=LUT. n is a positive multiple
@ of 32. Both byte planes have the same length. Each word pair contains
@ the low and high bytes of four consecutive BF16 values.
.balign 32
.global sara_scale_words
.type sara_scale_words,%function
sara_scale_words:
    push {r4-r11,r12,lr}
    mov lr,r1
1:
#ifdef SARA_SCALE_PLD
    sub r11,lr,r0
    cmp r11,#64
    bls 2f
    pld [r0,#64]
    pld [r1,#64]
2:
#endif
.rept 8
    ldr r4,[r0],#4
    ldr r5,[r1],#4
    uxtb16 r6,r4
    uxtb16 r7,r5
    uxtb16 r8,r4,ror #8
    uxtb16 r9,r5,ror #8
    orr r6,r6,r7,lsl #8
    orr r8,r8,r9,lsl #8
    uxth r4,r6
    uxth r5,r8
    mov r6,r6,lsr #16
    mov r7,r8,lsr #16
    ldr r8,[r3,r4,lsl #2]
    ldr r9,[r3,r5,lsl #2]
    ldr r10,[r3,r6,lsl #2]
    ldr r11,[r3,r7,lsl #2]
    stmia r2!,{r8-r11}
.endr
    cmp r0,lr
    bne 1b
    pop {r4-r11,r12,pc}
.size sara_scale_words,.-sara_scale_words
#endif

#ifdef SARA_UNPACK4
@ Transpose four adjacent lanes of a 16-row P4V2/P4V3 group while
@ unpacking them. r0=first lane, r1=row 0, r2=K bytes, r3=row pitch.
@ Each column consumes four adjacent words and produces four doublewords.
@ r1 is advanced eight bytes before addressing the remaining three rows.
.balign 32
.global sara_unpack_lanes
.type sara_unpack_lanes,%function
sara_unpack_lanes:
    push {r4-r11,r12,lr}
    add lr,r1,r2
    ldr r12,=0x0f0f0f0f
1:
#ifdef SARA_UNPACK_PLD
    @ Bound the hint to this group, including the last group of the bank.
    sub r2,lr,r1
    cmp r2,#16
    bls 2f
    pld [r0,#128]
2:
#endif
    ldmia r0,{r4,r6,r8,r10}
    add r0,r0,#64
    and r5,r12,r4,lsr #4
    and r7,r12,r6,lsr #4
    and r9,r12,r8,lsr #4
    and r11,r12,r10,lsr #4
    and r4,r4,r12
    and r6,r6,r12
    and r8,r8,r12
    and r10,r10,r12
    stmia r1!,{r4,r5}
    add r2,r1,r3
    stmdb r2,{r6,r7}
    add r2,r2,r3
    stmdb r2,{r8,r9}
    add r2,r2,r3
    stmdb r2,{r10,r11}
    cmp r1,lr
    bne 1b
    pop {r4-r11,r12,pc}
.size sara_unpack_lanes,.-sara_unpack_lanes
.ltorg
#endif
#endif
