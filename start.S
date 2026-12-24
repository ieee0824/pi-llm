.section .text.boot,"ax"
.global _start
_start:
#ifdef SARA_DEV
    b dev_start
    .ascii "PILLMDEV"
    @ The linker inserts the Rust model length and CRC here.
    .section .text.dev_start,"ax"
dev_start:
#ifdef QWEN
    b 1f
    .ascii "QW41"
1:
#endif
#ifdef SARA_PREPACK
    @ Preserve the v1 header and convey the optional layout ABI. Only a
    @ source kernel running with the same ABI may pass a packed buffer.
    b 1f
#ifdef SARA_SCALE_BITS
    .ascii "P4V3"
#elif defined(SARA_DIRECT)
    .ascii "P4V2"
#else
    .ascii "P4V1"
#endif
1:
#endif
    mov r4, r0
    mov r5, r1
    mov r6, r2
    mov r7, r3
#endif
    cpsid if
#ifdef SARASHINA
    ldr sp, =__model_start
#elif defined(HUNDRED)
    ldr sp, =0x08000000
#else
    ldr sp, =0x8000
#endif
    @ Enable VFPv2 access and execution.
    mrc p15, 0, r0, c1, c0, 2
    orr r0, r0, #0xf00000
    mcr p15, 0, r0, c1, c0, 2
    mov r0, #0
    mcr p15, 0, r0, c7, c5, 4
    mov r1, #0x40000000
    vmsr fpexc, r1
    @ VFPv2 run-fast mode, no software handler for subnormal values.
    mov r1, #0x03000000
    vmsr fpscr, r1
    ldr r1, =__bss_start
    ldr r2, =__bss_end
1:  cmp r1, r2
    strlo r0, [r1], #4
    blo 1b
#ifdef SARA_DEV
    mov r0, r4
    mov r1, r5
    mov r2, r6
    mov r3, r7
    bl hal_dev_entry
#endif
    bl generate
2:  b 2b

#ifdef SARA_DEV
    @ r0: image bytes, r1: verified CRC. The last 8 MiB of mapped RAM
    @ hold the incoming kernel. Never copy over the running instructions.
    .global dev_jump
dev_jump:
    cpsid if
    mov r4, r0
    mov r5, r1
#ifdef SARA_PREPACK
    mov r6, r2                 @ 1 only for a verified packed-to-packed jump
#endif
    bl cache_off
    adr r0, copy_start
    adr r1, copy_end
    mov r2, #0x4000
3:  ldr r3, [r0], #4
    str r3, [r2], #4
    cmp r0, r1
    blo 3b
    mov r0, #0
    mcr p15,0,r0,c7,c10,4
    mcr p15,0,r0,c7,c5,0
    mcr p15,0,r0,c7,c5,6
    mcr p15,0,r0,c7,c5,4
    mov pc, #0x4000
copy_start:
    mov r0, #0x17800000
    mov r1, #0x8000
4:  ldr r2, [r0], #4
    str r2, [r1], #4
    subs r4, r4, #4
    bhi 4b
    mov r0, #0
    mcr p15,0,r0,c7,c10,4
    mcr p15,0,r0,c7,c5,0
    mcr p15,0,r0,c7,c5,6
    mcr p15,0,r0,c7,c5,4
    ldr r0, warm_magic
#ifdef SARA_PREPACK
    add r0, r0, r6
#endif
    mvn r1, r0
    mov r2, r5
    mvn r3, r2
    mov pc, #0x8000
warm_magic:
    .word 0x504c4431
copy_end:
#endif

#ifndef SARASHINA
#ifdef WM4
    @ Keep code, device descriptors and mailbox data ahead of model bytes.
.section .wm4_bank,"a"
#elif PIXEL_QPU
.section .data
#else
.section .rodata
#endif
.balign 4
#ifdef WM4
.global wm4_start, wm4_end
wm4_start:
.incbin WM4_FILE
wm4_end:
#ifdef WM4_COMPARE
.global wm4_q4, wm4_q4_end, wm4_ffn, wm4_ffn_end, wm4_w50, wm4_w50_end
wm4_q4:
.incbin "build/hundred-compression/Q4.wm4"
wm4_q4_end:
wm4_ffn:
.incbin "build/hundred-compression/W50.ffn"
wm4_ffn_end:
wm4_w50:
.incbin "build/hundred-compression/W50-fm.wm4"
wm4_w50_end:
#endif
#else
.global weights
weights:
#ifdef PIXEL_A
.incbin "build/prepare/pixel-a/weights.bin"
#elif defined(KIN)
    @ FP32 arrays compiled into kin.c
#elif defined(MERGED)
.incbin "ja/merged/weights.bin"
#elif defined(HUNDRED)
.incbin "ja/hundred/weights.bin"
#elif defined(TEN)
.incbin "ja/ten/weights.bin"
#elif defined(WHITEMATTER)
.incbin "ja/wm/weights.bin"
#elif defined(JAPANESE)
.incbin "ja/weights.bin"
#else
.incbin "build/stories260K.bin", 28
#endif
#endif
#endif
