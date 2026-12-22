ENTRY(_start)
SECTIONS {
    . = 0x8000;
    .text : { KEEP(*(.text.boot)) KEEP(*(.dev_header)) KEEP(*(.text.dev_start)) *(.text*) }
    .rodata : { *(.rodata*) }
    .data : { *(.data*) }
    .wm4_bank : { *(.wm4_bank) }
    .bss (NOLOAD) : {
        . = ALIGN(4);
        __bss_start = .;
        *(.bss*) *(COMMON)
        . = ALIGN(4);
        __bss_end = .;
    }
    /* The USB build initializes the large workspace after enumeration starts. */
    .sara_work (NOLOAD) : { *(.sara_work) }
    __runtime_end = .;
    ASSERT(__runtime_end < (DEFINED(__model_start) ? (__model_start - 0x100000) :
           (DEFINED(hundred_image) ? 0x7f00000 :
           (DEFINED(pixel_w2_image) ? 0x2000000 :
           (DEFINED(large_image) ? 0x1000000 : 0x400000)))), "kernel exceeds identity-mapped RAM")
    /DISCARD/ : { *(.ARM.exidx*) *(.ARM.extab*) }
}
