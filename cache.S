@ ARM1176JZF-S, ARMv6 short descriptors. No interrupts, no DMA.
@ Map RAM used by the image and stack, then the BCM2835 peripheral window.
.section .bss
.balign 16384
table:
#if defined(SARA_PREPACK) || defined(QWEN_FACTORS)
    @ The HAL writes at most 60 XN descriptors after it has checked
    @ the actual ARM allocation returned by VideoCore.
    .global sara_upper_descriptors
    .set sara_upper_descriptors,table + (384 * 4)
#endif
    .space 16384
.text
.balign 32
.global cache_on
cache_on:
    ldr r0, =table
    ldr r1, =0x140e           @ section, privileged RW, TEX=001 C=B=1 (WBWA)
    mov r2, #0
1:  str r1, [r0, r2, lsl #2]
    add r1, r1, #0x100000
    add r2, r2, #1
#ifdef SARA_KV_EVAL
    @ QEMU only: allow the 120 MiB BF16 reference above the model.
    cmp r2, #432
#elif defined(SARASHINA)
    cmp r2, #384
#elif defined(HUNDRED)
    cmp r2, #128
#elif PIXEL_W2
    cmp r2, #32
#elif defined(TEN)
    cmp r2, #16
#else
    cmp r2, #4
#endif
    blo 1b
    ldr r1, =0x20000416       @ XN, device memory; USB, timer, GPIO, UART
    mov r2, #0x200
2:  str r1, [r0, r2, lsl #2]
    add r1, r1, #0x100000
    add r2, r2, #1
    cmp r2, #0x210
    blo 2b
    mov r2, #0
    mcr p15,0,r2,c7,c10,4     @ drain writes
    mcr p15,0,r2,c7,c6,0      @ invalidate D
    mcr p15,0,r2,c7,c5,0      @ invalidate I
    mcr p15,0,r2,c7,c5,6      @ invalidate branch targets
    mcr p15,0,r2,c2,c0,2      @ TTBCR.N=0
    mcr p15,0,r0,c2,c0,0
    mov r1, #1
    mcr p15,0,r1,c3,c0,0      @ domain 0 client
    mcr p15,0,r2,c8,c7,0      @ invalidate TLB
    mcr p15,0,r2,c7,c10,4
    mrc p15,0,r0,c1,c0,0
    orr r0,r0,#0x800000       @ extended page tables
    orr r0,r0,#0x1000         @ I-cache
#if defined(QWEN) && QW_BRANCH
    orr r0,r0,#0x0800         @ Z: ARM1176 program flow prediction
#endif
    orr r0,r0,#5              @ MMU and D-cache
    b switch
.global cache_off
cache_off:
    mov r2,#0
    mrc p15,0,r0,c1,c0,0
#if defined(QWEN) && QW_BRANCH
    bic r0,r0,#0x0800         @ leave a cold predictor for the new image
    mcr p15,0,r2,c7,c5,6
#endif
    bic r0,r0,#0x1000
    bic r0,r0,#5
    mcr p15,0,r2,c7,c14,0     @ clean and invalidate all D-cache lines
    mcr p15,0,r2,c7,c10,4
switch:
    mcr p15,0,r0,c1,c0,0
    mcr p15,0,r2,c7,c5,4      @ flush prefetch
    bx lr
