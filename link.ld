ENTRY(_start)
SECTIONS {
    . = 0x8000;
    .text : { KEEP(*(.text.boot)) *(.text*) }
    .rodata : { *(.rodata*) }
    .data : { *(.data*) }
    .bss (NOLOAD) : {
        . = ALIGN(4);
        __bss_start = .;
        *(.bss*) *(COMMON)
        . = ALIGN(4);
        __bss_end = .;
    }
    ASSERT(__bss_end < (DEFINED(hundred_image) ? 0x7f00000 :
           (DEFINED(pixel_w2_image) ? 0x2000000 :
           (DEFINED(large_image) ? 0x1000000 : 0x400000))), "kernel exceeds identity-mapped RAM")
    /DISCARD/ : { *(.ARM.exidx*) *(.ARM.extab*) }
}
