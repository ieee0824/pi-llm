.section .text.boot,"ax"
.global _start
_start:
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
    bl generate
2:  b 2b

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
