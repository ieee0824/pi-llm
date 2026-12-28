.intel_syntax noprefix
# LLVM-MCA-BEGIN stock1
.Lstock1:
    vmovdqu	ymm8, ymmword ptr [rsp + 0x1d0] # 14002b33b
    vpaddd	ymm3, ymm8, ymm3 # 14002b344
    vpaddd	ymm3, ymm3, ymmword ptr [rsp + 0x150] # 14002b348
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x170] # 14002b351
    vpaddd	ymm3, ymm3, ymm4 # 14002b35a
    vpaddd	ymm4, ymm6, ymmword ptr [rsp + 0x1b0] # 14002b35e
    vpaddd	ymm4, ymm4, ymm5 # 14002b367
    vpaddd	ymm3, ymm3, ymm4 # 14002b36b
    vpaddd	ymm4, ymm9, ymm10 # 14002b36f
    vpaddd	ymm4, ymm11, ymm4 # 14002b374
    vpaddd	ymm4, ymm12, ymm4 # 14002b378
    vpaddd	ymm4, ymm13, ymm4 # 14002b37c
    vpaddd	ymm3, ymm3, ymm4 # 14002b380
    vpaddd	ymm4, ymm14, ymm15 # 14002b384
    vpaddd	ymm1, ymm4, ymm1 # 14002b389
    vpaddd	ymm1, ymm1, ymm7 # 14002b38d
    vbroadcastss	ymm4, dword ptr [rdx] # 14002b391
    vpaddd	ymm1, ymm3, ymm1 # 14002b396
    vcvtdq2ps	ymm1, ymm1 # 14002b39a
    vmulps	ymm1, ymm4, ymm1 # 14002b39e
    vmulps	ymm1, ymm1, ymm2 # 14002b3a2
    vaddps	ymm0, ymm0, ymm1 # 14002b3a6
    add	r13, rcx # 14002b3aa
    add	rdx, 0x48 # 14002b3ad
    dec	r8 # 14002b3b1
    je .Lstock1 # 14002b3b4
    xor	r9d, r9d # 14002b3ba
    sub	r9d, dword ptr [rdx - 0x4] # 14002b3bd
    vmovdqu	ymm1, ymmword ptr [r13 - 0x80] # 14002b3c1
    vmovdqu	ymm2, ymmword ptr [r13 - 0x60] # 14002b3c7
    vmovdqu	ymm10, ymmword ptr [r13 - 0x40] # 14002b3cd
    vmovdqu	ymm7, ymmword ptr [r13 - 0x20] # 14002b3d3
    vpsrlw	ymm3, ymm1, 0x4 # 14002b3d9
    vpsrlw	ymm4, ymm1, 0x8 # 14002b3de
    vpsrlw	ymm5, ymm1, 0xc # 14002b3e3
    vpbroadcastd	ymm6, dword ptr [rdx - 0x44] # 14002b3e8
    vpbroadcastw	ymm8, word ptr [rip + 0x3f2e1] # 14002b3ee
    vpand	ymm1, ymm8, ymm1 # 14002b3f7
    vpmaddwd	ymm1, ymm1, ymm6 # 14002b3fb
    vmovdqu	ymmword ptr [rsp + 0x1d0], ymm1 # 14002b3ff
    vpbroadcastd	ymm1, dword ptr [rdx - 0x40] # 14002b408
    vpand	ymm3, ymm8, ymm3 # 14002b40e
    vpmaddwd	ymm1, ymm3, ymm1 # 14002b412
    vmovdqu	ymmword ptr [rsp + 0x150], ymm1 # 14002b416
    vpbroadcastd	ymm1, dword ptr [rdx - 0x3c] # 14002b41f
    vpand	ymm3, ymm8, ymm4 # 14002b425
    vpmaddwd	ymm1, ymm3, ymm1 # 14002b429
    vmovdqu	ymmword ptr [rsp + 0x170], ymm1 # 14002b42d
    vpbroadcastd	ymm1, dword ptr [rdx - 0x38] # 14002b436
    vpmaddwd	ymm4, ymm5, ymm1 # 14002b43c
    vpsrlw	ymm1, ymm2, 0x4 # 14002b440
    vpsrlw	ymm3, ymm2, 0x8 # 14002b445
    vpsrlw	ymm9, ymm2, 0xc # 14002b44a
    vpbroadcastd	ymm5, dword ptr [rdx - 0x34] # 14002b44f
    vpand	ymm2, ymm8, ymm2 # 14002b455
    vpmaddwd	ymm2, ymm2, ymm5 # 14002b459
    vmovdqu	ymmword ptr [rsp + 0x1b0], ymm2 # 14002b45d
    vpbroadcastd	ymm2, dword ptr [rdx - 0x30] # 14002b466
    vpand	ymm1, ymm8, ymm1 # 14002b46c
    vpmaddwd	ymm6, ymm1, ymm2 # 14002b470
    vpbroadcastd	ymm1, dword ptr [rdx - 0x2c] # 14002b474
    vpand	ymm2, ymm8, ymm3 # 14002b47a
    vpmaddwd	ymm5, ymm2, ymm1 # 14002b47e
    vpbroadcastd	ymm1, dword ptr [rdx - 0x28] # 14002b482
    vpmaddwd	ymm9, ymm9, ymm1 # 14002b488
    vpsrlw	ymm1, ymm10, 0x4 # 14002b48c
    vpsrlw	ymm2, ymm10, 0x8 # 14002b492
    vpsrlw	ymm3, ymm10, 0xc # 14002b498
    vpbroadcastd	ymm11, dword ptr [rdx - 0x24] # 14002b49e
    vpand	ymm10, ymm10, ymm8 # 14002b4a4
    vpmaddwd	ymm10, ymm10, ymm11 # 14002b4a9
    vpbroadcastd	ymm11, dword ptr [rdx - 0x20] # 14002b4ae
    vpand	ymm1, ymm8, ymm1 # 14002b4b4
    vpmaddwd	ymm11, ymm11, ymm1 # 14002b4b8
    vpbroadcastd	ymm1, dword ptr [rdx - 0x1c] # 14002b4bc
    vpand	ymm2, ymm8, ymm2 # 14002b4c2
    vpmaddwd	ymm12, ymm2, ymm1 # 14002b4c6
    vpbroadcastd	ymm1, dword ptr [rdx - 0x18] # 14002b4ca
    vpmaddwd	ymm13, ymm3, ymm1 # 14002b4d0
    vpsrlw	ymm1, ymm7, 0x4 # 14002b4d4
    vpbroadcastd	ymm2, dword ptr [rdx - 0x14] # 14002b4d9
    vpand	ymm3, ymm8, ymm7 # 14002b4df
    vpmaddwd	ymm14, ymm3, ymm2 # 14002b4e3
    vpbroadcastd	ymm2, dword ptr [rdx - 0x10] # 14002b4e7
    vpand	ymm1, ymm8, ymm1 # 14002b4ed
    vpmaddwd	ymm15, ymm1, ymm2 # 14002b4f1
    vpsrlw	ymm1, ymm7, 0x8 # 14002b4f5
    vpand	ymm1, ymm8, ymm1 # 14002b4fa
    vpbroadcastd	ymm2, dword ptr [rdx - 0xc] # 14002b4fe
    vpmaddwd	ymm1, ymm1, ymm2 # 14002b504
    vpsrlw	ymm2, ymm7, 0xc # 14002b508
    vpbroadcastd	ymm3, dword ptr [rdx - 0x8] # 14002b50d
    vpmaddwd	ymm7, ymm2, ymm3 # 14002b513
    vmovd	xmm2, r9d # 14002b517
    vpbroadcastd	ymm3, xmm2 # 14002b51c
    cmp	rax, 0x50 # 14002b521
    jne .Lstock1 # 14002b525
    vmovdqu	ymm2, ymmword ptr [r13] # 14002b52b
    jmp .Lstock1 # 14002b531
# LLVM-MCA-END stock1
# LLVM-MCA-BEGIN stock2
.Lstock2:
    vpaddd	ymm8, ymm9, ymm8 # 14002aa6a
    vpaddd	ymm8, ymm8, ymmword ptr [rsp + 0x230] # 14002aa6f
    vmovdqu	ymm9, ymmword ptr [rsp + 0x270] # 14002aa78
    vpaddd	ymm9, ymm9, ymmword ptr [rsp + 0x290] # 14002aa81
    vpaddd	ymm8, ymm8, ymm9 # 14002aa8a
    vmovdqu	ymm9, ymmword ptr [rsp + 0x250] # 14002aa8f
    vpaddd	ymm9, ymm9, ymmword ptr [rsp + 0x380] # 14002aa98
    vpaddd	ymm9, ymm9, ymmword ptr [rsp + 0x360] # 14002aaa1
    vpaddd	ymm8, ymm8, ymm9 # 14002aaaa
    vmovdqu	ymm9, ymmword ptr [rsp + 0x320] # 14002aaaf
    vpaddd	ymm9, ymm9, ymmword ptr [rsp + 0x3e0] # 14002aab8
    vpaddd	ymm9, ymm9, ymmword ptr [rsp + 0x2e0] # 14002aac1
    vpaddd	ymm9, ymm9, ymm10 # 14002aaca
    vpaddd	ymm9, ymm9, ymm12 # 14002aacf
    vpaddd	ymm8, ymm8, ymm9 # 14002aad4
    vpaddd	ymm2, ymm2, ymm4 # 14002aad9
    vpaddd	ymm2, ymm2, ymm5 # 14002aadd
    vpaddd	ymm2, ymm2, ymm6 # 14002aae1
    vpaddd	ymm2, ymm8, ymm2 # 14002aae5
    vcvtdq2ps	ymm2, ymm2 # 14002aae9
    vbroadcastss	ymm4, dword ptr [rax + rsi] # 14002aaed
    vmulps	ymm2, ymm4, ymm2 # 14002aaf3
    vmulps	ymm2, ymm2, ymm3 # 14002aaf7
    vaddps	ymm1, ymm1, ymm2 # 14002aafb
    vpaddd	ymm2, ymm7, ymmword ptr [rsp + 0x1d0] # 14002aaff
    vpaddd	ymm2, ymm2, ymmword ptr [rsp + 0x150] # 14002ab08
    vmovdqu	ymm4, ymmword ptr [rsp + 0x1b0] # 14002ab11
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x170] # 14002ab1a
    vpaddd	ymm2, ymm2, ymm4 # 14002ab23
    vmovdqu	ymm4, ymmword ptr [rsp + 0x440] # 14002ab27
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x190] # 14002ab30
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x420] # 14002ab39
    vpaddd	ymm2, ymm2, ymm4 # 14002ab42
    vmovdqu	ymm4, ymmword ptr [rsp + 0x340] # 14002ab46
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x400] # 14002ab4f
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x3c0] # 14002ab58
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x3a0] # 14002ab61
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x300] # 14002ab6a
    vpaddd	ymm2, ymm2, ymm4 # 14002ab73
    vpaddd	ymm4, ymm11, ymm13 # 14002ab77
    vpaddd	ymm4, ymm14, ymm4 # 14002ab7c
    vpaddd	ymm4, ymm15, ymm4 # 14002ab80
    vpaddd	ymm2, ymm2, ymm4 # 14002ab84
    vbroadcastss	ymm4, dword ptr [rax + rdi] # 14002ab88
    vcvtdq2ps	ymm2, ymm2 # 14002ab8e
    vmulps	ymm2, ymm4, ymm2 # 14002ab92
    vmulps	ymm2, ymm2, ymm3 # 14002ab96
    vaddps	ymm0, ymm0, ymm2 # 14002ab9a
    inc	rbx # 14002ab9e
    add	rax, 0x48 # 14002aba1
    add	r9, r11 # 14002aba5
    cmp	r8, rbx # 14002aba8
    je .Lstock2 # 14002abab
    cmp	rdx, rbx # 14002abb1
    je .Lstock2 # 14002abb4
    lea	rcx, [r8 + rbx] # 14002abba
    cmp	rcx, rdx # 14002abbe
    jae .Lstock2 # 14002abc1
    vmovdqu	ymm2, ymmword ptr [r9 - 0x80] # 14002abc7
    vmovdqu	ymm3, ymmword ptr [r9 - 0x60] # 14002abcd
    vpsrlw	ymm4, ymm2, 0x4 # 14002abd3
    vpsrlw	ymm5, ymm2, 0x8 # 14002abd8
    vpsrlw	ymm6, ymm2, 0xc # 14002abdd
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x44] # 14002abe2
    vpbroadcastw	ymm8, word ptr [rip + 0x3fae6] # 14002abe9
    vpand	ymm2, ymm8, ymm2 # 14002abf2
    vpmaddwd	ymm9, ymm2, ymm7 # 14002abf6
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x40] # 14002abfa
    vpand	ymm4, ymm8, ymm4 # 14002ac01
    vpmaddwd	ymm7, ymm4, ymm7 # 14002ac05
    vmovdqu	ymmword ptr [rsp + 0x230], ymm7 # 14002ac09
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x3c] # 14002ac12
    vpand	ymm5, ymm8, ymm5 # 14002ac19
    vpmaddwd	ymm7, ymm5, ymm7 # 14002ac1d
    vmovdqu	ymmword ptr [rsp + 0x290], ymm7 # 14002ac21
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x38] # 14002ac2a
    vpmaddwd	ymm7, ymm6, ymm7 # 14002ac31
    vmovdqu	ymmword ptr [rsp + 0x270], ymm7 # 14002ac35
    vpbroadcastd	ymm7, dword ptr [rax + rdi - 0x44] # 14002ac3e
    vpmaddwd	ymm2, ymm2, ymm7 # 14002ac45
    vmovdqu	ymmword ptr [rsp + 0x1d0], ymm2 # 14002ac49
    vpbroadcastd	ymm2, dword ptr [rax + rdi - 0x40] # 14002ac52
    vpbroadcastd	ymm7, dword ptr [rax + rdi - 0x3c] # 14002ac59
    vpmaddwd	ymm2, ymm4, ymm2 # 14002ac60
    vmovdqu	ymmword ptr [rsp + 0x150], ymm2 # 14002ac64
    vpmaddwd	ymm2, ymm5, ymm7 # 14002ac6d
    vmovdqu	ymmword ptr [rsp + 0x170], ymm2 # 14002ac71
    vpbroadcastd	ymm2, dword ptr [rax + rdi - 0x38] # 14002ac7a
    vpmaddwd	ymm2, ymm6, ymm2 # 14002ac81
    vmovdqu	ymmword ptr [rsp + 0x1b0], ymm2 # 14002ac85
    vpsrlw	ymm2, ymm3, 0x4 # 14002ac8e
    vpsrlw	ymm4, ymm3, 0x8 # 14002ac93
    vpsrlw	ymm5, ymm3, 0xc # 14002ac98
    vpand	ymm3, ymm8, ymm3 # 14002ac9d
    vpbroadcastd	ymm6, dword ptr [rax + rsi - 0x34] # 14002aca1
    vpmaddwd	ymm6, ymm3, ymm6 # 14002aca8
    vmovdqu	ymmword ptr [rsp + 0x380], ymm6 # 14002acac
    vpand	ymm2, ymm8, ymm2 # 14002acb5
    vpbroadcastd	ymm6, dword ptr [rax + rsi - 0x30] # 14002acb9
    vpmaddwd	ymm6, ymm2, ymm6 # 14002acc0
    vmovdqu	ymmword ptr [rsp + 0x250], ymm6 # 14002acc4
    vpbroadcastd	ymm6, dword ptr [rax + rsi - 0x2c] # 14002accd
    vpbroadcastd	ymm7, dword ptr [rax + rdi - 0x34] # 14002acd4
    vpand	ymm4, ymm8, ymm4 # 14002acdb
    vpmaddwd	ymm3, ymm3, ymm7 # 14002acdf
    vmovdqu	ymmword ptr [rsp + 0x190], ymm3 # 14002ace3
    vpbroadcastd	ymm3, dword ptr [rax + rdi - 0x30] # 14002acec
    vpmaddwd	ymm6, ymm4, ymm6 # 14002acf3
    vmovdqu	ymmword ptr [rsp + 0x360], ymm6 # 14002acf7
    vpmaddwd	ymm2, ymm2, ymm3 # 14002ad00
    vmovdqu	ymmword ptr [rsp + 0x440], ymm2 # 14002ad04
    vpbroadcastd	ymm2, dword ptr [rax + rdi - 0x2c] # 14002ad0d
    vpmaddwd	ymm2, ymm4, ymm2 # 14002ad14
    vmovdqu	ymmword ptr [rsp + 0x420], ymm2 # 14002ad18
    vpbroadcastd	ymm2, dword ptr [rax + rsi - 0x28] # 14002ad21
    vpmaddwd	ymm2, ymm5, ymm2 # 14002ad28
    vmovdqu	ymmword ptr [rsp + 0x3e0], ymm2 # 14002ad2c
    vpbroadcastd	ymm2, dword ptr [rax + rdi - 0x28] # 14002ad35
    vpmaddwd	ymm2, ymm5, ymm2 # 14002ad3c
    vmovdqu	ymmword ptr [rsp + 0x400], ymm2 # 14002ad40
    vmovdqu	ymm2, ymmword ptr [r9 - 0x40] # 14002ad49
    vpand	ymm3, ymm8, ymm2 # 14002ad4f
    vpbroadcastd	ymm4, dword ptr [rax + rsi - 0x24] # 14002ad53
    vpmaddwd	ymm4, ymm3, ymm4 # 14002ad5a
    vmovdqu	ymmword ptr [rsp + 0x320], ymm4 # 14002ad5e
    vpbroadcastd	ymm4, dword ptr [rax + rdi - 0x24] # 14002ad67
    vpmaddwd	ymm3, ymm3, ymm4 # 14002ad6e
    vmovdqu	ymmword ptr [rsp + 0x340], ymm3 # 14002ad72
    vpsrlw	ymm3, ymm2, 0x4 # 14002ad7b
    vpand	ymm3, ymm8, ymm3 # 14002ad80
    vpbroadcastd	ymm4, dword ptr [rax + rsi - 0x20] # 14002ad84
    vpmaddwd	ymm4, ymm3, ymm4 # 14002ad8b
    vmovdqu	ymmword ptr [rsp + 0x2e0], ymm4 # 14002ad8f
    vpbroadcastd	ymm4, dword ptr [rax + rdi - 0x20] # 14002ad98
    vpmaddwd	ymm3, ymm3, ymm4 # 14002ad9f
    vmovdqu	ymmword ptr [rsp + 0x3c0], ymm3 # 14002ada3
    vpsrlw	ymm3, ymm2, 0x8 # 14002adac
    vpand	ymm3, ymm8, ymm3 # 14002adb1
    vpbroadcastd	ymm4, dword ptr [rax + rsi - 0x1c] # 14002adb5
    vpmaddwd	ymm10, ymm3, ymm4 # 14002adbc
    vpbroadcastd	ymm4, dword ptr [rax + rdi - 0x1c] # 14002adc0
    vpmaddwd	ymm3, ymm3, ymm4 # 14002adc7
    vmovdqu	ymmword ptr [rsp + 0x3a0], ymm3 # 14002adcb
    vpsrlw	ymm2, ymm2, 0xc # 14002add4
    vpbroadcastd	ymm3, dword ptr [rax + rsi - 0x18] # 14002add9
    vpbroadcastd	ymm4, dword ptr [rax + rdi - 0x18] # 14002ade0
    vpmaddwd	ymm12, ymm2, ymm3 # 14002ade7
    vpmaddwd	ymm2, ymm2, ymm4 # 14002adeb
    vmovdqu	ymmword ptr [rsp + 0x300], ymm2 # 14002adef
    vmovdqu	ymm3, ymmword ptr [r9 - 0x20] # 14002adf8
    vpand	ymm4, ymm8, ymm3 # 14002adfe
    vpbroadcastd	ymm2, dword ptr [rax + rsi - 0x14] # 14002ae02
    vpbroadcastd	ymm5, dword ptr [rax + rdi - 0x14] # 14002ae09
    vpmaddwd	ymm2, ymm4, ymm2 # 14002ae10
    vpmaddwd	ymm11, ymm4, ymm5 # 14002ae14
    vpsrlw	ymm4, ymm3, 0x4 # 14002ae18
    vpand	ymm5, ymm8, ymm4 # 14002ae1d
    vpbroadcastd	ymm4, dword ptr [rax + rsi - 0x10] # 14002ae21
    vpbroadcastd	ymm6, dword ptr [rax + rdi - 0x10] # 14002ae28
    vpmaddwd	ymm4, ymm5, ymm4 # 14002ae2f
    vpmaddwd	ymm13, ymm5, ymm6 # 14002ae33
    vpsrlw	ymm5, ymm3, 0x8 # 14002ae37
    vpand	ymm6, ymm8, ymm5 # 14002ae3c
    vpbroadcastd	ymm5, dword ptr [rax + rsi - 0xc] # 14002ae40
    vpbroadcastd	ymm7, dword ptr [rax + rdi - 0xc] # 14002ae47
    vpmaddwd	ymm5, ymm6, ymm5 # 14002ae4e
    vpmaddwd	ymm14, ymm6, ymm7 # 14002ae52
    vpbroadcastd	ymm6, dword ptr [rax + rsi - 0x8] # 14002ae56
    vpsrlw	ymm3, ymm3, 0xc # 14002ae5d
    vpmaddwd	ymm6, ymm3, ymm6 # 14002ae62
    vpbroadcastd	ymm7, dword ptr [rax + rdi - 0x8] # 14002ae66
    vpmaddwd	ymm15, ymm3, ymm7 # 14002ae6d
    xor	ecx, ecx # 14002ae71
    sub	ecx, dword ptr [rax + rsi - 0x4] # 14002ae73
    xor	r14d, r14d # 14002ae77
    sub	r14d, dword ptr [rax + rdi - 0x4] # 14002ae7a
    vmovd	xmm3, ecx # 14002ae7f
    vpbroadcastd	ymm8, xmm3 # 14002ae83
    vmovd	xmm3, r14d # 14002ae88
    vpbroadcastd	ymm7, xmm3 # 14002ae8d
    cmp	r10, 0x50 # 14002ae92
    jne .Lstock2 # 14002ae96
    vmovdqu	ymm3, ymmword ptr [r9] # 14002ae9c
    jmp .Lstock2 # 14002aea1
# LLVM-MCA-END stock2
# LLVM-MCA-BEGIN stock4
.Lstock4:
    lea	rcx, [r11 + r13] # 140029d40
    cmp	rcx, rdx # 140029d44
    jae .Lstock4 # 140029d47
    lea	rcx, [r9 + r11] # 140029d4d
    cmp	rcx, rdx # 140029d51
    jae .Lstock4 # 140029d54
    lea	rcx, [2*r13] # 140029d5a
    add	rcx, r13 # 140029d62
    add	rcx, r11 # 140029d65
    cmp	rcx, rdx # 140029d68
    jae .Lstock4 # 140029d6b
    cmp	r10, 0x50 # 140029d71
    vmovups	ymmword ptr [rsp + 0x1d0], ymm1 # 140029d75
    vmovups	ymmword ptr [rsp + 0x150], ymm2 # 140029d7e
    vmovups	ymmword ptr [rsp + 0x170], ymm3 # 140029d87
    vmovups	ymmword ptr [rsp + 0x1b0], ymm6 # 140029d90
    jne .Lstock4 # 140029d99
    vmovdqu	ymm4, ymmword ptr [rdi] # 140029d9b
    jmp .Lstock4 # 140029d9f
    xor	ecx, ecx # 140029dba
    sub	ecx, dword ptr [rax + r12 - 0x4] # 140029dbc
    vmovd	xmm0, ecx # 140029dc1
    vpbroadcastd	ymm1, xmm0 # 140029dc5
    xor	ecx, ecx # 140029dca
    sub	ecx, dword ptr [rax + rbp - 0x4] # 140029dcc
    vmovd	xmm0, ecx # 140029dd0
    vpbroadcastd	ymm0, xmm0 # 140029dd4
    xor	ecx, ecx # 140029dd9
    sub	ecx, dword ptr [rax + rsi - 0x4] # 140029ddb
    xor	r14d, r14d # 140029ddf
    sub	r14d, dword ptr [rax + r8 - 0x4] # 140029de2
    vmovd	xmm2, ecx # 140029de7
    vpbroadcastd	ymm12, xmm2 # 140029deb
    vmovd	xmm2, r14d # 140029df0
    vpbroadcastd	ymm10, xmm2 # 140029df5
    vmovdqu	ymm2, ymmword ptr [rdi - 0x80] # 140029dfa
    vmovdqu	ymm6, ymmword ptr [rdi - 0x60] # 140029dff
    vmovdqu	ymm5, ymmword ptr [rdi - 0x40] # 140029e04
    vpsrlw	ymm8, ymm2, 0xc # 140029e09
    vpsrlw	ymm7, ymm2, 0x8 # 140029e0e
    vpsrlw	ymm9, ymm2, 0x4 # 140029e13
    vpbroadcastd	ymm13, dword ptr [rax + r12 - 0x44] # 140029e18
    vpbroadcastw	ymm3, word ptr [rip + 0x408b0] # 140029e1f
    vpand	ymm11, ymm2, ymm3 # 140029e28
    vpmaddwd	ymm2, ymm11, ymm13 # 140029e2c
    vpaddd	ymm1, ymm2, ymm1 # 140029e31
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x40] # 140029e35
    vpand	ymm14, ymm9, ymm3 # 140029e3c
    vpmaddwd	ymm2, ymm14, ymm2 # 140029e40
    vpbroadcastd	ymm9, dword ptr [rax + r12 - 0x3c] # 140029e44
    vpaddd	ymm1, ymm1, ymm2 # 140029e4b
    vpand	ymm15, ymm7, ymm3 # 140029e4f
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x38] # 140029e53
    vpmaddwd	ymm7, ymm15, ymm9 # 140029e5a
    vpmaddwd	ymm2, ymm8, ymm2 # 140029e5f
    vpaddd	ymm2, ymm7, ymm2 # 140029e63
    vpaddd	ymm9, ymm1, ymm2 # 140029e67
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x44] # 140029e6b
    vpmaddwd	ymm1, ymm11, ymm1 # 140029e72
    vpaddd	ymm0, ymm1, ymm0 # 140029e76
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x40] # 140029e7a
    vpmaddwd	ymm1, ymm14, ymm1 # 140029e81
    vpaddd	ymm0, ymm0, ymm1 # 140029e85
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x3c] # 140029e89
    vpbroadcastd	ymm2, dword ptr [rax + rbp - 0x38] # 140029e90
    vpmaddwd	ymm1, ymm15, ymm1 # 140029e97
    vpmaddwd	ymm2, ymm8, ymm2 # 140029e9b
    vpaddd	ymm1, ymm1, ymm2 # 140029e9f
    vpaddd	ymm7, ymm0, ymm1 # 140029ea3
    vpbroadcastd	ymm0, dword ptr [rax + rsi - 0x44] # 140029ea7
    vpmaddwd	ymm0, ymm11, ymm0 # 140029eae
    vpaddd	ymm0, ymm12, ymm0 # 140029eb2
    vpbroadcastd	ymm1, dword ptr [rax + rsi - 0x40] # 140029eb6
    vpmaddwd	ymm1, ymm14, ymm1 # 140029ebd
    vpaddd	ymm0, ymm0, ymm1 # 140029ec1
    vpbroadcastd	ymm1, dword ptr [rax + rsi - 0x3c] # 140029ec5
    vpbroadcastd	ymm2, dword ptr [rax + rsi - 0x38] # 140029ecc
    vpmaddwd	ymm1, ymm15, ymm1 # 140029ed3
    vpmaddwd	ymm2, ymm8, ymm2 # 140029ed7
    vpaddd	ymm1, ymm1, ymm2 # 140029edb
    vpaddd	ymm13, ymm0, ymm1 # 140029edf
    vpbroadcastd	ymm0, dword ptr [rax + r8 - 0x44] # 140029ee3
    vpmaddwd	ymm0, ymm11, ymm0 # 140029eea
    vpaddd	ymm0, ymm10, ymm0 # 140029eee
    vpbroadcastd	ymm1, dword ptr [rax + r8 - 0x40] # 140029ef2
    vpmaddwd	ymm1, ymm14, ymm1 # 140029ef9
    vpaddd	ymm0, ymm0, ymm1 # 140029efd
    vpbroadcastd	ymm1, dword ptr [rax + r8 - 0x3c] # 140029f01
    vpbroadcastd	ymm2, dword ptr [rax + r8 - 0x38] # 140029f08
    vpmaddwd	ymm1, ymm15, ymm1 # 140029f0f
    vpmaddwd	ymm2, ymm8, ymm2 # 140029f13
    vpaddd	ymm1, ymm1, ymm2 # 140029f17
    vpaddd	ymm11, ymm0, ymm1 # 140029f1b
    vpsrlw	ymm12, ymm6, 0xc # 140029f1f
    vpsrlw	ymm0, ymm6, 0x8 # 140029f24
    vpbroadcastd	ymm1, dword ptr [rax + r12 - 0x34] # 140029f29
    vpsrlw	ymm2, ymm6, 0x4 # 140029f30
    vpand	ymm15, ymm6, ymm3 # 140029f35
    vpbroadcastd	ymm6, dword ptr [rax + r12 - 0x30] # 140029f39
    vpmaddwd	ymm8, ymm15, ymm1 # 140029f40
    vpand	ymm1, ymm2, ymm3 # 140029f44
    vpmaddwd	ymm2, ymm1, ymm6 # 140029f48
    vpaddd	ymm6, ymm8, ymm2 # 140029f4c
    vpbroadcastd	ymm8, dword ptr [rax + r12 - 0x2c] # 140029f50
    vpand	ymm2, ymm0, ymm3 # 140029f57
    vpmaddwd	ymm0, ymm8, ymm2 # 140029f5b
    vpaddd	ymm0, ymm6, ymm0 # 140029f5f
    vpaddd	ymm8, ymm9, ymm0 # 140029f63
    vpbroadcastd	ymm0, dword ptr [rax + r12 - 0x28] # 140029f67
    vpmaddwd	ymm14, ymm12, ymm0 # 140029f6e
    vpbroadcastd	ymm0, dword ptr [rax + rbp - 0x34] # 140029f72
    vpmaddwd	ymm0, ymm15, ymm0 # 140029f79
    vpbroadcastd	ymm6, dword ptr [rax + rbp - 0x30] # 140029f7d
    vpmaddwd	ymm6, ymm1, ymm6 # 140029f84
    vpaddd	ymm0, ymm0, ymm6 # 140029f88
    vpbroadcastd	ymm6, dword ptr [rax + rbp - 0x2c] # 140029f8c
    vpmaddwd	ymm6, ymm2, ymm6 # 140029f93
    vpaddd	ymm0, ymm0, ymm6 # 140029f97
    vpbroadcastd	ymm6, dword ptr [rax + rbp - 0x28] # 140029f9b
    vpbroadcastd	ymm9, dword ptr [rax + rsi - 0x34] # 140029fa2
    vpaddd	ymm10, ymm7, ymm0 # 140029fa9
    vpmaddwd	ymm0, ymm15, ymm9 # 140029fad
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x30] # 140029fb2
    vpmaddwd	ymm7, ymm1, ymm7 # 140029fb9
    vpaddd	ymm7, ymm0, ymm7 # 140029fbd
    vpbroadcastd	ymm9, dword ptr [rax + rsi - 0x2c] # 140029fc1
    vpmaddwd	ymm0, ymm12, ymm6 # 140029fc8
    vpmaddwd	ymm6, ymm9, ymm2 # 140029fcc
    vpaddd	ymm6, ymm7, ymm6 # 140029fd0
    vpaddd	ymm6, ymm13, ymm6 # 140029fd4
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x28] # 140029fd8
    vpbroadcastd	ymm9, dword ptr [rax + r8 - 0x34] # 140029fdf
    vpmaddwd	ymm13, ymm12, ymm7 # 140029fe6
    vpmaddwd	ymm7, ymm15, ymm9 # 140029fea
    vpbroadcastd	ymm9, dword ptr [rax + r8 - 0x30] # 140029fef
    vpmaddwd	ymm1, ymm9, ymm1 # 140029ff6
    vpaddd	ymm1, ymm7, ymm1 # 140029ffa
    vpbroadcastd	ymm7, dword ptr [rax + r8 - 0x2c] # 140029ffe
    vpmaddwd	ymm2, ymm2, ymm7 # 14002a005
    vpaddd	ymm1, ymm1, ymm2 # 14002a009
    vpbroadcastd	ymm2, dword ptr [rax + r8 - 0x28] # 14002a00d
    vpaddd	ymm7, ymm11, ymm1 # 14002a014
    vpmaddwd	ymm11, ymm12, ymm2 # 14002a018
    vpsrlw	ymm9, ymm5, 0xc # 14002a01c
    vpsrlw	ymm1, ymm5, 0x4 # 14002a021
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x24] # 14002a026
    vpand	ymm12, ymm5, ymm3 # 14002a02d
    vpmaddwd	ymm2, ymm12, ymm2 # 14002a031
    vpaddd	ymm2, ymm14, ymm2 # 14002a035
    vpbroadcastd	ymm15, dword ptr [rax + r12 - 0x20] # 14002a039
    vpand	ymm14, ymm1, ymm3 # 14002a040
    vpmaddwd	ymm1, ymm14, ymm15 # 14002a044
    vpaddd	ymm1, ymm2, ymm1 # 14002a049
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x1c] # 14002a04d
    vpsrlw	ymm5, ymm5, 0x8 # 14002a054
    vpand	ymm15, ymm5, ymm3 # 14002a059
    vpmaddwd	ymm2, ymm15, ymm2 # 14002a05d
    vpaddd	ymm1, ymm1, ymm2 # 14002a061
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x18] # 14002a065
    vpmaddwd	ymm2, ymm9, ymm2 # 14002a06c
    vpaddd	ymm1, ymm1, ymm2 # 14002a070
    vpaddd	ymm5, ymm8, ymm1 # 14002a074
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x24] # 14002a078
    vpmaddwd	ymm1, ymm12, ymm1 # 14002a07f
    vpaddd	ymm0, ymm0, ymm1 # 14002a083
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x20] # 14002a087
    vpmaddwd	ymm1, ymm14, ymm1 # 14002a08e
    vpaddd	ymm0, ymm0, ymm1 # 14002a092
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x1c] # 14002a096
    vpmaddwd	ymm1, ymm15, ymm1 # 14002a09d
    vpaddd	ymm0, ymm0, ymm1 # 14002a0a1
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x18] # 14002a0a5
    vpmaddwd	ymm1, ymm9, ymm1 # 14002a0ac
    vpaddd	ymm0, ymm0, ymm1 # 14002a0b0
    vpaddd	ymm8, ymm10, ymm0 # 14002a0b4
    vpbroadcastd	ymm0, dword ptr [rax + rsi - 0x24] # 14002a0b8
    vpmaddwd	ymm0, ymm12, ymm0 # 14002a0bf
    vpaddd	ymm0, ymm13, ymm0 # 14002a0c3
    vpbroadcastd	ymm1, dword ptr [rax + rsi - 0x20] # 14002a0c7
    vpmaddwd	ymm1, ymm14, ymm1 # 14002a0ce
    vpaddd	ymm0, ymm0, ymm1 # 14002a0d2
    vpbroadcastd	ymm1, dword ptr [rax + rsi - 0x1c] # 14002a0d6
    vpmaddwd	ymm1, ymm15, ymm1 # 14002a0dd
    vpaddd	ymm0, ymm0, ymm1 # 14002a0e1
    vpbroadcastd	ymm1, dword ptr [rax + rsi - 0x18] # 14002a0e5
    vpmaddwd	ymm1, ymm9, ymm1 # 14002a0ec
    vpaddd	ymm0, ymm0, ymm1 # 14002a0f0
    vpbroadcastd	ymm1, dword ptr [rax + r8 - 0x24] # 14002a0f4
    vpaddd	ymm6, ymm6, ymm0 # 14002a0fb
    vpmaddwd	ymm0, ymm12, ymm1 # 14002a0ff
    vmovdqu	ymm1, ymmword ptr [rdi - 0x20] # 14002a103
    vpaddd	ymm0, ymm11, ymm0 # 14002a108
    vpbroadcastd	ymm2, dword ptr [rax + r8 - 0x20] # 14002a10c
    vpmaddwd	ymm2, ymm14, ymm2 # 14002a113
    vpaddd	ymm0, ymm0, ymm2 # 14002a117
    vpbroadcastd	ymm2, dword ptr [rax + r8 - 0x1c] # 14002a11b
    vpmaddwd	ymm2, ymm15, ymm2 # 14002a122
    vpaddd	ymm0, ymm0, ymm2 # 14002a126
    vpbroadcastd	ymm2, dword ptr [rax + r8 - 0x18] # 14002a12a
    vpmaddwd	ymm2, ymm9, ymm2 # 14002a131
    vpaddd	ymm0, ymm0, ymm2 # 14002a135
    vpaddd	ymm7, ymm7, ymm0 # 14002a139
    vpsrlw	ymm9, ymm1, 0xc # 14002a13d
    vpsrlw	ymm2, ymm1, 0x8 # 14002a142
    vpsrlw	ymm0, ymm1, 0x4 # 14002a147
    vpbroadcastd	ymm11, dword ptr [rax + r12 - 0x14] # 14002a14c
    vpand	ymm10, ymm1, ymm3 # 14002a153
    vpmaddwd	ymm1, ymm10, ymm11 # 14002a157
    vpbroadcastd	ymm11, dword ptr [rax + r12 - 0x10] # 14002a15c
    vpand	ymm0, ymm0, ymm3 # 14002a163
    vpmaddwd	ymm11, ymm11, ymm0 # 14002a167
    vpaddd	ymm1, ymm11, ymm1 # 14002a16b
    vpbroadcastd	ymm12, dword ptr [rax + r12 - 0xc] # 14002a16f
    vpand	ymm11, ymm2, ymm3 # 14002a176
    vpmaddwd	ymm2, ymm11, ymm12 # 14002a17a
    vpaddd	ymm1, ymm1, ymm2 # 14002a17f
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x8] # 14002a183
    vpmaddwd	ymm2, ymm9, ymm2 # 14002a18a
    vpaddd	ymm1, ymm1, ymm2 # 14002a18e
    vpbroadcastd	ymm2, dword ptr [rax + rbp - 0x14] # 14002a192
    vpaddd	ymm5, ymm5, ymm1 # 14002a199
    vpmaddwd	ymm1, ymm10, ymm2 # 14002a19d
    vpbroadcastd	ymm2, dword ptr [rax + rbp - 0x10] # 14002a1a1
    vpmaddwd	ymm2, ymm0, ymm2 # 14002a1a8
    vpaddd	ymm1, ymm1, ymm2 # 14002a1ac
    vpbroadcastd	ymm2, dword ptr [rax + rbp - 0xc] # 14002a1b0
    vpmaddwd	ymm2, ymm11, ymm2 # 14002a1b7
    vpaddd	ymm1, ymm1, ymm2 # 14002a1bb
    vpbroadcastd	ymm2, dword ptr [rax + rbp - 0x8] # 14002a1bf
    vpmaddwd	ymm2, ymm9, ymm2 # 14002a1c6
    vpaddd	ymm1, ymm1, ymm2 # 14002a1ca
    vpbroadcastd	ymm2, dword ptr [rax + rsi - 0x14] # 14002a1ce
    vpaddd	ymm1, ymm8, ymm1 # 14002a1d5
    vpmaddwd	ymm2, ymm10, ymm2 # 14002a1d9
    vpbroadcastd	ymm8, dword ptr [rax + rsi - 0x10] # 14002a1dd
    vpmaddwd	ymm8, ymm8, ymm0 # 14002a1e4
    vpaddd	ymm2, ymm8, ymm2 # 14002a1e8
    vpbroadcastd	ymm8, dword ptr [rax + rsi - 0xc] # 14002a1ec
    vpmaddwd	ymm8, ymm11, ymm8 # 14002a1f3
    vpaddd	ymm2, ymm8, ymm2 # 14002a1f8
    vpbroadcastd	ymm8, dword ptr [rax + rsi - 0x8] # 14002a1fc
    vpmaddwd	ymm8, ymm9, ymm8 # 14002a203
    vpaddd	ymm2, ymm8, ymm2 # 14002a208
    vpbroadcastd	ymm8, dword ptr [rax + r8 - 0x14] # 14002a20c
    vpaddd	ymm2, ymm6, ymm2 # 14002a213
    vpmaddwd	ymm6, ymm10, ymm8 # 14002a217
    vpbroadcastd	ymm8, dword ptr [rax + r8 - 0x10] # 14002a21c
    vpmaddwd	ymm0, ymm8, ymm0 # 14002a223
    vpaddd	ymm0, ymm6, ymm0 # 14002a227
    vpbroadcastd	ymm6, dword ptr [rax + r8 - 0xc] # 14002a22b
    vpmaddwd	ymm6, ymm11, ymm6 # 14002a232
    vpaddd	ymm0, ymm0, ymm6 # 14002a236
    vpbroadcastd	ymm6, dword ptr [rax + r8 - 0x8] # 14002a23a
    vpmaddwd	ymm6, ymm9, ymm6 # 14002a241
    vpaddd	ymm0, ymm0, ymm6 # 14002a245
    vbroadcastss	ymm6, dword ptr [rax + r12] # 14002a249
    vpaddd	ymm0, ymm7, ymm0 # 14002a24f
    vcvtdq2ps	ymm5, ymm5 # 14002a253
    vmulps	ymm5, ymm6, ymm5 # 14002a257
    vmulps	ymm5, ymm5, ymm4 # 14002a25b
    vmovups	ymm6, ymmword ptr [rsp + 0x1b0] # 14002a25f
    vaddps	ymm6, ymm6, ymm5 # 14002a268
    vbroadcastss	ymm5, dword ptr [rax + rbp] # 14002a26c
    vcvtdq2ps	ymm1, ymm1 # 14002a272
    vmulps	ymm1, ymm5, ymm1 # 14002a276
    vmulps	ymm1, ymm1, ymm4 # 14002a27a
    vbroadcastss	ymm5, dword ptr [rax + rsi] # 14002a27e
    vmovups	ymm3, ymmword ptr [rsp + 0x170] # 14002a284
    vaddps	ymm3, ymm3, ymm1 # 14002a28d
    vcvtdq2ps	ymm1, ymm2 # 14002a291
    vmulps	ymm1, ymm5, ymm1 # 14002a295
    vmulps	ymm1, ymm1, ymm4 # 14002a299
    vmovups	ymm2, ymmword ptr [rsp + 0x150] # 14002a29d
    vaddps	ymm2, ymm2, ymm1 # 14002a2a6
    vbroadcastss	ymm1, dword ptr [rax + r8] # 14002a2aa
    vcvtdq2ps	ymm0, ymm0 # 14002a2b0
    vmulps	ymm0, ymm1, ymm0 # 14002a2b4
    vmulps	ymm0, ymm0, ymm4 # 14002a2b8
    vmovups	ymm1, ymmword ptr [rsp + 0x1d0] # 14002a2bc
    vaddps	ymm1, ymm1, ymm0 # 14002a2c5
    cmp	rbx, r11 # 14002a2c9
    je .Lstock4 # 14002a2cc
    inc	r11 # 14002a2ce
    add	rdi, r10 # 14002a2d1
    add	rdi, r10 # 14002a2d4
    add	rax, 0x48 # 14002a2d7
    cmp	rdx, r11 # 14002a2db
    jne .Lstock4 # 14002a2de
# LLVM-MCA-END stock4
# LLVM-MCA-BEGIN gpr1
.Lgpr1:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002c8e0
    vpand	ymm13, ymm11, ymm8 # 14002c8e4
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002c8e9
    vpmaddwd	ymm1, ymm13, ymm14 # 14002c8ee
    vpsrlw	ymm13, ymm11, 0x4 # 14002c8f3
    vpand	ymm13, ymm13, ymm8 # 14002c8f9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002c8fe
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c904
    vpaddd	ymm1, ymm15, ymm1 # 14002c909
    vpsrlw	ymm13, ymm11, 0x8 # 14002c90d
    vpand	ymm13, ymm13, ymm8 # 14002c913
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002c918
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c91e
    vpaddd	ymm1, ymm15, ymm1 # 14002c923
    vpsrlw	ymm13, ymm11, 0xc # 14002c927
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002c92d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c933
    vpaddd	ymm1, ymm15, ymm1 # 14002c938
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002c93c
    vpand	ymm13, ymm12, ymm8 # 14002c941
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002c946
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c94c
    vpaddd	ymm1, ymm15, ymm1 # 14002c951
    vpsrlw	ymm13, ymm12, 0x4 # 14002c955
    vpand	ymm13, ymm13, ymm8 # 14002c95b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002c960
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c966
    vpaddd	ymm1, ymm15, ymm1 # 14002c96b
    vpsrlw	ymm13, ymm12, 0x8 # 14002c96f
    vpand	ymm13, ymm13, ymm8 # 14002c975
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002c97a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c980
    vpaddd	ymm1, ymm15, ymm1 # 14002c985
    vpsrlw	ymm13, ymm12, 0xc # 14002c989
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002c98f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c995
    vpaddd	ymm1, ymm15, ymm1 # 14002c99a
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002c99e
    vpand	ymm13, ymm11, ymm8 # 14002c9a3
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002c9a8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c9ae
    vpaddd	ymm1, ymm15, ymm1 # 14002c9b3
    vpsrlw	ymm13, ymm11, 0x4 # 14002c9b7
    vpand	ymm13, ymm13, ymm8 # 14002c9bd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002c9c2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c9c8
    vpaddd	ymm1, ymm15, ymm1 # 14002c9cd
    vpsrlw	ymm13, ymm11, 0x8 # 14002c9d1
    vpand	ymm13, ymm13, ymm8 # 14002c9d7
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002c9dc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c9e2
    vpaddd	ymm1, ymm15, ymm1 # 14002c9e7
    vpsrlw	ymm13, ymm11, 0xc # 14002c9eb
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002c9f1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c9f7
    vpaddd	ymm1, ymm15, ymm1 # 14002c9fc
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002ca00
    vpand	ymm13, ymm12, ymm8 # 14002ca05
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002ca0a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca10
    vpaddd	ymm1, ymm15, ymm1 # 14002ca15
    vpsrlw	ymm13, ymm12, 0x4 # 14002ca19
    vpand	ymm13, ymm13, ymm8 # 14002ca1f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002ca24
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca2a
    vpaddd	ymm1, ymm15, ymm1 # 14002ca2f
    vpsrlw	ymm13, ymm12, 0x8 # 14002ca33
    vpand	ymm13, ymm13, ymm8 # 14002ca39
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002ca3e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca44
    vpaddd	ymm1, ymm15, ymm1 # 14002ca49
    vpsrlw	ymm13, ymm12, 0xc # 14002ca4d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002ca53
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca59
    vpaddd	ymm1, ymm15, ymm1 # 14002ca5e
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002ca62
    mov	eax, dword ptr [rdx + 0x40] # 14002ca6a
    neg	eax # 14002ca6d
    vmovd	xmm14, eax # 14002ca6f
    vpbroadcastd	ymm14, xmm14 # 14002ca73
    vpaddd	ymm1, ymm14, ymm1 # 14002ca78
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002ca7c
    vcvtdq2ps	ymm1, ymm1 # 14002ca82
    vmulps	ymm1, ymm14, ymm1 # 14002ca86
    vmulps	ymm1, ymm11, ymm1 # 14002ca8a
    vaddps	ymm0, ymm0, ymm1 # 14002ca8e
    add	rdx, 0x48 # 14002ca92
    add	rcx, 0xa0 # 14002ca96
    dec	r8 # 14002ca9d
    jne .Lgpr1 # 14002caa0
# LLVM-MCA-END gpr1
# LLVM-MCA-BEGIN gpr2
.Lgpr2:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002cb80
    vpand	ymm13, ymm11, ymm8 # 14002cb84
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002cb89
    vpmaddwd	ymm2, ymm13, ymm14 # 14002cb8e
    vpbroadcastd	ymm14, dword ptr [rax] # 14002cb93
    vpmaddwd	ymm3, ymm13, ymm14 # 14002cb98
    vpsrlw	ymm13, ymm11, 0x4 # 14002cb9d
    vpand	ymm13, ymm13, ymm8 # 14002cba3
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002cba8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cbae
    vpaddd	ymm2, ymm15, ymm2 # 14002cbb3
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002cbb7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cbbd
    vpaddd	ymm3, ymm15, ymm3 # 14002cbc2
    vpsrlw	ymm13, ymm11, 0x8 # 14002cbc6
    vpand	ymm13, ymm13, ymm8 # 14002cbcc
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002cbd1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cbd7
    vpaddd	ymm2, ymm15, ymm2 # 14002cbdc
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002cbe0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cbe6
    vpaddd	ymm3, ymm15, ymm3 # 14002cbeb
    vpsrlw	ymm13, ymm11, 0xc # 14002cbef
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002cbf5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cbfb
    vpaddd	ymm2, ymm15, ymm2 # 14002cc00
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002cc04
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cc0a
    vpaddd	ymm3, ymm15, ymm3 # 14002cc0f
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002cc13
    vpand	ymm13, ymm12, ymm8 # 14002cc18
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002cc1d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cc23
    vpaddd	ymm2, ymm15, ymm2 # 14002cc28
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002cc2c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cc32
    vpaddd	ymm3, ymm15, ymm3 # 14002cc37
    vpsrlw	ymm13, ymm12, 0x4 # 14002cc3b
    vpand	ymm13, ymm13, ymm8 # 14002cc41
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002cc46
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cc4c
    vpaddd	ymm2, ymm15, ymm2 # 14002cc51
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002cc55
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cc5b
    vpaddd	ymm3, ymm15, ymm3 # 14002cc60
    vpsrlw	ymm13, ymm12, 0x8 # 14002cc64
    vpand	ymm13, ymm13, ymm8 # 14002cc6a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002cc6f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cc75
    vpaddd	ymm2, ymm15, ymm2 # 14002cc7a
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002cc7e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cc84
    vpaddd	ymm3, ymm15, ymm3 # 14002cc89
    vpsrlw	ymm13, ymm12, 0xc # 14002cc8d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002cc93
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cc99
    vpaddd	ymm2, ymm15, ymm2 # 14002cc9e
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002cca2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cca8
    vpaddd	ymm3, ymm15, ymm3 # 14002ccad
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002ccb1
    vpand	ymm13, ymm11, ymm8 # 14002ccb6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002ccbb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ccc1
    vpaddd	ymm2, ymm15, ymm2 # 14002ccc6
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002ccca
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ccd0
    vpaddd	ymm3, ymm15, ymm3 # 14002ccd5
    vpsrlw	ymm13, ymm11, 0x4 # 14002ccd9
    vpand	ymm13, ymm13, ymm8 # 14002ccdf
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002cce4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ccea
    vpaddd	ymm2, ymm15, ymm2 # 14002ccef
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002ccf3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ccf9
    vpaddd	ymm3, ymm15, ymm3 # 14002ccfe
    vpsrlw	ymm13, ymm11, 0x8 # 14002cd02
    vpand	ymm13, ymm13, ymm8 # 14002cd08
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002cd0d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cd13
    vpaddd	ymm2, ymm15, ymm2 # 14002cd18
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002cd1c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cd22
    vpaddd	ymm3, ymm15, ymm3 # 14002cd27
    vpsrlw	ymm13, ymm11, 0xc # 14002cd2b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002cd31
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cd37
    vpaddd	ymm2, ymm15, ymm2 # 14002cd3c
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002cd40
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cd46
    vpaddd	ymm3, ymm15, ymm3 # 14002cd4b
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002cd4f
    vpand	ymm13, ymm12, ymm8 # 14002cd54
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002cd59
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cd5f
    vpaddd	ymm2, ymm15, ymm2 # 14002cd64
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002cd68
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cd6e
    vpaddd	ymm3, ymm15, ymm3 # 14002cd73
    vpsrlw	ymm13, ymm12, 0x4 # 14002cd77
    vpand	ymm13, ymm13, ymm8 # 14002cd7d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002cd82
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cd88
    vpaddd	ymm2, ymm15, ymm2 # 14002cd8d
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002cd91
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cd97
    vpaddd	ymm3, ymm15, ymm3 # 14002cd9c
    vpsrlw	ymm13, ymm12, 0x8 # 14002cda0
    vpand	ymm13, ymm13, ymm8 # 14002cda6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002cdab
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cdb1
    vpaddd	ymm2, ymm15, ymm2 # 14002cdb6
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002cdba
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cdc0
    vpaddd	ymm3, ymm15, ymm3 # 14002cdc5
    vpsrlw	ymm13, ymm12, 0xc # 14002cdc9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002cdcf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cdd5
    vpaddd	ymm2, ymm15, ymm2 # 14002cdda
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002cdde
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cde4
    vpaddd	ymm3, ymm15, ymm3 # 14002cde9
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002cded
    mov	r10d, dword ptr [rdx + 0x40] # 14002cdf5
    neg	r10d # 14002cdf9
    vmovd	xmm14, r10d # 14002cdfc
    vpbroadcastd	ymm14, xmm14 # 14002ce01
    vpaddd	ymm2, ymm14, ymm2 # 14002ce06
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002ce0a
    vcvtdq2ps	ymm2, ymm2 # 14002ce10
    vmulps	ymm2, ymm14, ymm2 # 14002ce14
    vmulps	ymm2, ymm11, ymm2 # 14002ce18
    vaddps	ymm0, ymm0, ymm2 # 14002ce1c
    add	rdx, 0x48 # 14002ce20
    mov	r10d, dword ptr [rax + 0x40] # 14002ce24
    neg	r10d # 14002ce28
    vmovd	xmm14, r10d # 14002ce2b
    vpbroadcastd	ymm14, xmm14 # 14002ce30
    vpaddd	ymm3, ymm14, ymm3 # 14002ce35
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002ce39
    vcvtdq2ps	ymm3, ymm3 # 14002ce3f
    vmulps	ymm3, ymm14, ymm3 # 14002ce43
    vmulps	ymm3, ymm11, ymm3 # 14002ce47
    vaddps	ymm1, ymm1, ymm3 # 14002ce4b
    add	rax, 0x48 # 14002ce4f
    add	rcx, 0xa0 # 14002ce53
    dec	r8 # 14002ce5a
    jne .Lgpr2 # 14002ce5d
# LLVM-MCA-END gpr2
# LLVM-MCA-BEGIN gpr4
.Lgpr4:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002cf40
    vpand	ymm13, ymm11, ymm8 # 14002cf44
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002cf49
    vpmaddwd	ymm4, ymm13, ymm14 # 14002cf4e
    vpbroadcastd	ymm14, dword ptr [r10] # 14002cf53
    vpmaddwd	ymm5, ymm13, ymm14 # 14002cf58
    vpbroadcastd	ymm14, dword ptr [rax] # 14002cf5d
    vpmaddwd	ymm6, ymm13, ymm14 # 14002cf62
    vpbroadcastd	ymm14, dword ptr [r11] # 14002cf67
    vpmaddwd	ymm7, ymm13, ymm14 # 14002cf6c
    vpsrlw	ymm13, ymm11, 0x4 # 14002cf71
    vpand	ymm13, ymm13, ymm8 # 14002cf77
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002cf7c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cf82
    vpaddd	ymm4, ymm15, ymm4 # 14002cf87
    vpbroadcastd	ymm14, dword ptr [r10 + 0x4] # 14002cf8b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cf91
    vpaddd	ymm5, ymm15, ymm5 # 14002cf96
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002cf9a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cfa0
    vpaddd	ymm6, ymm15, ymm6 # 14002cfa5
    vpbroadcastd	ymm14, dword ptr [r11 + 0x4] # 14002cfa9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cfaf
    vpaddd	ymm7, ymm15, ymm7 # 14002cfb4
    vpsrlw	ymm13, ymm11, 0x8 # 14002cfb8
    vpand	ymm13, ymm13, ymm8 # 14002cfbe
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002cfc3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cfc9
    vpaddd	ymm4, ymm15, ymm4 # 14002cfce
    vpbroadcastd	ymm14, dword ptr [r10 + 0x8] # 14002cfd2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cfd8
    vpaddd	ymm5, ymm15, ymm5 # 14002cfdd
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002cfe1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cfe7
    vpaddd	ymm6, ymm15, ymm6 # 14002cfec
    vpbroadcastd	ymm14, dword ptr [r11 + 0x8] # 14002cff0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cff6
    vpaddd	ymm7, ymm15, ymm7 # 14002cffb
    vpsrlw	ymm13, ymm11, 0xc # 14002cfff
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002d005
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d00b
    vpaddd	ymm4, ymm15, ymm4 # 14002d010
    vpbroadcastd	ymm14, dword ptr [r10 + 0xc] # 14002d014
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d01a
    vpaddd	ymm5, ymm15, ymm5 # 14002d01f
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002d023
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d029
    vpaddd	ymm6, ymm15, ymm6 # 14002d02e
    vpbroadcastd	ymm14, dword ptr [r11 + 0xc] # 14002d032
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d038
    vpaddd	ymm7, ymm15, ymm7 # 14002d03d
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002d041
    vpand	ymm13, ymm12, ymm8 # 14002d046
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002d04b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d051
    vpaddd	ymm4, ymm15, ymm4 # 14002d056
    vpbroadcastd	ymm14, dword ptr [r10 + 0x10] # 14002d05a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d060
    vpaddd	ymm5, ymm15, ymm5 # 14002d065
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002d069
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d06f
    vpaddd	ymm6, ymm15, ymm6 # 14002d074
    vpbroadcastd	ymm14, dword ptr [r11 + 0x10] # 14002d078
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d07e
    vpaddd	ymm7, ymm15, ymm7 # 14002d083
    vpsrlw	ymm13, ymm12, 0x4 # 14002d087
    vpand	ymm13, ymm13, ymm8 # 14002d08d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002d092
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d098
    vpaddd	ymm4, ymm15, ymm4 # 14002d09d
    vpbroadcastd	ymm14, dword ptr [r10 + 0x14] # 14002d0a1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d0a7
    vpaddd	ymm5, ymm15, ymm5 # 14002d0ac
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002d0b0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d0b6
    vpaddd	ymm6, ymm15, ymm6 # 14002d0bb
    vpbroadcastd	ymm14, dword ptr [r11 + 0x14] # 14002d0bf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d0c5
    vpaddd	ymm7, ymm15, ymm7 # 14002d0ca
    vpsrlw	ymm13, ymm12, 0x8 # 14002d0ce
    vpand	ymm13, ymm13, ymm8 # 14002d0d4
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002d0d9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d0df
    vpaddd	ymm4, ymm15, ymm4 # 14002d0e4
    vpbroadcastd	ymm14, dword ptr [r10 + 0x18] # 14002d0e8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d0ee
    vpaddd	ymm5, ymm15, ymm5 # 14002d0f3
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002d0f7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d0fd
    vpaddd	ymm6, ymm15, ymm6 # 14002d102
    vpbroadcastd	ymm14, dword ptr [r11 + 0x18] # 14002d106
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d10c
    vpaddd	ymm7, ymm15, ymm7 # 14002d111
    vpsrlw	ymm13, ymm12, 0xc # 14002d115
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002d11b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d121
    vpaddd	ymm4, ymm15, ymm4 # 14002d126
    vpbroadcastd	ymm14, dword ptr [r10 + 0x1c] # 14002d12a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d130
    vpaddd	ymm5, ymm15, ymm5 # 14002d135
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002d139
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d13f
    vpaddd	ymm6, ymm15, ymm6 # 14002d144
    vpbroadcastd	ymm14, dword ptr [r11 + 0x1c] # 14002d148
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d14e
    vpaddd	ymm7, ymm15, ymm7 # 14002d153
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002d157
    vpand	ymm13, ymm11, ymm8 # 14002d15c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002d161
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d167
    vpaddd	ymm4, ymm15, ymm4 # 14002d16c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x20] # 14002d170
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d176
    vpaddd	ymm5, ymm15, ymm5 # 14002d17b
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002d17f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d185
    vpaddd	ymm6, ymm15, ymm6 # 14002d18a
    vpbroadcastd	ymm14, dword ptr [r11 + 0x20] # 14002d18e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d194
    vpaddd	ymm7, ymm15, ymm7 # 14002d199
    vpsrlw	ymm13, ymm11, 0x4 # 14002d19d
    vpand	ymm13, ymm13, ymm8 # 14002d1a3
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002d1a8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d1ae
    vpaddd	ymm4, ymm15, ymm4 # 14002d1b3
    vpbroadcastd	ymm14, dword ptr [r10 + 0x24] # 14002d1b7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d1bd
    vpaddd	ymm5, ymm15, ymm5 # 14002d1c2
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002d1c6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d1cc
    vpaddd	ymm6, ymm15, ymm6 # 14002d1d1
    vpbroadcastd	ymm14, dword ptr [r11 + 0x24] # 14002d1d5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d1db
    vpaddd	ymm7, ymm15, ymm7 # 14002d1e0
    vpsrlw	ymm13, ymm11, 0x8 # 14002d1e4
    vpand	ymm13, ymm13, ymm8 # 14002d1ea
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002d1ef
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d1f5
    vpaddd	ymm4, ymm15, ymm4 # 14002d1fa
    vpbroadcastd	ymm14, dword ptr [r10 + 0x28] # 14002d1fe
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d204
    vpaddd	ymm5, ymm15, ymm5 # 14002d209
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002d20d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d213
    vpaddd	ymm6, ymm15, ymm6 # 14002d218
    vpbroadcastd	ymm14, dword ptr [r11 + 0x28] # 14002d21c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d222
    vpaddd	ymm7, ymm15, ymm7 # 14002d227
    vpsrlw	ymm13, ymm11, 0xc # 14002d22b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002d231
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d237
    vpaddd	ymm4, ymm15, ymm4 # 14002d23c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x2c] # 14002d240
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d246
    vpaddd	ymm5, ymm15, ymm5 # 14002d24b
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002d24f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d255
    vpaddd	ymm6, ymm15, ymm6 # 14002d25a
    vpbroadcastd	ymm14, dword ptr [r11 + 0x2c] # 14002d25e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d264
    vpaddd	ymm7, ymm15, ymm7 # 14002d269
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002d26d
    vpand	ymm13, ymm12, ymm8 # 14002d272
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002d277
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d27d
    vpaddd	ymm4, ymm15, ymm4 # 14002d282
    vpbroadcastd	ymm14, dword ptr [r10 + 0x30] # 14002d286
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d28c
    vpaddd	ymm5, ymm15, ymm5 # 14002d291
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002d295
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d29b
    vpaddd	ymm6, ymm15, ymm6 # 14002d2a0
    vpbroadcastd	ymm14, dword ptr [r11 + 0x30] # 14002d2a4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d2aa
    vpaddd	ymm7, ymm15, ymm7 # 14002d2af
    vpsrlw	ymm13, ymm12, 0x4 # 14002d2b3
    vpand	ymm13, ymm13, ymm8 # 14002d2b9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002d2be
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d2c4
    vpaddd	ymm4, ymm15, ymm4 # 14002d2c9
    vpbroadcastd	ymm14, dword ptr [r10 + 0x34] # 14002d2cd
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d2d3
    vpaddd	ymm5, ymm15, ymm5 # 14002d2d8
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002d2dc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d2e2
    vpaddd	ymm6, ymm15, ymm6 # 14002d2e7
    vpbroadcastd	ymm14, dword ptr [r11 + 0x34] # 14002d2eb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d2f1
    vpaddd	ymm7, ymm15, ymm7 # 14002d2f6
    vpsrlw	ymm13, ymm12, 0x8 # 14002d2fa
    vpand	ymm13, ymm13, ymm8 # 14002d300
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002d305
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d30b
    vpaddd	ymm4, ymm15, ymm4 # 14002d310
    vpbroadcastd	ymm14, dword ptr [r10 + 0x38] # 14002d314
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d31a
    vpaddd	ymm5, ymm15, ymm5 # 14002d31f
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002d323
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d329
    vpaddd	ymm6, ymm15, ymm6 # 14002d32e
    vpbroadcastd	ymm14, dword ptr [r11 + 0x38] # 14002d332
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d338
    vpaddd	ymm7, ymm15, ymm7 # 14002d33d
    vpsrlw	ymm13, ymm12, 0xc # 14002d341
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002d347
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d34d
    vpaddd	ymm4, ymm15, ymm4 # 14002d352
    vpbroadcastd	ymm14, dword ptr [r10 + 0x3c] # 14002d356
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d35c
    vpaddd	ymm5, ymm15, ymm5 # 14002d361
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002d365
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d36b
    vpaddd	ymm6, ymm15, ymm6 # 14002d370
    vpbroadcastd	ymm14, dword ptr [r11 + 0x3c] # 14002d374
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d37a
    vpaddd	ymm7, ymm15, ymm7 # 14002d37f
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002d383
    mov	esi, dword ptr [rdx + 0x40] # 14002d38b
    neg	esi # 14002d38e
    vmovd	xmm14, esi # 14002d390
    vpbroadcastd	ymm14, xmm14 # 14002d394
    vpaddd	ymm4, ymm14, ymm4 # 14002d399
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002d39d
    vcvtdq2ps	ymm4, ymm4 # 14002d3a3
    vmulps	ymm4, ymm14, ymm4 # 14002d3a7
    vmulps	ymm4, ymm11, ymm4 # 14002d3ab
    vaddps	ymm0, ymm0, ymm4 # 14002d3af
    add	rdx, 0x48 # 14002d3b3
    mov	esi, dword ptr [r10 + 0x40] # 14002d3b7
    neg	esi # 14002d3bb
    vmovd	xmm14, esi # 14002d3bd
    vpbroadcastd	ymm14, xmm14 # 14002d3c1
    vpaddd	ymm5, ymm14, ymm5 # 14002d3c6
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 14002d3ca
    vcvtdq2ps	ymm5, ymm5 # 14002d3d0
    vmulps	ymm5, ymm14, ymm5 # 14002d3d4
    vmulps	ymm5, ymm11, ymm5 # 14002d3d8
    vaddps	ymm1, ymm1, ymm5 # 14002d3dc
    add	r10, 0x48 # 14002d3e0
    mov	esi, dword ptr [rax + 0x40] # 14002d3e4
    neg	esi # 14002d3e7
    vmovd	xmm14, esi # 14002d3e9
    vpbroadcastd	ymm14, xmm14 # 14002d3ed
    vpaddd	ymm6, ymm14, ymm6 # 14002d3f2
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002d3f6
    vcvtdq2ps	ymm6, ymm6 # 14002d3fc
    vmulps	ymm6, ymm14, ymm6 # 14002d400
    vmulps	ymm6, ymm11, ymm6 # 14002d404
    vaddps	ymm2, ymm2, ymm6 # 14002d408
    add	rax, 0x48 # 14002d40c
    mov	esi, dword ptr [r11 + 0x40] # 14002d410
    neg	esi # 14002d414
    vmovd	xmm14, esi # 14002d416
    vpbroadcastd	ymm14, xmm14 # 14002d41a
    vpaddd	ymm7, ymm14, ymm7 # 14002d41f
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 14002d423
    vcvtdq2ps	ymm7, ymm7 # 14002d429
    vmulps	ymm7, ymm14, ymm7 # 14002d42d
    vmulps	ymm7, ymm11, ymm7 # 14002d431
    vaddps	ymm3, ymm3, ymm7 # 14002d435
    add	r11, 0x48 # 14002d439
    add	rcx, 0xa0 # 14002d43d
    dec	r8 # 14002d444
    jne .Lgpr4 # 14002d447
# LLVM-MCA-END gpr4
# LLVM-MCA-BEGIN direct1
.Ldirect1:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002f340
    vpand	ymm13, ymm11, ymm8 # 14002f344
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002f349
    vpmaddwd	ymm1, ymm13, ymm14 # 14002f34e
    vpsrlw	ymm13, ymm11, 0x4 # 14002f353
    vpand	ymm13, ymm13, ymm8 # 14002f359
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002f35e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f364
    vpaddd	ymm1, ymm15, ymm1 # 14002f369
    vpsrlw	ymm13, ymm11, 0x8 # 14002f36d
    vpand	ymm13, ymm13, ymm8 # 14002f373
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002f378
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f37e
    vpaddd	ymm1, ymm15, ymm1 # 14002f383
    vpsrlw	ymm13, ymm11, 0xc # 14002f387
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002f38d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f393
    vpaddd	ymm1, ymm15, ymm1 # 14002f398
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002f39c
    vpand	ymm13, ymm12, ymm8 # 14002f3a1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002f3a6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f3ac
    vpaddd	ymm1, ymm15, ymm1 # 14002f3b1
    vpsrlw	ymm13, ymm12, 0x4 # 14002f3b5
    vpand	ymm13, ymm13, ymm8 # 14002f3bb
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002f3c0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f3c6
    vpaddd	ymm1, ymm15, ymm1 # 14002f3cb
    vpsrlw	ymm13, ymm12, 0x8 # 14002f3cf
    vpand	ymm13, ymm13, ymm8 # 14002f3d5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002f3da
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f3e0
    vpaddd	ymm1, ymm15, ymm1 # 14002f3e5
    vpsrlw	ymm13, ymm12, 0xc # 14002f3e9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002f3ef
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f3f5
    vpaddd	ymm1, ymm15, ymm1 # 14002f3fa
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002f3fe
    vpand	ymm13, ymm11, ymm8 # 14002f403
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002f408
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f40e
    vpaddd	ymm1, ymm15, ymm1 # 14002f413
    vpsrlw	ymm13, ymm11, 0x4 # 14002f417
    vpand	ymm13, ymm13, ymm8 # 14002f41d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002f422
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f428
    vpaddd	ymm1, ymm15, ymm1 # 14002f42d
    vpsrlw	ymm13, ymm11, 0x8 # 14002f431
    vpand	ymm13, ymm13, ymm8 # 14002f437
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002f43c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f442
    vpaddd	ymm1, ymm15, ymm1 # 14002f447
    vpsrlw	ymm13, ymm11, 0xc # 14002f44b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002f451
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f457
    vpaddd	ymm1, ymm15, ymm1 # 14002f45c
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002f460
    vpand	ymm13, ymm12, ymm8 # 14002f465
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002f46a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f470
    vpaddd	ymm1, ymm15, ymm1 # 14002f475
    vpsrlw	ymm13, ymm12, 0x4 # 14002f479
    vpand	ymm13, ymm13, ymm8 # 14002f47f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002f484
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f48a
    vpaddd	ymm1, ymm15, ymm1 # 14002f48f
    vpsrlw	ymm13, ymm12, 0x8 # 14002f493
    vpand	ymm13, ymm13, ymm8 # 14002f499
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002f49e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f4a4
    vpaddd	ymm1, ymm15, ymm1 # 14002f4a9
    vpsrlw	ymm13, ymm12, 0xc # 14002f4ad
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002f4b3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f4b9
    vpaddd	ymm1, ymm15, ymm1 # 14002f4be
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002f4c2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002f4ca
    vpsubd	ymm1, ymm1, ymm14 # 14002f4d0
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002f4d5
    vcvtdq2ps	ymm1, ymm1 # 14002f4db
    vmulps	ymm1, ymm14, ymm1 # 14002f4df
    vmulps	ymm1, ymm11, ymm1 # 14002f4e3
    vaddps	ymm0, ymm0, ymm1 # 14002f4e7
    add	rdx, 0x48 # 14002f4eb
    add	rcx, 0xa0 # 14002f4ef
    dec	r8 # 14002f4f6
    jne .Ldirect1 # 14002f4f9
# LLVM-MCA-END direct1
# LLVM-MCA-BEGIN direct2
.Ldirect2:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002f5e0
    vpand	ymm13, ymm11, ymm8 # 14002f5e4
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002f5e9
    vpmaddwd	ymm2, ymm13, ymm14 # 14002f5ee
    vpbroadcastd	ymm14, dword ptr [rax] # 14002f5f3
    vpmaddwd	ymm3, ymm13, ymm14 # 14002f5f8
    vpsrlw	ymm13, ymm11, 0x4 # 14002f5fd
    vpand	ymm13, ymm13, ymm8 # 14002f603
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002f608
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f60e
    vpaddd	ymm2, ymm15, ymm2 # 14002f613
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002f617
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f61d
    vpaddd	ymm3, ymm15, ymm3 # 14002f622
    vpsrlw	ymm13, ymm11, 0x8 # 14002f626
    vpand	ymm13, ymm13, ymm8 # 14002f62c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002f631
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f637
    vpaddd	ymm2, ymm15, ymm2 # 14002f63c
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002f640
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f646
    vpaddd	ymm3, ymm15, ymm3 # 14002f64b
    vpsrlw	ymm13, ymm11, 0xc # 14002f64f
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002f655
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f65b
    vpaddd	ymm2, ymm15, ymm2 # 14002f660
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002f664
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f66a
    vpaddd	ymm3, ymm15, ymm3 # 14002f66f
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002f673
    vpand	ymm13, ymm12, ymm8 # 14002f678
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002f67d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f683
    vpaddd	ymm2, ymm15, ymm2 # 14002f688
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002f68c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f692
    vpaddd	ymm3, ymm15, ymm3 # 14002f697
    vpsrlw	ymm13, ymm12, 0x4 # 14002f69b
    vpand	ymm13, ymm13, ymm8 # 14002f6a1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002f6a6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f6ac
    vpaddd	ymm2, ymm15, ymm2 # 14002f6b1
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002f6b5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f6bb
    vpaddd	ymm3, ymm15, ymm3 # 14002f6c0
    vpsrlw	ymm13, ymm12, 0x8 # 14002f6c4
    vpand	ymm13, ymm13, ymm8 # 14002f6ca
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002f6cf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f6d5
    vpaddd	ymm2, ymm15, ymm2 # 14002f6da
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002f6de
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f6e4
    vpaddd	ymm3, ymm15, ymm3 # 14002f6e9
    vpsrlw	ymm13, ymm12, 0xc # 14002f6ed
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002f6f3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f6f9
    vpaddd	ymm2, ymm15, ymm2 # 14002f6fe
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002f702
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f708
    vpaddd	ymm3, ymm15, ymm3 # 14002f70d
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002f711
    vpand	ymm13, ymm11, ymm8 # 14002f716
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002f71b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f721
    vpaddd	ymm2, ymm15, ymm2 # 14002f726
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002f72a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f730
    vpaddd	ymm3, ymm15, ymm3 # 14002f735
    vpsrlw	ymm13, ymm11, 0x4 # 14002f739
    vpand	ymm13, ymm13, ymm8 # 14002f73f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002f744
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f74a
    vpaddd	ymm2, ymm15, ymm2 # 14002f74f
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002f753
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f759
    vpaddd	ymm3, ymm15, ymm3 # 14002f75e
    vpsrlw	ymm13, ymm11, 0x8 # 14002f762
    vpand	ymm13, ymm13, ymm8 # 14002f768
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002f76d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f773
    vpaddd	ymm2, ymm15, ymm2 # 14002f778
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002f77c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f782
    vpaddd	ymm3, ymm15, ymm3 # 14002f787
    vpsrlw	ymm13, ymm11, 0xc # 14002f78b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002f791
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f797
    vpaddd	ymm2, ymm15, ymm2 # 14002f79c
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002f7a0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7a6
    vpaddd	ymm3, ymm15, ymm3 # 14002f7ab
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002f7af
    vpand	ymm13, ymm12, ymm8 # 14002f7b4
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002f7b9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7bf
    vpaddd	ymm2, ymm15, ymm2 # 14002f7c4
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002f7c8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7ce
    vpaddd	ymm3, ymm15, ymm3 # 14002f7d3
    vpsrlw	ymm13, ymm12, 0x4 # 14002f7d7
    vpand	ymm13, ymm13, ymm8 # 14002f7dd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002f7e2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7e8
    vpaddd	ymm2, ymm15, ymm2 # 14002f7ed
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002f7f1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7f7
    vpaddd	ymm3, ymm15, ymm3 # 14002f7fc
    vpsrlw	ymm13, ymm12, 0x8 # 14002f800
    vpand	ymm13, ymm13, ymm8 # 14002f806
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002f80b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f811
    vpaddd	ymm2, ymm15, ymm2 # 14002f816
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002f81a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f820
    vpaddd	ymm3, ymm15, ymm3 # 14002f825
    vpsrlw	ymm13, ymm12, 0xc # 14002f829
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002f82f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f835
    vpaddd	ymm2, ymm15, ymm2 # 14002f83a
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002f83e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f844
    vpaddd	ymm3, ymm15, ymm3 # 14002f849
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002f84d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002f855
    vpsubd	ymm2, ymm2, ymm14 # 14002f85b
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002f860
    vcvtdq2ps	ymm2, ymm2 # 14002f866
    vmulps	ymm2, ymm14, ymm2 # 14002f86a
    vmulps	ymm2, ymm11, ymm2 # 14002f86e
    vaddps	ymm0, ymm0, ymm2 # 14002f872
    add	rdx, 0x48 # 14002f876
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002f87a
    vpsubd	ymm3, ymm3, ymm14 # 14002f880
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002f885
    vcvtdq2ps	ymm3, ymm3 # 14002f88b
    vmulps	ymm3, ymm14, ymm3 # 14002f88f
    vmulps	ymm3, ymm11, ymm3 # 14002f893
    vaddps	ymm1, ymm1, ymm3 # 14002f897
    add	rax, 0x48 # 14002f89b
    add	rcx, 0xa0 # 14002f89f
    dec	r8 # 14002f8a6
    jne .Ldirect2 # 14002f8a9
# LLVM-MCA-END direct2
# LLVM-MCA-BEGIN direct4
.Ldirect4:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002f9a0
    vpand	ymm13, ymm11, ymm8 # 14002f9a4
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002f9a9
    vpmaddwd	ymm4, ymm13, ymm14 # 14002f9ae
    vpbroadcastd	ymm14, dword ptr [r10] # 14002f9b3
    vpmaddwd	ymm5, ymm13, ymm14 # 14002f9b8
    vpbroadcastd	ymm14, dword ptr [rax] # 14002f9bd
    vpmaddwd	ymm6, ymm13, ymm14 # 14002f9c2
    vpbroadcastd	ymm14, dword ptr [r11] # 14002f9c7
    vpmaddwd	ymm7, ymm13, ymm14 # 14002f9cc
    vpsrlw	ymm13, ymm11, 0x4 # 14002f9d1
    vpand	ymm13, ymm13, ymm8 # 14002f9d7
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002f9dc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f9e2
    vpaddd	ymm4, ymm15, ymm4 # 14002f9e7
    vpbroadcastd	ymm14, dword ptr [r10 + 0x4] # 14002f9eb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f9f1
    vpaddd	ymm5, ymm15, ymm5 # 14002f9f6
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002f9fa
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa00
    vpaddd	ymm6, ymm15, ymm6 # 14002fa05
    vpbroadcastd	ymm14, dword ptr [r11 + 0x4] # 14002fa09
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa0f
    vpaddd	ymm7, ymm15, ymm7 # 14002fa14
    vpsrlw	ymm13, ymm11, 0x8 # 14002fa18
    vpand	ymm13, ymm13, ymm8 # 14002fa1e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002fa23
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa29
    vpaddd	ymm4, ymm15, ymm4 # 14002fa2e
    vpbroadcastd	ymm14, dword ptr [r10 + 0x8] # 14002fa32
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa38
    vpaddd	ymm5, ymm15, ymm5 # 14002fa3d
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002fa41
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa47
    vpaddd	ymm6, ymm15, ymm6 # 14002fa4c
    vpbroadcastd	ymm14, dword ptr [r11 + 0x8] # 14002fa50
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa56
    vpaddd	ymm7, ymm15, ymm7 # 14002fa5b
    vpsrlw	ymm13, ymm11, 0xc # 14002fa5f
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002fa65
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa6b
    vpaddd	ymm4, ymm15, ymm4 # 14002fa70
    vpbroadcastd	ymm14, dword ptr [r10 + 0xc] # 14002fa74
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa7a
    vpaddd	ymm5, ymm15, ymm5 # 14002fa7f
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002fa83
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa89
    vpaddd	ymm6, ymm15, ymm6 # 14002fa8e
    vpbroadcastd	ymm14, dword ptr [r11 + 0xc] # 14002fa92
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa98
    vpaddd	ymm7, ymm15, ymm7 # 14002fa9d
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002faa1
    vpand	ymm13, ymm12, ymm8 # 14002faa6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002faab
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fab1
    vpaddd	ymm4, ymm15, ymm4 # 14002fab6
    vpbroadcastd	ymm14, dword ptr [r10 + 0x10] # 14002faba
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fac0
    vpaddd	ymm5, ymm15, ymm5 # 14002fac5
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002fac9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002facf
    vpaddd	ymm6, ymm15, ymm6 # 14002fad4
    vpbroadcastd	ymm14, dword ptr [r11 + 0x10] # 14002fad8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fade
    vpaddd	ymm7, ymm15, ymm7 # 14002fae3
    vpsrlw	ymm13, ymm12, 0x4 # 14002fae7
    vpand	ymm13, ymm13, ymm8 # 14002faed
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002faf2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002faf8
    vpaddd	ymm4, ymm15, ymm4 # 14002fafd
    vpbroadcastd	ymm14, dword ptr [r10 + 0x14] # 14002fb01
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb07
    vpaddd	ymm5, ymm15, ymm5 # 14002fb0c
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002fb10
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb16
    vpaddd	ymm6, ymm15, ymm6 # 14002fb1b
    vpbroadcastd	ymm14, dword ptr [r11 + 0x14] # 14002fb1f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb25
    vpaddd	ymm7, ymm15, ymm7 # 14002fb2a
    vpsrlw	ymm13, ymm12, 0x8 # 14002fb2e
    vpand	ymm13, ymm13, ymm8 # 14002fb34
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002fb39
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb3f
    vpaddd	ymm4, ymm15, ymm4 # 14002fb44
    vpbroadcastd	ymm14, dword ptr [r10 + 0x18] # 14002fb48
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb4e
    vpaddd	ymm5, ymm15, ymm5 # 14002fb53
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002fb57
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb5d
    vpaddd	ymm6, ymm15, ymm6 # 14002fb62
    vpbroadcastd	ymm14, dword ptr [r11 + 0x18] # 14002fb66
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb6c
    vpaddd	ymm7, ymm15, ymm7 # 14002fb71
    vpsrlw	ymm13, ymm12, 0xc # 14002fb75
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002fb7b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb81
    vpaddd	ymm4, ymm15, ymm4 # 14002fb86
    vpbroadcastd	ymm14, dword ptr [r10 + 0x1c] # 14002fb8a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb90
    vpaddd	ymm5, ymm15, ymm5 # 14002fb95
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002fb99
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb9f
    vpaddd	ymm6, ymm15, ymm6 # 14002fba4
    vpbroadcastd	ymm14, dword ptr [r11 + 0x1c] # 14002fba8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fbae
    vpaddd	ymm7, ymm15, ymm7 # 14002fbb3
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002fbb7
    vpand	ymm13, ymm11, ymm8 # 14002fbbc
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002fbc1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fbc7
    vpaddd	ymm4, ymm15, ymm4 # 14002fbcc
    vpbroadcastd	ymm14, dword ptr [r10 + 0x20] # 14002fbd0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fbd6
    vpaddd	ymm5, ymm15, ymm5 # 14002fbdb
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002fbdf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fbe5
    vpaddd	ymm6, ymm15, ymm6 # 14002fbea
    vpbroadcastd	ymm14, dword ptr [r11 + 0x20] # 14002fbee
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fbf4
    vpaddd	ymm7, ymm15, ymm7 # 14002fbf9
    vpsrlw	ymm13, ymm11, 0x4 # 14002fbfd
    vpand	ymm13, ymm13, ymm8 # 14002fc03
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002fc08
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fc0e
    vpaddd	ymm4, ymm15, ymm4 # 14002fc13
    vpbroadcastd	ymm14, dword ptr [r10 + 0x24] # 14002fc17
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fc1d
    vpaddd	ymm5, ymm15, ymm5 # 14002fc22
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002fc26
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fc2c
    vpaddd	ymm6, ymm15, ymm6 # 14002fc31
    vpbroadcastd	ymm14, dword ptr [r11 + 0x24] # 14002fc35
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fc3b
    vpaddd	ymm7, ymm15, ymm7 # 14002fc40
    vpsrlw	ymm13, ymm11, 0x8 # 14002fc44
    vpand	ymm13, ymm13, ymm8 # 14002fc4a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002fc4f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fc55
    vpaddd	ymm4, ymm15, ymm4 # 14002fc5a
    vpbroadcastd	ymm14, dword ptr [r10 + 0x28] # 14002fc5e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fc64
    vpaddd	ymm5, ymm15, ymm5 # 14002fc69
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002fc6d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fc73
    vpaddd	ymm6, ymm15, ymm6 # 14002fc78
    vpbroadcastd	ymm14, dword ptr [r11 + 0x28] # 14002fc7c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fc82
    vpaddd	ymm7, ymm15, ymm7 # 14002fc87
    vpsrlw	ymm13, ymm11, 0xc # 14002fc8b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002fc91
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fc97
    vpaddd	ymm4, ymm15, ymm4 # 14002fc9c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x2c] # 14002fca0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fca6
    vpaddd	ymm5, ymm15, ymm5 # 14002fcab
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002fcaf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fcb5
    vpaddd	ymm6, ymm15, ymm6 # 14002fcba
    vpbroadcastd	ymm14, dword ptr [r11 + 0x2c] # 14002fcbe
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fcc4
    vpaddd	ymm7, ymm15, ymm7 # 14002fcc9
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002fccd
    vpand	ymm13, ymm12, ymm8 # 14002fcd2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002fcd7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fcdd
    vpaddd	ymm4, ymm15, ymm4 # 14002fce2
    vpbroadcastd	ymm14, dword ptr [r10 + 0x30] # 14002fce6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fcec
    vpaddd	ymm5, ymm15, ymm5 # 14002fcf1
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002fcf5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fcfb
    vpaddd	ymm6, ymm15, ymm6 # 14002fd00
    vpbroadcastd	ymm14, dword ptr [r11 + 0x30] # 14002fd04
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fd0a
    vpaddd	ymm7, ymm15, ymm7 # 14002fd0f
    vpsrlw	ymm13, ymm12, 0x4 # 14002fd13
    vpand	ymm13, ymm13, ymm8 # 14002fd19
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002fd1e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fd24
    vpaddd	ymm4, ymm15, ymm4 # 14002fd29
    vpbroadcastd	ymm14, dword ptr [r10 + 0x34] # 14002fd2d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fd33
    vpaddd	ymm5, ymm15, ymm5 # 14002fd38
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002fd3c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fd42
    vpaddd	ymm6, ymm15, ymm6 # 14002fd47
    vpbroadcastd	ymm14, dword ptr [r11 + 0x34] # 14002fd4b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fd51
    vpaddd	ymm7, ymm15, ymm7 # 14002fd56
    vpsrlw	ymm13, ymm12, 0x8 # 14002fd5a
    vpand	ymm13, ymm13, ymm8 # 14002fd60
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002fd65
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fd6b
    vpaddd	ymm4, ymm15, ymm4 # 14002fd70
    vpbroadcastd	ymm14, dword ptr [r10 + 0x38] # 14002fd74
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fd7a
    vpaddd	ymm5, ymm15, ymm5 # 14002fd7f
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002fd83
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fd89
    vpaddd	ymm6, ymm15, ymm6 # 14002fd8e
    vpbroadcastd	ymm14, dword ptr [r11 + 0x38] # 14002fd92
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fd98
    vpaddd	ymm7, ymm15, ymm7 # 14002fd9d
    vpsrlw	ymm13, ymm12, 0xc # 14002fda1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002fda7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fdad
    vpaddd	ymm4, ymm15, ymm4 # 14002fdb2
    vpbroadcastd	ymm14, dword ptr [r10 + 0x3c] # 14002fdb6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fdbc
    vpaddd	ymm5, ymm15, ymm5 # 14002fdc1
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002fdc5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fdcb
    vpaddd	ymm6, ymm15, ymm6 # 14002fdd0
    vpbroadcastd	ymm14, dword ptr [r11 + 0x3c] # 14002fdd4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fdda
    vpaddd	ymm7, ymm15, ymm7 # 14002fddf
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002fde3
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002fdeb
    vpsubd	ymm4, ymm4, ymm14 # 14002fdf1
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002fdf6
    vcvtdq2ps	ymm4, ymm4 # 14002fdfc
    vmulps	ymm4, ymm14, ymm4 # 14002fe00
    vmulps	ymm4, ymm11, ymm4 # 14002fe04
    vaddps	ymm0, ymm0, ymm4 # 14002fe08
    add	rdx, 0x48 # 14002fe0c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x40] # 14002fe10
    vpsubd	ymm5, ymm5, ymm14 # 14002fe16
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 14002fe1b
    vcvtdq2ps	ymm5, ymm5 # 14002fe21
    vmulps	ymm5, ymm14, ymm5 # 14002fe25
    vmulps	ymm5, ymm11, ymm5 # 14002fe29
    vaddps	ymm1, ymm1, ymm5 # 14002fe2d
    add	r10, 0x48 # 14002fe31
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002fe35
    vpsubd	ymm6, ymm6, ymm14 # 14002fe3b
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002fe40
    vcvtdq2ps	ymm6, ymm6 # 14002fe46
    vmulps	ymm6, ymm14, ymm6 # 14002fe4a
    vmulps	ymm6, ymm11, ymm6 # 14002fe4e
    vaddps	ymm2, ymm2, ymm6 # 14002fe52
    add	rax, 0x48 # 14002fe56
    vpbroadcastd	ymm14, dword ptr [r11 + 0x40] # 14002fe5a
    vpsubd	ymm7, ymm7, ymm14 # 14002fe60
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 14002fe65
    vcvtdq2ps	ymm7, ymm7 # 14002fe6b
    vmulps	ymm7, ymm14, ymm7 # 14002fe6f
    vmulps	ymm7, ymm11, ymm7 # 14002fe73
    vaddps	ymm3, ymm3, ymm7 # 14002fe77
    add	r11, 0x48 # 14002fe7b
    add	rcx, 0xa0 # 14002fe7f
    dec	r8 # 14002fe86
    jne .Ldirect4 # 14002fe89
# LLVM-MCA-END direct4
# LLVM-MCA-BEGIN pipe1
.Lpipe1:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002db40
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002db44
    vpand	ymm13, ymm11, ymm8 # 14002db49
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002db4e
    vpmaddwd	ymm1, ymm13, ymm14 # 14002db53
    vpsrlw	ymm13, ymm11, 0x4 # 14002db58
    vpand	ymm13, ymm13, ymm8 # 14002db5e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002db63
    vpmaddwd	ymm2, ymm13, ymm14 # 14002db69
    vpsrlw	ymm13, ymm11, 0x8 # 14002db6e
    vpand	ymm13, ymm13, ymm8 # 14002db74
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002db79
    vpmaddwd	ymm3, ymm13, ymm14 # 14002db7f
    vpsrlw	ymm13, ymm11, 0xc # 14002db84
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002db8a
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002db8f
    vpmaddwd	ymm4, ymm13, ymm14 # 14002db95
    vpand	ymm13, ymm12, ymm8 # 14002db9a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002db9f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dba5
    vpsrlw	ymm13, ymm12, 0x4 # 14002dbaa
    vpand	ymm13, ymm13, ymm8 # 14002dbb0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002dbb5
    vpaddd	ymm1, ymm15, ymm1 # 14002dbbb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dbbf
    vpsrlw	ymm13, ymm12, 0x8 # 14002dbc4
    vpand	ymm13, ymm13, ymm8 # 14002dbca
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002dbcf
    vpaddd	ymm2, ymm15, ymm2 # 14002dbd5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dbd9
    vpsrlw	ymm13, ymm12, 0xc # 14002dbde
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002dbe4
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002dbe9
    vpaddd	ymm3, ymm15, ymm3 # 14002dbef
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dbf3
    vpand	ymm13, ymm11, ymm8 # 14002dbf8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002dbfd
    vpaddd	ymm4, ymm15, ymm4 # 14002dc03
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc07
    vpsrlw	ymm13, ymm11, 0x4 # 14002dc0c
    vpand	ymm13, ymm13, ymm8 # 14002dc12
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002dc17
    vpaddd	ymm1, ymm15, ymm1 # 14002dc1d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc21
    vpsrlw	ymm13, ymm11, 0x8 # 14002dc26
    vpand	ymm13, ymm13, ymm8 # 14002dc2c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002dc31
    vpaddd	ymm2, ymm15, ymm2 # 14002dc37
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc3b
    vpsrlw	ymm13, ymm11, 0xc # 14002dc40
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002dc46
    vpaddd	ymm3, ymm15, ymm3 # 14002dc4c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc50
    vpand	ymm13, ymm12, ymm8 # 14002dc55
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002dc5a
    vpaddd	ymm4, ymm15, ymm4 # 14002dc60
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc64
    vpsrlw	ymm13, ymm12, 0x4 # 14002dc69
    vpand	ymm13, ymm13, ymm8 # 14002dc6f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002dc74
    vpaddd	ymm1, ymm15, ymm1 # 14002dc7a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc7e
    vpsrlw	ymm13, ymm12, 0x8 # 14002dc83
    vpand	ymm13, ymm13, ymm8 # 14002dc89
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002dc8e
    vpaddd	ymm2, ymm15, ymm2 # 14002dc94
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc98
    vpsrlw	ymm13, ymm12, 0xc # 14002dc9d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002dca3
    vpaddd	ymm3, ymm15, ymm3 # 14002dca9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dcad
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002dcb2
    vpaddd	ymm4, ymm15, ymm4 # 14002dcba
    vpaddd	ymm1, ymm1, ymm2 # 14002dcbe
    vpaddd	ymm1, ymm1, ymm3 # 14002dcc2
    vpaddd	ymm1, ymm1, ymm4 # 14002dcc6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002dcca
    vpsubd	ymm1, ymm1, ymm14 # 14002dcd0
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002dcd5
    vcvtdq2ps	ymm1, ymm1 # 14002dcdb
    vmulps	ymm1, ymm14, ymm1 # 14002dcdf
    vmulps	ymm1, ymm11, ymm1 # 14002dce3
    vaddps	ymm0, ymm0, ymm1 # 14002dce7
    add	rdx, 0x48 # 14002dceb
    add	rcx, 0xa0 # 14002dcef
    dec	r8 # 14002dcf6
    jne .Lpipe1 # 14002dcf9
# LLVM-MCA-END pipe1
# LLVM-MCA-BEGIN pipe2
.Lpipe2:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002dde0
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002dde4
    vpand	ymm13, ymm11, ymm8 # 14002dde9
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002ddee
    vpmaddwd	ymm2, ymm13, ymm14 # 14002ddf3
    vpbroadcastd	ymm14, dword ptr [rax] # 14002ddf8
    vpmaddwd	ymm4, ymm13, ymm14 # 14002ddfd
    vpsrlw	ymm13, ymm11, 0x4 # 14002de02
    vpand	ymm13, ymm13, ymm8 # 14002de08
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002de0d
    vpmaddwd	ymm3, ymm13, ymm14 # 14002de13
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002de18
    vpmaddwd	ymm5, ymm13, ymm14 # 14002de1e
    vpsrlw	ymm13, ymm11, 0x8 # 14002de23
    vpand	ymm13, ymm13, ymm8 # 14002de29
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002de2e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002de34
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002de39
    vpaddd	ymm2, ymm15, ymm2 # 14002de3f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002de43
    vpsrlw	ymm13, ymm11, 0xc # 14002de48
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002de4e
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002de53
    vpaddd	ymm4, ymm15, ymm4 # 14002de59
    vpmaddwd	ymm15, ymm13, ymm14 # 14002de5d
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002de62
    vpaddd	ymm3, ymm15, ymm3 # 14002de68
    vpmaddwd	ymm15, ymm13, ymm14 # 14002de6c
    vpand	ymm13, ymm12, ymm8 # 14002de71
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002de76
    vpaddd	ymm5, ymm15, ymm5 # 14002de7c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002de80
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002de85
    vpaddd	ymm2, ymm15, ymm2 # 14002de8b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002de8f
    vpsrlw	ymm13, ymm12, 0x4 # 14002de94
    vpand	ymm13, ymm13, ymm8 # 14002de9a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002de9f
    vpaddd	ymm4, ymm15, ymm4 # 14002dea5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dea9
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002deae
    vpaddd	ymm3, ymm15, ymm3 # 14002deb4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002deb8
    vpsrlw	ymm13, ymm12, 0x8 # 14002debd
    vpand	ymm13, ymm13, ymm8 # 14002dec3
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002dec8
    vpaddd	ymm5, ymm15, ymm5 # 14002dece
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ded2
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002ded7
    vpaddd	ymm2, ymm15, ymm2 # 14002dedd
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dee1
    vpsrlw	ymm13, ymm12, 0xc # 14002dee6
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002deec
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002def1
    vpaddd	ymm4, ymm15, ymm4 # 14002def7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002defb
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002df00
    vpaddd	ymm3, ymm15, ymm3 # 14002df06
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df0a
    vpand	ymm13, ymm11, ymm8 # 14002df0f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002df14
    vpaddd	ymm5, ymm15, ymm5 # 14002df1a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df1e
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002df23
    vpaddd	ymm2, ymm15, ymm2 # 14002df29
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df2d
    vpsrlw	ymm13, ymm11, 0x4 # 14002df32
    vpand	ymm13, ymm13, ymm8 # 14002df38
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002df3d
    vpaddd	ymm4, ymm15, ymm4 # 14002df43
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df47
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002df4c
    vpaddd	ymm3, ymm15, ymm3 # 14002df52
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df56
    vpsrlw	ymm13, ymm11, 0x8 # 14002df5b
    vpand	ymm13, ymm13, ymm8 # 14002df61
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002df66
    vpaddd	ymm5, ymm15, ymm5 # 14002df6c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df70
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002df75
    vpaddd	ymm2, ymm15, ymm2 # 14002df7b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df7f
    vpsrlw	ymm13, ymm11, 0xc # 14002df84
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002df8a
    vpaddd	ymm4, ymm15, ymm4 # 14002df90
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df94
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002df99
    vpaddd	ymm3, ymm15, ymm3 # 14002df9f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dfa3
    vpand	ymm13, ymm12, ymm8 # 14002dfa8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002dfad
    vpaddd	ymm5, ymm15, ymm5 # 14002dfb3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dfb7
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002dfbc
    vpaddd	ymm2, ymm15, ymm2 # 14002dfc2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dfc6
    vpsrlw	ymm13, ymm12, 0x4 # 14002dfcb
    vpand	ymm13, ymm13, ymm8 # 14002dfd1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002dfd6
    vpaddd	ymm4, ymm15, ymm4 # 14002dfdc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dfe0
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002dfe5
    vpaddd	ymm3, ymm15, ymm3 # 14002dfeb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dfef
    vpsrlw	ymm13, ymm12, 0x8 # 14002dff4
    vpand	ymm13, ymm13, ymm8 # 14002dffa
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002dfff
    vpaddd	ymm5, ymm15, ymm5 # 14002e005
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e009
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002e00e
    vpaddd	ymm2, ymm15, ymm2 # 14002e014
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e018
    vpsrlw	ymm13, ymm12, 0xc # 14002e01d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002e023
    vpaddd	ymm4, ymm15, ymm4 # 14002e029
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e02d
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002e032
    vpaddd	ymm3, ymm15, ymm3 # 14002e038
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e03c
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002e041
    vpaddd	ymm5, ymm15, ymm5 # 14002e049
    vpaddd	ymm2, ymm2, ymm3 # 14002e04d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002e051
    vpsubd	ymm2, ymm2, ymm14 # 14002e057
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002e05c
    vcvtdq2ps	ymm2, ymm2 # 14002e062
    vmulps	ymm2, ymm14, ymm2 # 14002e066
    vmulps	ymm2, ymm11, ymm2 # 14002e06a
    vaddps	ymm0, ymm0, ymm2 # 14002e06e
    add	rdx, 0x48 # 14002e072
    vpaddd	ymm4, ymm4, ymm5 # 14002e076
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002e07a
    vpsubd	ymm4, ymm4, ymm14 # 14002e080
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002e085
    vcvtdq2ps	ymm4, ymm4 # 14002e08b
    vmulps	ymm4, ymm14, ymm4 # 14002e08f
    vmulps	ymm4, ymm11, ymm4 # 14002e093
    vaddps	ymm1, ymm1, ymm4 # 14002e097
    add	rax, 0x48 # 14002e09b
    add	rcx, 0xa0 # 14002e09f
    dec	r8 # 14002e0a6
    jne .Lpipe2 # 14002e0a9
# LLVM-MCA-END pipe2
# LLVM-MCA-BEGIN pipe4
.Lpipe4:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002e1a0
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002e1a4
    vpand	ymm13, ymm11, ymm8 # 14002e1a9
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002e1ae
    vpmaddwd	ymm4, ymm13, ymm14 # 14002e1b3
    vpbroadcastd	ymm14, dword ptr [r10] # 14002e1b8
    vpmaddwd	ymm5, ymm13, ymm14 # 14002e1bd
    vpbroadcastd	ymm14, dword ptr [rax] # 14002e1c2
    vpmaddwd	ymm6, ymm13, ymm14 # 14002e1c7
    vpbroadcastd	ymm14, dword ptr [r11] # 14002e1cc
    vpmaddwd	ymm7, ymm13, ymm14 # 14002e1d1
    vpsrlw	ymm13, ymm11, 0x4 # 14002e1d6
    vpand	ymm13, ymm13, ymm8 # 14002e1dc
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002e1e1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e1e7
    vpbroadcastd	ymm14, dword ptr [r10 + 0x4] # 14002e1ec
    vpaddd	ymm4, ymm15, ymm4 # 14002e1f2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e1f6
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002e1fb
    vpaddd	ymm5, ymm15, ymm5 # 14002e201
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e205
    vpbroadcastd	ymm14, dword ptr [r11 + 0x4] # 14002e20a
    vpaddd	ymm6, ymm15, ymm6 # 14002e210
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e214
    vpsrlw	ymm13, ymm11, 0x8 # 14002e219
    vpand	ymm13, ymm13, ymm8 # 14002e21f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002e224
    vpaddd	ymm7, ymm15, ymm7 # 14002e22a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e22e
    vpbroadcastd	ymm14, dword ptr [r10 + 0x8] # 14002e233
    vpaddd	ymm4, ymm15, ymm4 # 14002e239
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e23d
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002e242
    vpaddd	ymm5, ymm15, ymm5 # 14002e248
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e24c
    vpbroadcastd	ymm14, dword ptr [r11 + 0x8] # 14002e251
    vpaddd	ymm6, ymm15, ymm6 # 14002e257
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e25b
    vpsrlw	ymm13, ymm11, 0xc # 14002e260
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002e266
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002e26b
    vpaddd	ymm7, ymm15, ymm7 # 14002e271
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e275
    vpbroadcastd	ymm14, dword ptr [r10 + 0xc] # 14002e27a
    vpaddd	ymm4, ymm15, ymm4 # 14002e280
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e284
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002e289
    vpaddd	ymm5, ymm15, ymm5 # 14002e28f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e293
    vpbroadcastd	ymm14, dword ptr [r11 + 0xc] # 14002e298
    vpaddd	ymm6, ymm15, ymm6 # 14002e29e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2a2
    vpand	ymm13, ymm12, ymm8 # 14002e2a7
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002e2ac
    vpaddd	ymm7, ymm15, ymm7 # 14002e2b2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2b6
    vpbroadcastd	ymm14, dword ptr [r10 + 0x10] # 14002e2bb
    vpaddd	ymm4, ymm15, ymm4 # 14002e2c1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2c5
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002e2ca
    vpaddd	ymm5, ymm15, ymm5 # 14002e2d0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2d4
    vpbroadcastd	ymm14, dword ptr [r11 + 0x10] # 14002e2d9
    vpaddd	ymm6, ymm15, ymm6 # 14002e2df
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2e3
    vpsrlw	ymm13, ymm12, 0x4 # 14002e2e8
    vpand	ymm13, ymm13, ymm8 # 14002e2ee
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002e2f3
    vpaddd	ymm7, ymm15, ymm7 # 14002e2f9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2fd
    vpbroadcastd	ymm14, dword ptr [r10 + 0x14] # 14002e302
    vpaddd	ymm4, ymm15, ymm4 # 14002e308
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e30c
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002e311
    vpaddd	ymm5, ymm15, ymm5 # 14002e317
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e31b
    vpbroadcastd	ymm14, dword ptr [r11 + 0x14] # 14002e320
    vpaddd	ymm6, ymm15, ymm6 # 14002e326
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e32a
    vpsrlw	ymm13, ymm12, 0x8 # 14002e32f
    vpand	ymm13, ymm13, ymm8 # 14002e335
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002e33a
    vpaddd	ymm7, ymm15, ymm7 # 14002e340
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e344
    vpbroadcastd	ymm14, dword ptr [r10 + 0x18] # 14002e349
    vpaddd	ymm4, ymm15, ymm4 # 14002e34f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e353
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002e358
    vpaddd	ymm5, ymm15, ymm5 # 14002e35e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e362
    vpbroadcastd	ymm14, dword ptr [r11 + 0x18] # 14002e367
    vpaddd	ymm6, ymm15, ymm6 # 14002e36d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e371
    vpsrlw	ymm13, ymm12, 0xc # 14002e376
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002e37c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002e381
    vpaddd	ymm7, ymm15, ymm7 # 14002e387
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e38b
    vpbroadcastd	ymm14, dword ptr [r10 + 0x1c] # 14002e390
    vpaddd	ymm4, ymm15, ymm4 # 14002e396
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e39a
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002e39f
    vpaddd	ymm5, ymm15, ymm5 # 14002e3a5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e3a9
    vpbroadcastd	ymm14, dword ptr [r11 + 0x1c] # 14002e3ae
    vpaddd	ymm6, ymm15, ymm6 # 14002e3b4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e3b8
    vpand	ymm13, ymm11, ymm8 # 14002e3bd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002e3c2
    vpaddd	ymm7, ymm15, ymm7 # 14002e3c8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e3cc
    vpbroadcastd	ymm14, dword ptr [r10 + 0x20] # 14002e3d1
    vpaddd	ymm4, ymm15, ymm4 # 14002e3d7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e3db
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002e3e0
    vpaddd	ymm5, ymm15, ymm5 # 14002e3e6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e3ea
    vpbroadcastd	ymm14, dword ptr [r11 + 0x20] # 14002e3ef
    vpaddd	ymm6, ymm15, ymm6 # 14002e3f5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e3f9
    vpsrlw	ymm13, ymm11, 0x4 # 14002e3fe
    vpand	ymm13, ymm13, ymm8 # 14002e404
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002e409
    vpaddd	ymm7, ymm15, ymm7 # 14002e40f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e413
    vpbroadcastd	ymm14, dword ptr [r10 + 0x24] # 14002e418
    vpaddd	ymm4, ymm15, ymm4 # 14002e41e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e422
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002e427
    vpaddd	ymm5, ymm15, ymm5 # 14002e42d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e431
    vpbroadcastd	ymm14, dword ptr [r11 + 0x24] # 14002e436
    vpaddd	ymm6, ymm15, ymm6 # 14002e43c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e440
    vpsrlw	ymm13, ymm11, 0x8 # 14002e445
    vpand	ymm13, ymm13, ymm8 # 14002e44b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002e450
    vpaddd	ymm7, ymm15, ymm7 # 14002e456
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e45a
    vpbroadcastd	ymm14, dword ptr [r10 + 0x28] # 14002e45f
    vpaddd	ymm4, ymm15, ymm4 # 14002e465
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e469
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002e46e
    vpaddd	ymm5, ymm15, ymm5 # 14002e474
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e478
    vpbroadcastd	ymm14, dword ptr [r11 + 0x28] # 14002e47d
    vpaddd	ymm6, ymm15, ymm6 # 14002e483
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e487
    vpsrlw	ymm13, ymm11, 0xc # 14002e48c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002e492
    vpaddd	ymm7, ymm15, ymm7 # 14002e498
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e49c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x2c] # 14002e4a1
    vpaddd	ymm4, ymm15, ymm4 # 14002e4a7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e4ab
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002e4b0
    vpaddd	ymm5, ymm15, ymm5 # 14002e4b6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e4ba
    vpbroadcastd	ymm14, dword ptr [r11 + 0x2c] # 14002e4bf
    vpaddd	ymm6, ymm15, ymm6 # 14002e4c5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e4c9
    vpand	ymm13, ymm12, ymm8 # 14002e4ce
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002e4d3
    vpaddd	ymm7, ymm15, ymm7 # 14002e4d9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e4dd
    vpbroadcastd	ymm14, dword ptr [r10 + 0x30] # 14002e4e2
    vpaddd	ymm4, ymm15, ymm4 # 14002e4e8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e4ec
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002e4f1
    vpaddd	ymm5, ymm15, ymm5 # 14002e4f7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e4fb
    vpbroadcastd	ymm14, dword ptr [r11 + 0x30] # 14002e500
    vpaddd	ymm6, ymm15, ymm6 # 14002e506
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e50a
    vpsrlw	ymm13, ymm12, 0x4 # 14002e50f
    vpand	ymm13, ymm13, ymm8 # 14002e515
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002e51a
    vpaddd	ymm7, ymm15, ymm7 # 14002e520
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e524
    vpbroadcastd	ymm14, dword ptr [r10 + 0x34] # 14002e529
    vpaddd	ymm4, ymm15, ymm4 # 14002e52f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e533
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002e538
    vpaddd	ymm5, ymm15, ymm5 # 14002e53e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e542
    vpbroadcastd	ymm14, dword ptr [r11 + 0x34] # 14002e547
    vpaddd	ymm6, ymm15, ymm6 # 14002e54d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e551
    vpsrlw	ymm13, ymm12, 0x8 # 14002e556
    vpand	ymm13, ymm13, ymm8 # 14002e55c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002e561
    vpaddd	ymm7, ymm15, ymm7 # 14002e567
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e56b
    vpbroadcastd	ymm14, dword ptr [r10 + 0x38] # 14002e570
    vpaddd	ymm4, ymm15, ymm4 # 14002e576
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e57a
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002e57f
    vpaddd	ymm5, ymm15, ymm5 # 14002e585
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e589
    vpbroadcastd	ymm14, dword ptr [r11 + 0x38] # 14002e58e
    vpaddd	ymm6, ymm15, ymm6 # 14002e594
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e598
    vpsrlw	ymm13, ymm12, 0xc # 14002e59d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002e5a3
    vpaddd	ymm7, ymm15, ymm7 # 14002e5a9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e5ad
    vpbroadcastd	ymm14, dword ptr [r10 + 0x3c] # 14002e5b2
    vpaddd	ymm4, ymm15, ymm4 # 14002e5b8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e5bc
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002e5c1
    vpaddd	ymm5, ymm15, ymm5 # 14002e5c7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e5cb
    vpbroadcastd	ymm14, dword ptr [r11 + 0x3c] # 14002e5d0
    vpaddd	ymm6, ymm15, ymm6 # 14002e5d6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e5da
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002e5df
    vpaddd	ymm7, ymm15, ymm7 # 14002e5e7
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002e5eb
    vpsubd	ymm4, ymm4, ymm14 # 14002e5f1
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002e5f6
    vcvtdq2ps	ymm4, ymm4 # 14002e5fc
    vmulps	ymm4, ymm14, ymm4 # 14002e600
    vmulps	ymm4, ymm11, ymm4 # 14002e604
    vaddps	ymm0, ymm0, ymm4 # 14002e608
    add	rdx, 0x48 # 14002e60c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x40] # 14002e610
    vpsubd	ymm5, ymm5, ymm14 # 14002e616
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 14002e61b
    vcvtdq2ps	ymm5, ymm5 # 14002e621
    vmulps	ymm5, ymm14, ymm5 # 14002e625
    vmulps	ymm5, ymm11, ymm5 # 14002e629
    vaddps	ymm1, ymm1, ymm5 # 14002e62d
    add	r10, 0x48 # 14002e631
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002e635
    vpsubd	ymm6, ymm6, ymm14 # 14002e63b
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002e640
    vcvtdq2ps	ymm6, ymm6 # 14002e646
    vmulps	ymm6, ymm14, ymm6 # 14002e64a
    vmulps	ymm6, ymm11, ymm6 # 14002e64e
    vaddps	ymm2, ymm2, ymm6 # 14002e652
    add	rax, 0x48 # 14002e656
    vpbroadcastd	ymm14, dword ptr [r11 + 0x40] # 14002e65a
    vpsubd	ymm7, ymm7, ymm14 # 14002e660
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 14002e665
    vcvtdq2ps	ymm7, ymm7 # 14002e66b
    vmulps	ymm7, ymm14, ymm7 # 14002e66f
    vmulps	ymm7, ymm11, ymm7 # 14002e673
    vaddps	ymm3, ymm3, ymm7 # 14002e677
    add	r11, 0x48 # 14002e67b
    add	rcx, 0xa0 # 14002e67f
    dec	r8 # 14002e686
    jne .Lpipe4 # 14002e689
# LLVM-MCA-END pipe4
# LLVM-MCA-BEGIN shuffle1
.Lshuffle1:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002ff80
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002ff84
    vpand	ymm13, ymm11, ymm8 # 14002ff89
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002ff8e
    vpmaddwd	ymm1, ymm13, ymm14 # 14002ff93
    vpsrlw	ymm13, ymm11, 0x4 # 14002ff98
    vpand	ymm13, ymm13, ymm8 # 14002ff9e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002ffa3
    vpmaddwd	ymm2, ymm13, ymm14 # 14002ffa9
    vpshufb	ymm13, ymm11, ymm9 # 14002ffae
    vpand	ymm13, ymm13, ymm8 # 14002ffb3
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002ffb8
    vpmaddwd	ymm3, ymm13, ymm14 # 14002ffbe
    vpsrlw	ymm13, ymm11, 0xc # 14002ffc3
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002ffc9
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002ffce
    vpmaddwd	ymm4, ymm13, ymm14 # 14002ffd4
    vpand	ymm13, ymm12, ymm8 # 14002ffd9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002ffde
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ffe4
    vpsrlw	ymm13, ymm12, 0x4 # 14002ffe9
    vpand	ymm13, ymm13, ymm8 # 14002ffef
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002fff4
    vpaddd	ymm1, ymm15, ymm1 # 14002fffa
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fffe
    vpshufb	ymm13, ymm12, ymm9 # 140030003
    vpand	ymm13, ymm13, ymm8 # 140030008
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14003000d
    vpaddd	ymm2, ymm15, ymm2 # 140030013
    vpmaddwd	ymm15, ymm13, ymm14 # 140030017
    vpsrlw	ymm13, ymm12, 0xc # 14003001c
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 140030022
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 140030027
    vpaddd	ymm3, ymm15, ymm3 # 14003002d
    vpmaddwd	ymm15, ymm13, ymm14 # 140030031
    vpand	ymm13, ymm11, ymm8 # 140030036
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14003003b
    vpaddd	ymm4, ymm15, ymm4 # 140030041
    vpmaddwd	ymm15, ymm13, ymm14 # 140030045
    vpsrlw	ymm13, ymm11, 0x4 # 14003004a
    vpand	ymm13, ymm13, ymm8 # 140030050
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 140030055
    vpaddd	ymm1, ymm15, ymm1 # 14003005b
    vpmaddwd	ymm15, ymm13, ymm14 # 14003005f
    vpshufb	ymm13, ymm11, ymm9 # 140030064
    vpand	ymm13, ymm13, ymm8 # 140030069
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14003006e
    vpaddd	ymm2, ymm15, ymm2 # 140030074
    vpmaddwd	ymm15, ymm13, ymm14 # 140030078
    vpsrlw	ymm13, ymm11, 0xc # 14003007d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 140030083
    vpaddd	ymm3, ymm15, ymm3 # 140030089
    vpmaddwd	ymm15, ymm13, ymm14 # 14003008d
    vpand	ymm13, ymm12, ymm8 # 140030092
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 140030097
    vpaddd	ymm4, ymm15, ymm4 # 14003009d
    vpmaddwd	ymm15, ymm13, ymm14 # 1400300a1
    vpsrlw	ymm13, ymm12, 0x4 # 1400300a6
    vpand	ymm13, ymm13, ymm8 # 1400300ac
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 1400300b1
    vpaddd	ymm1, ymm15, ymm1 # 1400300b7
    vpmaddwd	ymm15, ymm13, ymm14 # 1400300bb
    vpshufb	ymm13, ymm12, ymm9 # 1400300c0
    vpand	ymm13, ymm13, ymm8 # 1400300c5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 1400300ca
    vpaddd	ymm2, ymm15, ymm2 # 1400300d0
    vpmaddwd	ymm15, ymm13, ymm14 # 1400300d4
    vpsrlw	ymm13, ymm12, 0xc # 1400300d9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 1400300df
    vpaddd	ymm3, ymm15, ymm3 # 1400300e5
    vpmaddwd	ymm15, ymm13, ymm14 # 1400300e9
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 1400300ee
    vpaddd	ymm4, ymm15, ymm4 # 1400300f6
    vpaddd	ymm1, ymm1, ymm2 # 1400300fa
    vpaddd	ymm1, ymm1, ymm3 # 1400300fe
    vpaddd	ymm1, ymm1, ymm4 # 140030102
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 140030106
    vpsubd	ymm1, ymm1, ymm14 # 14003010c
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 140030111
    vcvtdq2ps	ymm1, ymm1 # 140030117
    vmulps	ymm1, ymm14, ymm1 # 14003011b
    vmulps	ymm1, ymm11, ymm1 # 14003011f
    vaddps	ymm0, ymm0, ymm1 # 140030123
    add	rdx, 0x48 # 140030127
    add	rcx, 0xa0 # 14003012b
    dec	r8 # 140030132
    jne .Lshuffle1 # 140030135
# LLVM-MCA-END shuffle1
# LLVM-MCA-BEGIN shuffle2
.Lshuffle2:
    vmovdqu	ymm11, ymmword ptr [rcx] # 140030220
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 140030224
    vpand	ymm13, ymm11, ymm8 # 140030229
    vpbroadcastd	ymm14, dword ptr [rdx] # 14003022e
    vpmaddwd	ymm2, ymm13, ymm14 # 140030233
    vpbroadcastd	ymm14, dword ptr [rax] # 140030238
    vpmaddwd	ymm4, ymm13, ymm14 # 14003023d
    vpsrlw	ymm13, ymm11, 0x4 # 140030242
    vpand	ymm13, ymm13, ymm8 # 140030248
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14003024d
    vpmaddwd	ymm3, ymm13, ymm14 # 140030253
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 140030258
    vpmaddwd	ymm5, ymm13, ymm14 # 14003025e
    vpshufb	ymm13, ymm11, ymm9 # 140030263
    vpand	ymm13, ymm13, ymm8 # 140030268
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14003026d
    vpmaddwd	ymm15, ymm13, ymm14 # 140030273
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 140030278
    vpaddd	ymm2, ymm15, ymm2 # 14003027e
    vpmaddwd	ymm15, ymm13, ymm14 # 140030282
    vpsrlw	ymm13, ymm11, 0xc # 140030287
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14003028d
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 140030292
    vpaddd	ymm4, ymm15, ymm4 # 140030298
    vpmaddwd	ymm15, ymm13, ymm14 # 14003029c
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 1400302a1
    vpaddd	ymm3, ymm15, ymm3 # 1400302a7
    vpmaddwd	ymm15, ymm13, ymm14 # 1400302ab
    vpand	ymm13, ymm12, ymm8 # 1400302b0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 1400302b5
    vpaddd	ymm5, ymm15, ymm5 # 1400302bb
    vpmaddwd	ymm15, ymm13, ymm14 # 1400302bf
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 1400302c4
    vpaddd	ymm2, ymm15, ymm2 # 1400302ca
    vpmaddwd	ymm15, ymm13, ymm14 # 1400302ce
    vpsrlw	ymm13, ymm12, 0x4 # 1400302d3
    vpand	ymm13, ymm13, ymm8 # 1400302d9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 1400302de
    vpaddd	ymm4, ymm15, ymm4 # 1400302e4
    vpmaddwd	ymm15, ymm13, ymm14 # 1400302e8
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 1400302ed
    vpaddd	ymm3, ymm15, ymm3 # 1400302f3
    vpmaddwd	ymm15, ymm13, ymm14 # 1400302f7
    vpshufb	ymm13, ymm12, ymm9 # 1400302fc
    vpand	ymm13, ymm13, ymm8 # 140030301
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 140030306
    vpaddd	ymm5, ymm15, ymm5 # 14003030c
    vpmaddwd	ymm15, ymm13, ymm14 # 140030310
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 140030315
    vpaddd	ymm2, ymm15, ymm2 # 14003031b
    vpmaddwd	ymm15, ymm13, ymm14 # 14003031f
    vpsrlw	ymm13, ymm12, 0xc # 140030324
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14003032a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14003032f
    vpaddd	ymm4, ymm15, ymm4 # 140030335
    vpmaddwd	ymm15, ymm13, ymm14 # 140030339
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14003033e
    vpaddd	ymm3, ymm15, ymm3 # 140030344
    vpmaddwd	ymm15, ymm13, ymm14 # 140030348
    vpand	ymm13, ymm11, ymm8 # 14003034d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 140030352
    vpaddd	ymm5, ymm15, ymm5 # 140030358
    vpmaddwd	ymm15, ymm13, ymm14 # 14003035c
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 140030361
    vpaddd	ymm2, ymm15, ymm2 # 140030367
    vpmaddwd	ymm15, ymm13, ymm14 # 14003036b
    vpsrlw	ymm13, ymm11, 0x4 # 140030370
    vpand	ymm13, ymm13, ymm8 # 140030376
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14003037b
    vpaddd	ymm4, ymm15, ymm4 # 140030381
    vpmaddwd	ymm15, ymm13, ymm14 # 140030385
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14003038a
    vpaddd	ymm3, ymm15, ymm3 # 140030390
    vpmaddwd	ymm15, ymm13, ymm14 # 140030394
    vpshufb	ymm13, ymm11, ymm9 # 140030399
    vpand	ymm13, ymm13, ymm8 # 14003039e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 1400303a3
    vpaddd	ymm5, ymm15, ymm5 # 1400303a9
    vpmaddwd	ymm15, ymm13, ymm14 # 1400303ad
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 1400303b2
    vpaddd	ymm2, ymm15, ymm2 # 1400303b8
    vpmaddwd	ymm15, ymm13, ymm14 # 1400303bc
    vpsrlw	ymm13, ymm11, 0xc # 1400303c1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 1400303c7
    vpaddd	ymm4, ymm15, ymm4 # 1400303cd
    vpmaddwd	ymm15, ymm13, ymm14 # 1400303d1
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 1400303d6
    vpaddd	ymm3, ymm15, ymm3 # 1400303dc
    vpmaddwd	ymm15, ymm13, ymm14 # 1400303e0
    vpand	ymm13, ymm12, ymm8 # 1400303e5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 1400303ea
    vpaddd	ymm5, ymm15, ymm5 # 1400303f0
    vpmaddwd	ymm15, ymm13, ymm14 # 1400303f4
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 1400303f9
    vpaddd	ymm2, ymm15, ymm2 # 1400303ff
    vpmaddwd	ymm15, ymm13, ymm14 # 140030403
    vpsrlw	ymm13, ymm12, 0x4 # 140030408
    vpand	ymm13, ymm13, ymm8 # 14003040e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 140030413
    vpaddd	ymm4, ymm15, ymm4 # 140030419
    vpmaddwd	ymm15, ymm13, ymm14 # 14003041d
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 140030422
    vpaddd	ymm3, ymm15, ymm3 # 140030428
    vpmaddwd	ymm15, ymm13, ymm14 # 14003042c
    vpshufb	ymm13, ymm12, ymm9 # 140030431
    vpand	ymm13, ymm13, ymm8 # 140030436
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14003043b
    vpaddd	ymm5, ymm15, ymm5 # 140030441
    vpmaddwd	ymm15, ymm13, ymm14 # 140030445
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14003044a
    vpaddd	ymm2, ymm15, ymm2 # 140030450
    vpmaddwd	ymm15, ymm13, ymm14 # 140030454
    vpsrlw	ymm13, ymm12, 0xc # 140030459
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14003045f
    vpaddd	ymm4, ymm15, ymm4 # 140030465
    vpmaddwd	ymm15, ymm13, ymm14 # 140030469
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14003046e
    vpaddd	ymm3, ymm15, ymm3 # 140030474
    vpmaddwd	ymm15, ymm13, ymm14 # 140030478
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14003047d
    vpaddd	ymm5, ymm15, ymm5 # 140030485
    vpaddd	ymm2, ymm2, ymm3 # 140030489
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14003048d
    vpsubd	ymm2, ymm2, ymm14 # 140030493
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 140030498
    vcvtdq2ps	ymm2, ymm2 # 14003049e
    vmulps	ymm2, ymm14, ymm2 # 1400304a2
    vmulps	ymm2, ymm11, ymm2 # 1400304a6
    vaddps	ymm0, ymm0, ymm2 # 1400304aa
    add	rdx, 0x48 # 1400304ae
    vpaddd	ymm4, ymm4, ymm5 # 1400304b2
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 1400304b6
    vpsubd	ymm4, ymm4, ymm14 # 1400304bc
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 1400304c1
    vcvtdq2ps	ymm4, ymm4 # 1400304c7
    vmulps	ymm4, ymm14, ymm4 # 1400304cb
    vmulps	ymm4, ymm11, ymm4 # 1400304cf
    vaddps	ymm1, ymm1, ymm4 # 1400304d3
    add	rax, 0x48 # 1400304d7
    add	rcx, 0xa0 # 1400304db
    dec	r8 # 1400304e2
    jne .Lshuffle2 # 1400304e5
# LLVM-MCA-END shuffle2
# LLVM-MCA-BEGIN shuffle4
.Lshuffle4:
    vmovdqu	ymm11, ymmword ptr [rcx] # 1400305e0
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 1400305e4
    vpand	ymm13, ymm11, ymm8 # 1400305e9
    vpbroadcastd	ymm14, dword ptr [rdx] # 1400305ee
    vpmaddwd	ymm4, ymm13, ymm14 # 1400305f3
    vpbroadcastd	ymm14, dword ptr [r10] # 1400305f8
    vpmaddwd	ymm5, ymm13, ymm14 # 1400305fd
    vpbroadcastd	ymm14, dword ptr [rax] # 140030602
    vpmaddwd	ymm6, ymm13, ymm14 # 140030607
    vpbroadcastd	ymm14, dword ptr [r11] # 14003060c
    vpmaddwd	ymm7, ymm13, ymm14 # 140030611
    vpsrlw	ymm13, ymm11, 0x4 # 140030616
    vpand	ymm13, ymm13, ymm8 # 14003061c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 140030621
    vpmaddwd	ymm15, ymm13, ymm14 # 140030627
    vpbroadcastd	ymm14, dword ptr [r10 + 0x4] # 14003062c
    vpaddd	ymm4, ymm15, ymm4 # 140030632
    vpmaddwd	ymm15, ymm13, ymm14 # 140030636
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14003063b
    vpaddd	ymm5, ymm15, ymm5 # 140030641
    vpmaddwd	ymm15, ymm13, ymm14 # 140030645
    vpbroadcastd	ymm14, dword ptr [r11 + 0x4] # 14003064a
    vpaddd	ymm6, ymm15, ymm6 # 140030650
    vpmaddwd	ymm15, ymm13, ymm14 # 140030654
    vpshufb	ymm13, ymm11, ymm9 # 140030659
    vpand	ymm13, ymm13, ymm8 # 14003065e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 140030663
    vpaddd	ymm7, ymm15, ymm7 # 140030669
    vpmaddwd	ymm15, ymm13, ymm14 # 14003066d
    vpbroadcastd	ymm14, dword ptr [r10 + 0x8] # 140030672
    vpaddd	ymm4, ymm15, ymm4 # 140030678
    vpmaddwd	ymm15, ymm13, ymm14 # 14003067c
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 140030681
    vpaddd	ymm5, ymm15, ymm5 # 140030687
    vpmaddwd	ymm15, ymm13, ymm14 # 14003068b
    vpbroadcastd	ymm14, dword ptr [r11 + 0x8] # 140030690
    vpaddd	ymm6, ymm15, ymm6 # 140030696
    vpmaddwd	ymm15, ymm13, ymm14 # 14003069a
    vpsrlw	ymm13, ymm11, 0xc # 14003069f
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 1400306a5
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 1400306aa
    vpaddd	ymm7, ymm15, ymm7 # 1400306b0
    vpmaddwd	ymm15, ymm13, ymm14 # 1400306b4
    vpbroadcastd	ymm14, dword ptr [r10 + 0xc] # 1400306b9
    vpaddd	ymm4, ymm15, ymm4 # 1400306bf
    vpmaddwd	ymm15, ymm13, ymm14 # 1400306c3
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 1400306c8
    vpaddd	ymm5, ymm15, ymm5 # 1400306ce
    vpmaddwd	ymm15, ymm13, ymm14 # 1400306d2
    vpbroadcastd	ymm14, dword ptr [r11 + 0xc] # 1400306d7
    vpaddd	ymm6, ymm15, ymm6 # 1400306dd
    vpmaddwd	ymm15, ymm13, ymm14 # 1400306e1
    vpand	ymm13, ymm12, ymm8 # 1400306e6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 1400306eb
    vpaddd	ymm7, ymm15, ymm7 # 1400306f1
    vpmaddwd	ymm15, ymm13, ymm14 # 1400306f5
    vpbroadcastd	ymm14, dword ptr [r10 + 0x10] # 1400306fa
    vpaddd	ymm4, ymm15, ymm4 # 140030700
    vpmaddwd	ymm15, ymm13, ymm14 # 140030704
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 140030709
    vpaddd	ymm5, ymm15, ymm5 # 14003070f
    vpmaddwd	ymm15, ymm13, ymm14 # 140030713
    vpbroadcastd	ymm14, dword ptr [r11 + 0x10] # 140030718
    vpaddd	ymm6, ymm15, ymm6 # 14003071e
    vpmaddwd	ymm15, ymm13, ymm14 # 140030722
    vpsrlw	ymm13, ymm12, 0x4 # 140030727
    vpand	ymm13, ymm13, ymm8 # 14003072d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 140030732
    vpaddd	ymm7, ymm15, ymm7 # 140030738
    vpmaddwd	ymm15, ymm13, ymm14 # 14003073c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x14] # 140030741
    vpaddd	ymm4, ymm15, ymm4 # 140030747
    vpmaddwd	ymm15, ymm13, ymm14 # 14003074b
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 140030750
    vpaddd	ymm5, ymm15, ymm5 # 140030756
    vpmaddwd	ymm15, ymm13, ymm14 # 14003075a
    vpbroadcastd	ymm14, dword ptr [r11 + 0x14] # 14003075f
    vpaddd	ymm6, ymm15, ymm6 # 140030765
    vpmaddwd	ymm15, ymm13, ymm14 # 140030769
    vpshufb	ymm13, ymm12, ymm9 # 14003076e
    vpand	ymm13, ymm13, ymm8 # 140030773
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 140030778
    vpaddd	ymm7, ymm15, ymm7 # 14003077e
    vpmaddwd	ymm15, ymm13, ymm14 # 140030782
    vpbroadcastd	ymm14, dword ptr [r10 + 0x18] # 140030787
    vpaddd	ymm4, ymm15, ymm4 # 14003078d
    vpmaddwd	ymm15, ymm13, ymm14 # 140030791
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 140030796
    vpaddd	ymm5, ymm15, ymm5 # 14003079c
    vpmaddwd	ymm15, ymm13, ymm14 # 1400307a0
    vpbroadcastd	ymm14, dword ptr [r11 + 0x18] # 1400307a5
    vpaddd	ymm6, ymm15, ymm6 # 1400307ab
    vpmaddwd	ymm15, ymm13, ymm14 # 1400307af
    vpsrlw	ymm13, ymm12, 0xc # 1400307b4
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 1400307ba
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 1400307bf
    vpaddd	ymm7, ymm15, ymm7 # 1400307c5
    vpmaddwd	ymm15, ymm13, ymm14 # 1400307c9
    vpbroadcastd	ymm14, dword ptr [r10 + 0x1c] # 1400307ce
    vpaddd	ymm4, ymm15, ymm4 # 1400307d4
    vpmaddwd	ymm15, ymm13, ymm14 # 1400307d8
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 1400307dd
    vpaddd	ymm5, ymm15, ymm5 # 1400307e3
    vpmaddwd	ymm15, ymm13, ymm14 # 1400307e7
    vpbroadcastd	ymm14, dword ptr [r11 + 0x1c] # 1400307ec
    vpaddd	ymm6, ymm15, ymm6 # 1400307f2
    vpmaddwd	ymm15, ymm13, ymm14 # 1400307f6
    vpand	ymm13, ymm11, ymm8 # 1400307fb
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 140030800
    vpaddd	ymm7, ymm15, ymm7 # 140030806
    vpmaddwd	ymm15, ymm13, ymm14 # 14003080a
    vpbroadcastd	ymm14, dword ptr [r10 + 0x20] # 14003080f
    vpaddd	ymm4, ymm15, ymm4 # 140030815
    vpmaddwd	ymm15, ymm13, ymm14 # 140030819
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14003081e
    vpaddd	ymm5, ymm15, ymm5 # 140030824
    vpmaddwd	ymm15, ymm13, ymm14 # 140030828
    vpbroadcastd	ymm14, dword ptr [r11 + 0x20] # 14003082d
    vpaddd	ymm6, ymm15, ymm6 # 140030833
    vpmaddwd	ymm15, ymm13, ymm14 # 140030837
    vpsrlw	ymm13, ymm11, 0x4 # 14003083c
    vpand	ymm13, ymm13, ymm8 # 140030842
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 140030847
    vpaddd	ymm7, ymm15, ymm7 # 14003084d
    vpmaddwd	ymm15, ymm13, ymm14 # 140030851
    vpbroadcastd	ymm14, dword ptr [r10 + 0x24] # 140030856
    vpaddd	ymm4, ymm15, ymm4 # 14003085c
    vpmaddwd	ymm15, ymm13, ymm14 # 140030860
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 140030865
    vpaddd	ymm5, ymm15, ymm5 # 14003086b
    vpmaddwd	ymm15, ymm13, ymm14 # 14003086f
    vpbroadcastd	ymm14, dword ptr [r11 + 0x24] # 140030874
    vpaddd	ymm6, ymm15, ymm6 # 14003087a
    vpmaddwd	ymm15, ymm13, ymm14 # 14003087e
    vpshufb	ymm13, ymm11, ymm9 # 140030883
    vpand	ymm13, ymm13, ymm8 # 140030888
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14003088d
    vpaddd	ymm7, ymm15, ymm7 # 140030893
    vpmaddwd	ymm15, ymm13, ymm14 # 140030897
    vpbroadcastd	ymm14, dword ptr [r10 + 0x28] # 14003089c
    vpaddd	ymm4, ymm15, ymm4 # 1400308a2
    vpmaddwd	ymm15, ymm13, ymm14 # 1400308a6
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 1400308ab
    vpaddd	ymm5, ymm15, ymm5 # 1400308b1
    vpmaddwd	ymm15, ymm13, ymm14 # 1400308b5
    vpbroadcastd	ymm14, dword ptr [r11 + 0x28] # 1400308ba
    vpaddd	ymm6, ymm15, ymm6 # 1400308c0
    vpmaddwd	ymm15, ymm13, ymm14 # 1400308c4
    vpsrlw	ymm13, ymm11, 0xc # 1400308c9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 1400308cf
    vpaddd	ymm7, ymm15, ymm7 # 1400308d5
    vpmaddwd	ymm15, ymm13, ymm14 # 1400308d9
    vpbroadcastd	ymm14, dword ptr [r10 + 0x2c] # 1400308de
    vpaddd	ymm4, ymm15, ymm4 # 1400308e4
    vpmaddwd	ymm15, ymm13, ymm14 # 1400308e8
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 1400308ed
    vpaddd	ymm5, ymm15, ymm5 # 1400308f3
    vpmaddwd	ymm15, ymm13, ymm14 # 1400308f7
    vpbroadcastd	ymm14, dword ptr [r11 + 0x2c] # 1400308fc
    vpaddd	ymm6, ymm15, ymm6 # 140030902
    vpmaddwd	ymm15, ymm13, ymm14 # 140030906
    vpand	ymm13, ymm12, ymm8 # 14003090b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 140030910
    vpaddd	ymm7, ymm15, ymm7 # 140030916
    vpmaddwd	ymm15, ymm13, ymm14 # 14003091a
    vpbroadcastd	ymm14, dword ptr [r10 + 0x30] # 14003091f
    vpaddd	ymm4, ymm15, ymm4 # 140030925
    vpmaddwd	ymm15, ymm13, ymm14 # 140030929
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14003092e
    vpaddd	ymm5, ymm15, ymm5 # 140030934
    vpmaddwd	ymm15, ymm13, ymm14 # 140030938
    vpbroadcastd	ymm14, dword ptr [r11 + 0x30] # 14003093d
    vpaddd	ymm6, ymm15, ymm6 # 140030943
    vpmaddwd	ymm15, ymm13, ymm14 # 140030947
    vpsrlw	ymm13, ymm12, 0x4 # 14003094c
    vpand	ymm13, ymm13, ymm8 # 140030952
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 140030957
    vpaddd	ymm7, ymm15, ymm7 # 14003095d
    vpmaddwd	ymm15, ymm13, ymm14 # 140030961
    vpbroadcastd	ymm14, dword ptr [r10 + 0x34] # 140030966
    vpaddd	ymm4, ymm15, ymm4 # 14003096c
    vpmaddwd	ymm15, ymm13, ymm14 # 140030970
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 140030975
    vpaddd	ymm5, ymm15, ymm5 # 14003097b
    vpmaddwd	ymm15, ymm13, ymm14 # 14003097f
    vpbroadcastd	ymm14, dword ptr [r11 + 0x34] # 140030984
    vpaddd	ymm6, ymm15, ymm6 # 14003098a
    vpmaddwd	ymm15, ymm13, ymm14 # 14003098e
    vpshufb	ymm13, ymm12, ymm9 # 140030993
    vpand	ymm13, ymm13, ymm8 # 140030998
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14003099d
    vpaddd	ymm7, ymm15, ymm7 # 1400309a3
    vpmaddwd	ymm15, ymm13, ymm14 # 1400309a7
    vpbroadcastd	ymm14, dword ptr [r10 + 0x38] # 1400309ac
    vpaddd	ymm4, ymm15, ymm4 # 1400309b2
    vpmaddwd	ymm15, ymm13, ymm14 # 1400309b6
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 1400309bb
    vpaddd	ymm5, ymm15, ymm5 # 1400309c1
    vpmaddwd	ymm15, ymm13, ymm14 # 1400309c5
    vpbroadcastd	ymm14, dword ptr [r11 + 0x38] # 1400309ca
    vpaddd	ymm6, ymm15, ymm6 # 1400309d0
    vpmaddwd	ymm15, ymm13, ymm14 # 1400309d4
    vpsrlw	ymm13, ymm12, 0xc # 1400309d9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 1400309df
    vpaddd	ymm7, ymm15, ymm7 # 1400309e5
    vpmaddwd	ymm15, ymm13, ymm14 # 1400309e9
    vpbroadcastd	ymm14, dword ptr [r10 + 0x3c] # 1400309ee
    vpaddd	ymm4, ymm15, ymm4 # 1400309f4
    vpmaddwd	ymm15, ymm13, ymm14 # 1400309f8
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 1400309fd
    vpaddd	ymm5, ymm15, ymm5 # 140030a03
    vpmaddwd	ymm15, ymm13, ymm14 # 140030a07
    vpbroadcastd	ymm14, dword ptr [r11 + 0x3c] # 140030a0c
    vpaddd	ymm6, ymm15, ymm6 # 140030a12
    vpmaddwd	ymm15, ymm13, ymm14 # 140030a16
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 140030a1b
    vpaddd	ymm7, ymm15, ymm7 # 140030a23
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 140030a27
    vpsubd	ymm4, ymm4, ymm14 # 140030a2d
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 140030a32
    vcvtdq2ps	ymm4, ymm4 # 140030a38
    vmulps	ymm4, ymm14, ymm4 # 140030a3c
    vmulps	ymm4, ymm11, ymm4 # 140030a40
    vaddps	ymm0, ymm0, ymm4 # 140030a44
    add	rdx, 0x48 # 140030a48
    vpbroadcastd	ymm14, dword ptr [r10 + 0x40] # 140030a4c
    vpsubd	ymm5, ymm5, ymm14 # 140030a52
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 140030a57
    vcvtdq2ps	ymm5, ymm5 # 140030a5d
    vmulps	ymm5, ymm14, ymm5 # 140030a61
    vmulps	ymm5, ymm11, ymm5 # 140030a65
    vaddps	ymm1, ymm1, ymm5 # 140030a69
    add	r10, 0x48 # 140030a6d
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 140030a71
    vpsubd	ymm6, ymm6, ymm14 # 140030a77
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 140030a7c
    vcvtdq2ps	ymm6, ymm6 # 140030a82
    vmulps	ymm6, ymm14, ymm6 # 140030a86
    vmulps	ymm6, ymm11, ymm6 # 140030a8a
    vaddps	ymm2, ymm2, ymm6 # 140030a8e
    add	rax, 0x48 # 140030a92
    vpbroadcastd	ymm14, dword ptr [r11 + 0x40] # 140030a96
    vpsubd	ymm7, ymm7, ymm14 # 140030a9c
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 140030aa1
    vcvtdq2ps	ymm7, ymm7 # 140030aa7
    vmulps	ymm7, ymm14, ymm7 # 140030aab
    vmulps	ymm7, ymm11, ymm7 # 140030aaf
    vaddps	ymm3, ymm3, ymm7 # 140030ab3
    add	r11, 0x48 # 140030ab7
    add	rcx, 0xa0 # 140030abb
    dec	r8 # 140030ac2
    jne .Lshuffle4 # 140030ac5
# LLVM-MCA-END shuffle4
# LLVM-MCA-BEGIN fold1
.Lfold1:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002d540
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002d544
    vpand	ymm13, ymm11, ymm8 # 14002d549
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002d54e
    vpmaddwd	ymm1, ymm13, ymm14 # 14002d553
    vpand	ymm13, ymm11, ymm9 # 14002d558
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002d55d
    vpmaddwd	ymm2, ymm13, ymm14 # 14002d563
    vpand	ymm13, ymm11, ymm10 # 14002d568
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002d56d
    vpmaddwd	ymm3, ymm13, ymm14 # 14002d573
    vpsrlw	ymm13, ymm11, 0xc # 14002d578
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002d57e
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002d583
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d589
    vpand	ymm13, ymm12, ymm8 # 14002d58e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002d593
    vpaddd	ymm1, ymm15, ymm1 # 14002d599
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d59d
    vpand	ymm13, ymm12, ymm9 # 14002d5a2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002d5a7
    vpaddd	ymm1, ymm15, ymm1 # 14002d5ad
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d5b1
    vpand	ymm13, ymm12, ymm10 # 14002d5b6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002d5bb
    vpaddd	ymm2, ymm15, ymm2 # 14002d5c1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d5c5
    vpsrlw	ymm13, ymm12, 0xc # 14002d5ca
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002d5d0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002d5d5
    vpaddd	ymm3, ymm15, ymm3 # 14002d5db
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d5df
    vpand	ymm13, ymm11, ymm8 # 14002d5e4
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002d5e9
    vpaddd	ymm1, ymm15, ymm1 # 14002d5ef
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d5f3
    vpand	ymm13, ymm11, ymm9 # 14002d5f8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002d5fd
    vpaddd	ymm1, ymm15, ymm1 # 14002d603
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d607
    vpand	ymm13, ymm11, ymm10 # 14002d60c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002d611
    vpaddd	ymm2, ymm15, ymm2 # 14002d617
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d61b
    vpsrlw	ymm13, ymm11, 0xc # 14002d620
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002d626
    vpaddd	ymm3, ymm15, ymm3 # 14002d62c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d630
    vpand	ymm13, ymm12, ymm8 # 14002d635
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002d63a
    vpaddd	ymm1, ymm15, ymm1 # 14002d640
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d644
    vpand	ymm13, ymm12, ymm9 # 14002d649
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002d64e
    vpaddd	ymm1, ymm15, ymm1 # 14002d654
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d658
    vpand	ymm13, ymm12, ymm10 # 14002d65d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002d662
    vpaddd	ymm2, ymm15, ymm2 # 14002d668
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d66c
    vpsrlw	ymm13, ymm12, 0xc # 14002d671
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002d677
    vpaddd	ymm3, ymm15, ymm3 # 14002d67d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d681
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002d686
    vpaddd	ymm1, ymm15, ymm1 # 14002d68e
    vpsrad	ymm2, ymm2, 0x4 # 14002d692
    vpaddd	ymm1, ymm1, ymm2 # 14002d697
    vpsrad	ymm3, ymm3, 0x8 # 14002d69b
    vpaddd	ymm1, ymm1, ymm3 # 14002d6a0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002d6a4
    vpsubd	ymm1, ymm1, ymm14 # 14002d6aa
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002d6af
    vcvtdq2ps	ymm1, ymm1 # 14002d6b5
    vmulps	ymm1, ymm14, ymm1 # 14002d6b9
    vmulps	ymm1, ymm11, ymm1 # 14002d6bd
    vaddps	ymm0, ymm0, ymm1 # 14002d6c1
    add	rdx, 0x48 # 14002d6c5
    add	rcx, 0xa0 # 14002d6c9
    dec	r8 # 14002d6d0
    jne .Lfold1 # 14002d6d3
# LLVM-MCA-END fold1
# LLVM-MCA-BEGIN fold2
.Lfold2:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002d7c0
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002d7c4
    vpand	ymm13, ymm11, ymm8 # 14002d7c9
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002d7ce
    vpmaddwd	ymm2, ymm13, ymm14 # 14002d7d3
    vpbroadcastd	ymm14, dword ptr [rax] # 14002d7d8
    vpmaddwd	ymm5, ymm13, ymm14 # 14002d7dd
    vpand	ymm13, ymm11, ymm9 # 14002d7e2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002d7e7
    vpmaddwd	ymm3, ymm13, ymm14 # 14002d7ed
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002d7f2
    vpmaddwd	ymm6, ymm13, ymm14 # 14002d7f8
    vpand	ymm13, ymm11, ymm10 # 14002d7fd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002d802
    vpmaddwd	ymm4, ymm13, ymm14 # 14002d808
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002d80d
    vpmaddwd	ymm7, ymm13, ymm14 # 14002d813
    vpsrlw	ymm13, ymm11, 0xc # 14002d818
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002d81e
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002d823
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d829
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002d82e
    vpaddd	ymm2, ymm15, ymm2 # 14002d834
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d838
    vpand	ymm13, ymm12, ymm8 # 14002d83d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002d842
    vpaddd	ymm5, ymm15, ymm5 # 14002d848
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d84c
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002d851
    vpaddd	ymm2, ymm15, ymm2 # 14002d857
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d85b
    vpand	ymm13, ymm12, ymm9 # 14002d860
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002d865
    vpaddd	ymm5, ymm15, ymm5 # 14002d86b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d86f
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002d874
    vpaddd	ymm3, ymm15, ymm3 # 14002d87a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d87e
    vpand	ymm13, ymm12, ymm10 # 14002d883
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002d888
    vpaddd	ymm6, ymm15, ymm6 # 14002d88e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d892
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002d897
    vpaddd	ymm4, ymm15, ymm4 # 14002d89d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d8a1
    vpsrlw	ymm13, ymm12, 0xc # 14002d8a6
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002d8ac
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002d8b1
    vpaddd	ymm7, ymm15, ymm7 # 14002d8b7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d8bb
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002d8c0
    vpaddd	ymm2, ymm15, ymm2 # 14002d8c6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d8ca
    vpand	ymm13, ymm11, ymm8 # 14002d8cf
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002d8d4
    vpaddd	ymm5, ymm15, ymm5 # 14002d8da
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d8de
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002d8e3
    vpaddd	ymm2, ymm15, ymm2 # 14002d8e9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d8ed
    vpand	ymm13, ymm11, ymm9 # 14002d8f2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002d8f7
    vpaddd	ymm5, ymm15, ymm5 # 14002d8fd
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d901
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002d906
    vpaddd	ymm3, ymm15, ymm3 # 14002d90c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d910
    vpand	ymm13, ymm11, ymm10 # 14002d915
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002d91a
    vpaddd	ymm6, ymm15, ymm6 # 14002d920
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d924
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002d929
    vpaddd	ymm4, ymm15, ymm4 # 14002d92f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d933
    vpsrlw	ymm13, ymm11, 0xc # 14002d938
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002d93e
    vpaddd	ymm7, ymm15, ymm7 # 14002d944
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d948
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002d94d
    vpaddd	ymm2, ymm15, ymm2 # 14002d953
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d957
    vpand	ymm13, ymm12, ymm8 # 14002d95c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002d961
    vpaddd	ymm5, ymm15, ymm5 # 14002d967
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d96b
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002d970
    vpaddd	ymm2, ymm15, ymm2 # 14002d976
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d97a
    vpand	ymm13, ymm12, ymm9 # 14002d97f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002d984
    vpaddd	ymm5, ymm15, ymm5 # 14002d98a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d98e
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002d993
    vpaddd	ymm3, ymm15, ymm3 # 14002d999
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d99d
    vpand	ymm13, ymm12, ymm10 # 14002d9a2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002d9a7
    vpaddd	ymm6, ymm15, ymm6 # 14002d9ad
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d9b1
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002d9b6
    vpaddd	ymm4, ymm15, ymm4 # 14002d9bc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d9c0
    vpsrlw	ymm13, ymm12, 0xc # 14002d9c5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002d9cb
    vpaddd	ymm7, ymm15, ymm7 # 14002d9d1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d9d5
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002d9da
    vpaddd	ymm2, ymm15, ymm2 # 14002d9e0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d9e4
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002d9e9
    vpaddd	ymm5, ymm15, ymm5 # 14002d9f1
    vpsrad	ymm3, ymm3, 0x4 # 14002d9f5
    vpaddd	ymm2, ymm2, ymm3 # 14002d9fa
    vpsrad	ymm4, ymm4, 0x8 # 14002d9fe
    vpaddd	ymm2, ymm2, ymm4 # 14002da03
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002da07
    vpsubd	ymm2, ymm2, ymm14 # 14002da0d
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002da12
    vcvtdq2ps	ymm2, ymm2 # 14002da18
    vmulps	ymm2, ymm14, ymm2 # 14002da1c
    vmulps	ymm2, ymm11, ymm2 # 14002da20
    vaddps	ymm0, ymm0, ymm2 # 14002da24
    add	rdx, 0x48 # 14002da28
    vpsrad	ymm6, ymm6, 0x4 # 14002da2c
    vpaddd	ymm5, ymm5, ymm6 # 14002da31
    vpsrad	ymm7, ymm7, 0x8 # 14002da35
    vpaddd	ymm5, ymm5, ymm7 # 14002da3a
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002da3e
    vpsubd	ymm5, ymm5, ymm14 # 14002da44
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002da49
    vcvtdq2ps	ymm5, ymm5 # 14002da4f
    vmulps	ymm5, ymm14, ymm5 # 14002da53
    vmulps	ymm5, ymm11, ymm5 # 14002da57
    vaddps	ymm1, ymm1, ymm5 # 14002da5b
    add	rax, 0x48 # 14002da5f
    add	rcx, 0xa0 # 14002da63
    dec	r8 # 14002da6a
    jne .Lfold2 # 14002da6d
# LLVM-MCA-END fold2
# LLVM-MCA-BEGIN split1
.Lsplit1:
    vmovdqu	ymm13, ymmword ptr [rcx] # 14002e780
    vpand	ymm14, ymm13, ymm12 # 14002e784
    vpbroadcastd	ymm15, dword ptr [rdx] # 14002e789
    vpmaddubsw	ymm1, ymm15, ymm14 # 14002e78e
    vpbroadcastd	ymm15, dword ptr [rdx + 0x4] # 14002e793
    vpmaddubsw	ymm2, ymm14, ymm15 # 14002e799
    vpsrlw	ymm13, ymm13, 0x4 # 14002e79e
    vpand	ymm14, ymm13, ymm12 # 14002e7a4
    vpbroadcastd	ymm15, dword ptr [rdx + 0x8] # 14002e7a9
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002e7af
    vpaddw	ymm1, ymm15, ymm1 # 14002e7b4
    vpbroadcastd	ymm15, dword ptr [rdx + 0xc] # 14002e7b8
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002e7be
    vpaddw	ymm2, ymm15, ymm2 # 14002e7c3
    vmovdqu	ymm13, ymmword ptr [rcx + 0x20] # 14002e7c7
    vpand	ymm14, ymm13, ymm12 # 14002e7cc
    vpbroadcastd	ymm15, dword ptr [rdx + 0x10] # 14002e7d1
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002e7d7
    vpaddw	ymm1, ymm15, ymm1 # 14002e7dc
    vpbroadcastd	ymm15, dword ptr [rdx + 0x14] # 14002e7e0
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002e7e6
    vpaddw	ymm2, ymm15, ymm2 # 14002e7eb
    vpsrlw	ymm13, ymm13, 0x4 # 14002e7ef
    vpand	ymm14, ymm13, ymm12 # 14002e7f5
    vpbroadcastd	ymm15, dword ptr [rdx + 0x18] # 14002e7fa
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002e800
    vpaddw	ymm1, ymm15, ymm1 # 14002e805
    vpbroadcastd	ymm15, dword ptr [rdx + 0x1c] # 14002e809
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002e80f
    vpaddw	ymm2, ymm15, ymm2 # 14002e814
    vmovdqu	ymm13, ymmword ptr [rcx + 0x40] # 14002e818
    vpand	ymm14, ymm13, ymm12 # 14002e81d
    vpbroadcastd	ymm15, dword ptr [rdx + 0x20] # 14002e822
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002e828
    vpaddw	ymm1, ymm15, ymm1 # 14002e82d
    vpbroadcastd	ymm15, dword ptr [rdx + 0x24] # 14002e831
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002e837
    vpaddw	ymm2, ymm15, ymm2 # 14002e83c
    vpsrlw	ymm13, ymm13, 0x4 # 14002e840
    vpand	ymm14, ymm13, ymm12 # 14002e846
    vpbroadcastd	ymm15, dword ptr [rdx + 0x28] # 14002e84b
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002e851
    vpaddw	ymm1, ymm15, ymm1 # 14002e856
    vpbroadcastd	ymm15, dword ptr [rdx + 0x2c] # 14002e85a
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002e860
    vpaddw	ymm2, ymm15, ymm2 # 14002e865
    vmovdqu	ymm13, ymmword ptr [rcx + 0x60] # 14002e869
    vpand	ymm14, ymm13, ymm12 # 14002e86e
    vpbroadcastd	ymm15, dword ptr [rdx + 0x30] # 14002e873
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002e879
    vpaddw	ymm1, ymm15, ymm1 # 14002e87e
    vpbroadcastd	ymm15, dword ptr [rdx + 0x34] # 14002e882
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002e888
    vpaddw	ymm2, ymm15, ymm2 # 14002e88d
    vpsrlw	ymm13, ymm13, 0x4 # 14002e891
    vpand	ymm14, ymm13, ymm12 # 14002e897
    vpbroadcastd	ymm15, dword ptr [rdx + 0x38] # 14002e89c
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002e8a2
    vpaddw	ymm1, ymm15, ymm1 # 14002e8a7
    vpbroadcastd	ymm15, dword ptr [rdx + 0x3c] # 14002e8ab
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002e8b1
    vpaddw	ymm2, ymm15, ymm2 # 14002e8b6
    vpxor	ymm1, ymm8, ymm1 # 14002e8ba
    vpmaddwd	ymm1, ymm9, ymm1 # 14002e8be
    vpmaddwd	ymm2, ymm10, ymm2 # 14002e8c2
    vpaddd	ymm1, ymm1, ymm2 # 14002e8c6
    vmovups	ymm13, ymmword ptr [rcx + 0x80] # 14002e8ca
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002e8d2
    vpaddd	ymm1, ymm14, ymm1 # 14002e8d8
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002e8dc
    vcvtdq2ps	ymm1, ymm1 # 14002e8e2
    vmulps	ymm1, ymm14, ymm1 # 14002e8e6
    vmulps	ymm1, ymm13, ymm1 # 14002e8ea
    vaddps	ymm0, ymm0, ymm1 # 14002e8ee
    add	rdx, 0x48 # 14002e8f2
    add	rcx, 0xa0 # 14002e8f6
    dec	r8 # 14002e8fd
    jne .Lsplit1 # 14002e900
# LLVM-MCA-END split1
# LLVM-MCA-BEGIN split2
.Lsplit2:
    vmovdqu	ymm13, ymmword ptr [rcx] # 14002e9e0
    vpand	ymm14, ymm13, ymm12 # 14002e9e4
    vpbroadcastd	ymm15, dword ptr [rdx] # 14002e9e9
    vpmaddubsw	ymm2, ymm15, ymm14 # 14002e9ee
    vpbroadcastd	ymm15, dword ptr [rdx + 0x4] # 14002e9f3
    vpmaddubsw	ymm3, ymm14, ymm15 # 14002e9f9
    vpbroadcastd	ymm15, dword ptr [rax] # 14002e9fe
    vpmaddubsw	ymm4, ymm15, ymm14 # 14002ea03
    vpbroadcastd	ymm15, dword ptr [rax + 0x4] # 14002ea08
    vpmaddubsw	ymm5, ymm14, ymm15 # 14002ea0e
    vpsrlw	ymm13, ymm13, 0x4 # 14002ea13
    vpand	ymm14, ymm13, ymm12 # 14002ea19
    vpbroadcastd	ymm15, dword ptr [rdx + 0x8] # 14002ea1e
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ea24
    vpaddw	ymm2, ymm15, ymm2 # 14002ea29
    vpbroadcastd	ymm15, dword ptr [rdx + 0xc] # 14002ea2d
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ea33
    vpaddw	ymm3, ymm15, ymm3 # 14002ea38
    vpbroadcastd	ymm15, dword ptr [rax + 0x8] # 14002ea3c
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ea42
    vpaddw	ymm4, ymm15, ymm4 # 14002ea47
    vpbroadcastd	ymm15, dword ptr [rax + 0xc] # 14002ea4b
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ea51
    vpaddw	ymm5, ymm15, ymm5 # 14002ea56
    vmovdqu	ymm13, ymmword ptr [rcx + 0x20] # 14002ea5a
    vpand	ymm14, ymm13, ymm12 # 14002ea5f
    vpbroadcastd	ymm15, dword ptr [rdx + 0x10] # 14002ea64
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ea6a
    vpaddw	ymm2, ymm15, ymm2 # 14002ea6f
    vpbroadcastd	ymm15, dword ptr [rdx + 0x14] # 14002ea73
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ea79
    vpaddw	ymm3, ymm15, ymm3 # 14002ea7e
    vpbroadcastd	ymm15, dword ptr [rax + 0x10] # 14002ea82
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ea88
    vpaddw	ymm4, ymm15, ymm4 # 14002ea8d
    vpbroadcastd	ymm15, dword ptr [rax + 0x14] # 14002ea91
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ea97
    vpaddw	ymm5, ymm15, ymm5 # 14002ea9c
    vpsrlw	ymm13, ymm13, 0x4 # 14002eaa0
    vpand	ymm14, ymm13, ymm12 # 14002eaa6
    vpbroadcastd	ymm15, dword ptr [rdx + 0x18] # 14002eaab
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eab1
    vpaddw	ymm2, ymm15, ymm2 # 14002eab6
    vpbroadcastd	ymm15, dword ptr [rdx + 0x1c] # 14002eaba
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eac0
    vpaddw	ymm3, ymm15, ymm3 # 14002eac5
    vpbroadcastd	ymm15, dword ptr [rax + 0x18] # 14002eac9
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eacf
    vpaddw	ymm4, ymm15, ymm4 # 14002ead4
    vpbroadcastd	ymm15, dword ptr [rax + 0x1c] # 14002ead8
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eade
    vpaddw	ymm5, ymm15, ymm5 # 14002eae3
    vmovdqu	ymm13, ymmword ptr [rcx + 0x40] # 14002eae7
    vpand	ymm14, ymm13, ymm12 # 14002eaec
    vpbroadcastd	ymm15, dword ptr [rdx + 0x20] # 14002eaf1
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eaf7
    vpaddw	ymm2, ymm15, ymm2 # 14002eafc
    vpbroadcastd	ymm15, dword ptr [rdx + 0x24] # 14002eb00
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eb06
    vpaddw	ymm3, ymm15, ymm3 # 14002eb0b
    vpbroadcastd	ymm15, dword ptr [rax + 0x20] # 14002eb0f
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eb15
    vpaddw	ymm4, ymm15, ymm4 # 14002eb1a
    vpbroadcastd	ymm15, dword ptr [rax + 0x24] # 14002eb1e
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eb24
    vpaddw	ymm5, ymm15, ymm5 # 14002eb29
    vpsrlw	ymm13, ymm13, 0x4 # 14002eb2d
    vpand	ymm14, ymm13, ymm12 # 14002eb33
    vpbroadcastd	ymm15, dword ptr [rdx + 0x28] # 14002eb38
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eb3e
    vpaddw	ymm2, ymm15, ymm2 # 14002eb43
    vpbroadcastd	ymm15, dword ptr [rdx + 0x2c] # 14002eb47
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eb4d
    vpaddw	ymm3, ymm15, ymm3 # 14002eb52
    vpbroadcastd	ymm15, dword ptr [rax + 0x28] # 14002eb56
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eb5c
    vpaddw	ymm4, ymm15, ymm4 # 14002eb61
    vpbroadcastd	ymm15, dword ptr [rax + 0x2c] # 14002eb65
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eb6b
    vpaddw	ymm5, ymm15, ymm5 # 14002eb70
    vmovdqu	ymm13, ymmword ptr [rcx + 0x60] # 14002eb74
    vpand	ymm14, ymm13, ymm12 # 14002eb79
    vpbroadcastd	ymm15, dword ptr [rdx + 0x30] # 14002eb7e
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eb84
    vpaddw	ymm2, ymm15, ymm2 # 14002eb89
    vpbroadcastd	ymm15, dword ptr [rdx + 0x34] # 14002eb8d
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eb93
    vpaddw	ymm3, ymm15, ymm3 # 14002eb98
    vpbroadcastd	ymm15, dword ptr [rax + 0x30] # 14002eb9c
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eba2
    vpaddw	ymm4, ymm15, ymm4 # 14002eba7
    vpbroadcastd	ymm15, dword ptr [rax + 0x34] # 14002ebab
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ebb1
    vpaddw	ymm5, ymm15, ymm5 # 14002ebb6
    vpsrlw	ymm13, ymm13, 0x4 # 14002ebba
    vpand	ymm14, ymm13, ymm12 # 14002ebc0
    vpbroadcastd	ymm15, dword ptr [rdx + 0x38] # 14002ebc5
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ebcb
    vpaddw	ymm2, ymm15, ymm2 # 14002ebd0
    vpbroadcastd	ymm15, dword ptr [rdx + 0x3c] # 14002ebd4
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ebda
    vpaddw	ymm3, ymm15, ymm3 # 14002ebdf
    vpbroadcastd	ymm15, dword ptr [rax + 0x38] # 14002ebe3
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ebe9
    vpaddw	ymm4, ymm15, ymm4 # 14002ebee
    vpbroadcastd	ymm15, dword ptr [rax + 0x3c] # 14002ebf2
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ebf8
    vpaddw	ymm5, ymm15, ymm5 # 14002ebfd
    vpxor	ymm2, ymm8, ymm2 # 14002ec01
    vpmaddwd	ymm2, ymm9, ymm2 # 14002ec05
    vpmaddwd	ymm3, ymm10, ymm3 # 14002ec09
    vpaddd	ymm2, ymm2, ymm3 # 14002ec0d
    vpxor	ymm4, ymm8, ymm4 # 14002ec11
    vpmaddwd	ymm4, ymm9, ymm4 # 14002ec15
    vpmaddwd	ymm5, ymm10, ymm5 # 14002ec19
    vpaddd	ymm4, ymm4, ymm5 # 14002ec1d
    vmovups	ymm13, ymmword ptr [rcx + 0x80] # 14002ec21
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002ec29
    vpaddd	ymm2, ymm14, ymm2 # 14002ec2f
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002ec33
    vcvtdq2ps	ymm2, ymm2 # 14002ec39
    vmulps	ymm2, ymm14, ymm2 # 14002ec3d
    vmulps	ymm2, ymm13, ymm2 # 14002ec41
    vaddps	ymm0, ymm0, ymm2 # 14002ec45
    add	rdx, 0x48 # 14002ec49
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002ec4d
    vpaddd	ymm4, ymm14, ymm4 # 14002ec53
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002ec57
    vcvtdq2ps	ymm4, ymm4 # 14002ec5d
    vmulps	ymm4, ymm14, ymm4 # 14002ec61
    vmulps	ymm4, ymm13, ymm4 # 14002ec65
    vaddps	ymm1, ymm1, ymm4 # 14002ec69
    add	rax, 0x48 # 14002ec6d
    add	rcx, 0xa0 # 14002ec71
    dec	r8 # 14002ec78
    jne .Lsplit2 # 14002ec7b
# LLVM-MCA-END split2
# LLVM-MCA-BEGIN split4
.Lsplit4:
    vmovdqu	ymm13, ymmword ptr [rcx] # 14002ed60
    vpand	ymm14, ymm13, ymm12 # 14002ed64
    vpbroadcastd	ymm15, dword ptr [rdx] # 14002ed69
    vpmaddubsw	ymm4, ymm15, ymm14 # 14002ed6e
    vpbroadcastd	ymm15, dword ptr [rdx + 0x4] # 14002ed73
    vpmaddubsw	ymm5, ymm14, ymm15 # 14002ed79
    vpbroadcastd	ymm15, dword ptr [r10] # 14002ed7e
    vpmaddubsw	ymm6, ymm15, ymm14 # 14002ed83
    vpbroadcastd	ymm15, dword ptr [r10 + 0x4] # 14002ed88
    vpmaddubsw	ymm7, ymm14, ymm15 # 14002ed8e
    vpbroadcastd	ymm15, dword ptr [rax] # 14002ed93
    vpmaddubsw	ymm8, ymm15, ymm14 # 14002ed98
    vpbroadcastd	ymm15, dword ptr [rax + 0x4] # 14002ed9d
    vpmaddubsw	ymm9, ymm14, ymm15 # 14002eda3
    vpbroadcastd	ymm15, dword ptr [r11] # 14002eda8
    vpmaddubsw	ymm10, ymm15, ymm14 # 14002edad
    vpbroadcastd	ymm15, dword ptr [r11 + 0x4] # 14002edb2
    vpmaddubsw	ymm11, ymm14, ymm15 # 14002edb8
    vpsrlw	ymm13, ymm13, 0x4 # 14002edbd
    vpand	ymm14, ymm13, ymm12 # 14002edc3
    vpbroadcastd	ymm15, dword ptr [rdx + 0x8] # 14002edc8
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002edce
    vpaddw	ymm4, ymm15, ymm4 # 14002edd3
    vpbroadcastd	ymm15, dword ptr [rdx + 0xc] # 14002edd7
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eddd
    vpaddw	ymm5, ymm15, ymm5 # 14002ede2
    vpbroadcastd	ymm15, dword ptr [r10 + 0x8] # 14002ede6
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002edec
    vpaddw	ymm6, ymm15, ymm6 # 14002edf1
    vpbroadcastd	ymm15, dword ptr [r10 + 0xc] # 14002edf5
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002edfb
    vpaddw	ymm7, ymm15, ymm7 # 14002ee00
    vpbroadcastd	ymm15, dword ptr [rax + 0x8] # 14002ee04
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ee0a
    vpaddw	ymm8, ymm8, ymm15 # 14002ee0f
    vpbroadcastd	ymm15, dword ptr [rax + 0xc] # 14002ee14
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ee1a
    vpaddw	ymm9, ymm9, ymm15 # 14002ee1f
    vpbroadcastd	ymm15, dword ptr [r11 + 0x8] # 14002ee24
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ee2a
    vpaddw	ymm10, ymm10, ymm15 # 14002ee2f
    vpbroadcastd	ymm15, dword ptr [r11 + 0xc] # 14002ee34
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ee3a
    vpaddw	ymm11, ymm11, ymm15 # 14002ee3f
    vmovdqu	ymm13, ymmword ptr [rcx + 0x20] # 14002ee44
    vpand	ymm14, ymm13, ymm12 # 14002ee49
    vpbroadcastd	ymm15, dword ptr [rdx + 0x10] # 14002ee4e
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ee54
    vpaddw	ymm4, ymm15, ymm4 # 14002ee59
    vpbroadcastd	ymm15, dword ptr [rdx + 0x14] # 14002ee5d
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ee63
    vpaddw	ymm5, ymm15, ymm5 # 14002ee68
    vpbroadcastd	ymm15, dword ptr [r10 + 0x10] # 14002ee6c
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ee72
    vpaddw	ymm6, ymm15, ymm6 # 14002ee77
    vpbroadcastd	ymm15, dword ptr [r10 + 0x14] # 14002ee7b
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ee81
    vpaddw	ymm7, ymm15, ymm7 # 14002ee86
    vpbroadcastd	ymm15, dword ptr [rax + 0x10] # 14002ee8a
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ee90
    vpaddw	ymm8, ymm8, ymm15 # 14002ee95
    vpbroadcastd	ymm15, dword ptr [rax + 0x14] # 14002ee9a
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eea0
    vpaddw	ymm9, ymm9, ymm15 # 14002eea5
    vpbroadcastd	ymm15, dword ptr [r11 + 0x10] # 14002eeaa
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eeb0
    vpaddw	ymm10, ymm10, ymm15 # 14002eeb5
    vpbroadcastd	ymm15, dword ptr [r11 + 0x14] # 14002eeba
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eec0
    vpaddw	ymm11, ymm11, ymm15 # 14002eec5
    vpsrlw	ymm13, ymm13, 0x4 # 14002eeca
    vpand	ymm14, ymm13, ymm12 # 14002eed0
    vpbroadcastd	ymm15, dword ptr [rdx + 0x18] # 14002eed5
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eedb
    vpaddw	ymm4, ymm15, ymm4 # 14002eee0
    vpbroadcastd	ymm15, dword ptr [rdx + 0x1c] # 14002eee4
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eeea
    vpaddw	ymm5, ymm15, ymm5 # 14002eeef
    vpbroadcastd	ymm15, dword ptr [r10 + 0x18] # 14002eef3
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002eef9
    vpaddw	ymm6, ymm15, ymm6 # 14002eefe
    vpbroadcastd	ymm15, dword ptr [r10 + 0x1c] # 14002ef02
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ef08
    vpaddw	ymm7, ymm15, ymm7 # 14002ef0d
    vpbroadcastd	ymm15, dword ptr [rax + 0x18] # 14002ef11
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ef17
    vpaddw	ymm8, ymm8, ymm15 # 14002ef1c
    vpbroadcastd	ymm15, dword ptr [rax + 0x1c] # 14002ef21
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ef27
    vpaddw	ymm9, ymm9, ymm15 # 14002ef2c
    vpbroadcastd	ymm15, dword ptr [r11 + 0x18] # 14002ef31
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ef37
    vpaddw	ymm10, ymm10, ymm15 # 14002ef3c
    vpbroadcastd	ymm15, dword ptr [r11 + 0x1c] # 14002ef41
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ef47
    vpaddw	ymm11, ymm11, ymm15 # 14002ef4c
    vmovdqu	ymm13, ymmword ptr [rcx + 0x40] # 14002ef51
    vpand	ymm14, ymm13, ymm12 # 14002ef56
    vpbroadcastd	ymm15, dword ptr [rdx + 0x20] # 14002ef5b
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ef61
    vpaddw	ymm4, ymm15, ymm4 # 14002ef66
    vpbroadcastd	ymm15, dword ptr [rdx + 0x24] # 14002ef6a
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ef70
    vpaddw	ymm5, ymm15, ymm5 # 14002ef75
    vpbroadcastd	ymm15, dword ptr [r10 + 0x20] # 14002ef79
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ef7f
    vpaddw	ymm6, ymm15, ymm6 # 14002ef84
    vpbroadcastd	ymm15, dword ptr [r10 + 0x24] # 14002ef88
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ef8e
    vpaddw	ymm7, ymm15, ymm7 # 14002ef93
    vpbroadcastd	ymm15, dword ptr [rax + 0x20] # 14002ef97
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ef9d
    vpaddw	ymm8, ymm8, ymm15 # 14002efa2
    vpbroadcastd	ymm15, dword ptr [rax + 0x24] # 14002efa7
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002efad
    vpaddw	ymm9, ymm9, ymm15 # 14002efb2
    vpbroadcastd	ymm15, dword ptr [r11 + 0x20] # 14002efb7
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002efbd
    vpaddw	ymm10, ymm10, ymm15 # 14002efc2
    vpbroadcastd	ymm15, dword ptr [r11 + 0x24] # 14002efc7
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002efcd
    vpaddw	ymm11, ymm11, ymm15 # 14002efd2
    vpsrlw	ymm13, ymm13, 0x4 # 14002efd7
    vpand	ymm14, ymm13, ymm12 # 14002efdd
    vpbroadcastd	ymm15, dword ptr [rdx + 0x28] # 14002efe2
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002efe8
    vpaddw	ymm4, ymm15, ymm4 # 14002efed
    vpbroadcastd	ymm15, dword ptr [rdx + 0x2c] # 14002eff1
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002eff7
    vpaddw	ymm5, ymm15, ymm5 # 14002effc
    vpbroadcastd	ymm15, dword ptr [r10 + 0x28] # 14002f000
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f006
    vpaddw	ymm6, ymm15, ymm6 # 14002f00b
    vpbroadcastd	ymm15, dword ptr [r10 + 0x2c] # 14002f00f
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f015
    vpaddw	ymm7, ymm15, ymm7 # 14002f01a
    vpbroadcastd	ymm15, dword ptr [rax + 0x28] # 14002f01e
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f024
    vpaddw	ymm8, ymm8, ymm15 # 14002f029
    vpbroadcastd	ymm15, dword ptr [rax + 0x2c] # 14002f02e
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f034
    vpaddw	ymm9, ymm9, ymm15 # 14002f039
    vpbroadcastd	ymm15, dword ptr [r11 + 0x28] # 14002f03e
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f044
    vpaddw	ymm10, ymm10, ymm15 # 14002f049
    vpbroadcastd	ymm15, dword ptr [r11 + 0x2c] # 14002f04e
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f054
    vpaddw	ymm11, ymm11, ymm15 # 14002f059
    vmovdqu	ymm13, ymmword ptr [rcx + 0x60] # 14002f05e
    vpand	ymm14, ymm13, ymm12 # 14002f063
    vpbroadcastd	ymm15, dword ptr [rdx + 0x30] # 14002f068
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f06e
    vpaddw	ymm4, ymm15, ymm4 # 14002f073
    vpbroadcastd	ymm15, dword ptr [rdx + 0x34] # 14002f077
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f07d
    vpaddw	ymm5, ymm15, ymm5 # 14002f082
    vpbroadcastd	ymm15, dword ptr [r10 + 0x30] # 14002f086
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f08c
    vpaddw	ymm6, ymm15, ymm6 # 14002f091
    vpbroadcastd	ymm15, dword ptr [r10 + 0x34] # 14002f095
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f09b
    vpaddw	ymm7, ymm15, ymm7 # 14002f0a0
    vpbroadcastd	ymm15, dword ptr [rax + 0x30] # 14002f0a4
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f0aa
    vpaddw	ymm8, ymm8, ymm15 # 14002f0af
    vpbroadcastd	ymm15, dword ptr [rax + 0x34] # 14002f0b4
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f0ba
    vpaddw	ymm9, ymm9, ymm15 # 14002f0bf
    vpbroadcastd	ymm15, dword ptr [r11 + 0x30] # 14002f0c4
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f0ca
    vpaddw	ymm10, ymm10, ymm15 # 14002f0cf
    vpbroadcastd	ymm15, dword ptr [r11 + 0x34] # 14002f0d4
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f0da
    vpaddw	ymm11, ymm11, ymm15 # 14002f0df
    vpsrlw	ymm13, ymm13, 0x4 # 14002f0e4
    vpand	ymm14, ymm13, ymm12 # 14002f0ea
    vpbroadcastd	ymm15, dword ptr [rdx + 0x38] # 14002f0ef
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f0f5
    vpaddw	ymm4, ymm15, ymm4 # 14002f0fa
    vpbroadcastd	ymm15, dword ptr [rdx + 0x3c] # 14002f0fe
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f104
    vpaddw	ymm5, ymm15, ymm5 # 14002f109
    vpbroadcastd	ymm15, dword ptr [r10 + 0x38] # 14002f10d
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f113
    vpaddw	ymm6, ymm15, ymm6 # 14002f118
    vpbroadcastd	ymm15, dword ptr [r10 + 0x3c] # 14002f11c
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f122
    vpaddw	ymm7, ymm15, ymm7 # 14002f127
    vpbroadcastd	ymm15, dword ptr [rax + 0x38] # 14002f12b
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f131
    vpaddw	ymm8, ymm8, ymm15 # 14002f136
    vpbroadcastd	ymm15, dword ptr [rax + 0x3c] # 14002f13b
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f141
    vpaddw	ymm9, ymm9, ymm15 # 14002f146
    vpbroadcastd	ymm15, dword ptr [r11 + 0x38] # 14002f14b
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002f151
    vpaddw	ymm10, ymm10, ymm15 # 14002f156
    vpbroadcastd	ymm15, dword ptr [r11 + 0x3c] # 14002f15b
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002f161
    vpaddw	ymm11, ymm11, ymm15 # 14002f166
    vpbroadcastd	ymm13, dword ptr [rsi + 0x4] # 14002f16b
    vpbroadcastd	ymm14, dword ptr [rsi + 0x8] # 14002f171
    vpbroadcastd	ymm15, dword ptr [rsi + 0xc] # 14002f177
    vpxor	ymm4, ymm13, ymm4 # 14002f17d
    vpmaddwd	ymm4, ymm14, ymm4 # 14002f181
    vpmaddwd	ymm5, ymm15, ymm5 # 14002f185
    vpaddd	ymm4, ymm4, ymm5 # 14002f189
    vpxor	ymm6, ymm13, ymm6 # 14002f18d
    vpmaddwd	ymm6, ymm14, ymm6 # 14002f191
    vpmaddwd	ymm7, ymm15, ymm7 # 14002f195
    vpaddd	ymm6, ymm6, ymm7 # 14002f199
    vpxor	ymm8, ymm8, ymm13 # 14002f19d
    vpmaddwd	ymm8, ymm8, ymm14 # 14002f1a2
    vpmaddwd	ymm9, ymm9, ymm15 # 14002f1a7
    vpaddd	ymm8, ymm8, ymm9 # 14002f1ac
    vpxor	ymm10, ymm10, ymm13 # 14002f1b1
    vpmaddwd	ymm10, ymm10, ymm14 # 14002f1b6
    vpmaddwd	ymm11, ymm11, ymm15 # 14002f1bb
    vpaddd	ymm10, ymm10, ymm11 # 14002f1c0
    vmovups	ymm13, ymmword ptr [rcx + 0x80] # 14002f1c5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002f1cd
    vpaddd	ymm4, ymm14, ymm4 # 14002f1d3
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002f1d7
    vcvtdq2ps	ymm4, ymm4 # 14002f1dd
    vmulps	ymm4, ymm14, ymm4 # 14002f1e1
    vmulps	ymm4, ymm13, ymm4 # 14002f1e5
    vaddps	ymm0, ymm0, ymm4 # 14002f1e9
    add	rdx, 0x48 # 14002f1ed
    vpbroadcastd	ymm14, dword ptr [r10 + 0x40] # 14002f1f1
    vpaddd	ymm6, ymm14, ymm6 # 14002f1f7
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 14002f1fb
    vcvtdq2ps	ymm6, ymm6 # 14002f201
    vmulps	ymm6, ymm14, ymm6 # 14002f205
    vmulps	ymm6, ymm13, ymm6 # 14002f209
    vaddps	ymm1, ymm1, ymm6 # 14002f20d
    add	r10, 0x48 # 14002f211
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002f215
    vpaddd	ymm8, ymm8, ymm14 # 14002f21b
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002f220
    vcvtdq2ps	ymm8, ymm8 # 14002f226
    vmulps	ymm8, ymm8, ymm14 # 14002f22b
    vmulps	ymm8, ymm8, ymm13 # 14002f230
    vaddps	ymm2, ymm8, ymm2 # 14002f235
    add	rax, 0x48 # 14002f239
    vpbroadcastd	ymm14, dword ptr [r11 + 0x40] # 14002f23d
    vpaddd	ymm10, ymm10, ymm14 # 14002f243
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 14002f248
    vcvtdq2ps	ymm10, ymm10 # 14002f24e
    vmulps	ymm10, ymm10, ymm14 # 14002f253
    vmulps	ymm10, ymm10, ymm13 # 14002f258
    vaddps	ymm3, ymm10, ymm3 # 14002f25d
    add	r11, 0x48 # 14002f261
    add	rcx, 0xa0 # 14002f265
    dec	r8 # 14002f26c
    jne .Lsplit4 # 14002f26f
# LLVM-MCA-END split4
# LLVM-MCA-BEGIN expanded1
.Lexpanded1:
    vpmovsxbw	ymm13, xmmword ptr [rcx] # 140030ba0
    vpbroadcastd	ymm14, dword ptr [rdx] # 140030ba5
    vpmaddwd	ymm1, ymm13, ymm14 # 140030baa
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x10] # 140030baf
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 140030bb5
    vpmaddwd	ymm2, ymm13, ymm14 # 140030bbb
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x20] # 140030bc0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 140030bc6
    vpmaddwd	ymm3, ymm13, ymm14 # 140030bcc
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x30] # 140030bd1
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 140030bd7
    vpmaddwd	ymm4, ymm13, ymm14 # 140030bdd
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x40] # 140030be2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 140030be8
    vpmaddwd	ymm15, ymm13, ymm14 # 140030bee
    vpaddd	ymm1, ymm15, ymm1 # 140030bf3
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x50] # 140030bf7
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 140030bfd
    vpmaddwd	ymm15, ymm13, ymm14 # 140030c03
    vpaddd	ymm2, ymm15, ymm2 # 140030c08
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x60] # 140030c0c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 140030c12
    vpmaddwd	ymm15, ymm13, ymm14 # 140030c18
    vpaddd	ymm3, ymm15, ymm3 # 140030c1d
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x70] # 140030c21
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 140030c27
    vpmaddwd	ymm15, ymm13, ymm14 # 140030c2d
    vpaddd	ymm4, ymm15, ymm4 # 140030c32
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x80] # 140030c36
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 140030c3f
    vpmaddwd	ymm15, ymm13, ymm14 # 140030c45
    vpaddd	ymm1, ymm15, ymm1 # 140030c4a
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x90] # 140030c4e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 140030c57
    vpmaddwd	ymm15, ymm13, ymm14 # 140030c5d
    vpaddd	ymm2, ymm15, ymm2 # 140030c62
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xa0] # 140030c66
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 140030c6f
    vpmaddwd	ymm15, ymm13, ymm14 # 140030c75
    vpaddd	ymm3, ymm15, ymm3 # 140030c7a
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xb0] # 140030c7e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 140030c87
    vpmaddwd	ymm15, ymm13, ymm14 # 140030c8d
    vpaddd	ymm4, ymm15, ymm4 # 140030c92
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xc0] # 140030c96
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 140030c9f
    vpmaddwd	ymm15, ymm13, ymm14 # 140030ca5
    vpaddd	ymm1, ymm15, ymm1 # 140030caa
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xd0] # 140030cae
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 140030cb7
    vpmaddwd	ymm15, ymm13, ymm14 # 140030cbd
    vpaddd	ymm2, ymm15, ymm2 # 140030cc2
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xe0] # 140030cc6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 140030ccf
    vpmaddwd	ymm15, ymm13, ymm14 # 140030cd5
    vpaddd	ymm3, ymm15, ymm3 # 140030cda
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xf0] # 140030cde
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 140030ce7
    vpmaddwd	ymm15, ymm13, ymm14 # 140030ced
    vpaddd	ymm4, ymm15, ymm4 # 140030cf2
    vmovups	ymm11, ymmword ptr [rcx + 0x100] # 140030cf6
    vpaddd	ymm1, ymm1, ymm2 # 140030cfe
    vpaddd	ymm1, ymm1, ymm3 # 140030d02
    vpaddd	ymm1, ymm1, ymm4 # 140030d06
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 140030d0a
    vcvtdq2ps	ymm1, ymm1 # 140030d10
    vmulps	ymm1, ymm14, ymm1 # 140030d14
    vmulps	ymm1, ymm11, ymm1 # 140030d18
    vaddps	ymm0, ymm0, ymm1 # 140030d1c
    add	rdx, 0x48 # 140030d20
    add	rcx, 0x120 # 140030d24
    dec	r8 # 140030d2b
    jne .Lexpanded1 # 140030d2e
# LLVM-MCA-END expanded1
# LLVM-MCA-BEGIN expanded2
.Lexpanded2:
    vpmovsxbw	ymm13, xmmword ptr [rcx] # 140030e00
    vpbroadcastd	ymm14, dword ptr [rdx] # 140030e05
    vpmaddwd	ymm2, ymm13, ymm14 # 140030e0a
    vpbroadcastd	ymm14, dword ptr [rax] # 140030e0f
    vpmaddwd	ymm4, ymm13, ymm14 # 140030e14
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x10] # 140030e19
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 140030e1f
    vpmaddwd	ymm3, ymm13, ymm14 # 140030e25
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 140030e2a
    vpmaddwd	ymm5, ymm13, ymm14 # 140030e30
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x20] # 140030e35
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 140030e3b
    vpmaddwd	ymm15, ymm13, ymm14 # 140030e41
    vpaddd	ymm2, ymm15, ymm2 # 140030e46
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 140030e4a
    vpmaddwd	ymm15, ymm13, ymm14 # 140030e50
    vpaddd	ymm4, ymm15, ymm4 # 140030e55
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x30] # 140030e59
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 140030e5f
    vpmaddwd	ymm15, ymm13, ymm14 # 140030e65
    vpaddd	ymm3, ymm15, ymm3 # 140030e6a
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 140030e6e
    vpmaddwd	ymm15, ymm13, ymm14 # 140030e74
    vpaddd	ymm5, ymm15, ymm5 # 140030e79
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x40] # 140030e7d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 140030e83
    vpmaddwd	ymm15, ymm13, ymm14 # 140030e89
    vpaddd	ymm2, ymm15, ymm2 # 140030e8e
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 140030e92
    vpmaddwd	ymm15, ymm13, ymm14 # 140030e98
    vpaddd	ymm4, ymm15, ymm4 # 140030e9d
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x50] # 140030ea1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 140030ea7
    vpmaddwd	ymm15, ymm13, ymm14 # 140030ead
    vpaddd	ymm3, ymm15, ymm3 # 140030eb2
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 140030eb6
    vpmaddwd	ymm15, ymm13, ymm14 # 140030ebc
    vpaddd	ymm5, ymm15, ymm5 # 140030ec1
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x60] # 140030ec5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 140030ecb
    vpmaddwd	ymm15, ymm13, ymm14 # 140030ed1
    vpaddd	ymm2, ymm15, ymm2 # 140030ed6
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 140030eda
    vpmaddwd	ymm15, ymm13, ymm14 # 140030ee0
    vpaddd	ymm4, ymm15, ymm4 # 140030ee5
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x70] # 140030ee9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 140030eef
    vpmaddwd	ymm15, ymm13, ymm14 # 140030ef5
    vpaddd	ymm3, ymm15, ymm3 # 140030efa
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 140030efe
    vpmaddwd	ymm15, ymm13, ymm14 # 140030f04
    vpaddd	ymm5, ymm15, ymm5 # 140030f09
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x80] # 140030f0d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 140030f16
    vpmaddwd	ymm15, ymm13, ymm14 # 140030f1c
    vpaddd	ymm2, ymm15, ymm2 # 140030f21
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 140030f25
    vpmaddwd	ymm15, ymm13, ymm14 # 140030f2b
    vpaddd	ymm4, ymm15, ymm4 # 140030f30
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x90] # 140030f34
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 140030f3d
    vpmaddwd	ymm15, ymm13, ymm14 # 140030f43
    vpaddd	ymm3, ymm15, ymm3 # 140030f48
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 140030f4c
    vpmaddwd	ymm15, ymm13, ymm14 # 140030f52
    vpaddd	ymm5, ymm15, ymm5 # 140030f57
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xa0] # 140030f5b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 140030f64
    vpmaddwd	ymm15, ymm13, ymm14 # 140030f6a
    vpaddd	ymm2, ymm15, ymm2 # 140030f6f
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 140030f73
    vpmaddwd	ymm15, ymm13, ymm14 # 140030f79
    vpaddd	ymm4, ymm15, ymm4 # 140030f7e
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xb0] # 140030f82
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 140030f8b
    vpmaddwd	ymm15, ymm13, ymm14 # 140030f91
    vpaddd	ymm3, ymm15, ymm3 # 140030f96
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 140030f9a
    vpmaddwd	ymm15, ymm13, ymm14 # 140030fa0
    vpaddd	ymm5, ymm15, ymm5 # 140030fa5
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xc0] # 140030fa9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 140030fb2
    vpmaddwd	ymm15, ymm13, ymm14 # 140030fb8
    vpaddd	ymm2, ymm15, ymm2 # 140030fbd
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 140030fc1
    vpmaddwd	ymm15, ymm13, ymm14 # 140030fc7
    vpaddd	ymm4, ymm15, ymm4 # 140030fcc
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xd0] # 140030fd0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 140030fd9
    vpmaddwd	ymm15, ymm13, ymm14 # 140030fdf
    vpaddd	ymm3, ymm15, ymm3 # 140030fe4
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 140030fe8
    vpmaddwd	ymm15, ymm13, ymm14 # 140030fee
    vpaddd	ymm5, ymm15, ymm5 # 140030ff3
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xe0] # 140030ff7
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 140031000
    vpmaddwd	ymm15, ymm13, ymm14 # 140031006
    vpaddd	ymm2, ymm15, ymm2 # 14003100b
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14003100f
    vpmaddwd	ymm15, ymm13, ymm14 # 140031015
    vpaddd	ymm4, ymm15, ymm4 # 14003101a
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xf0] # 14003101e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 140031027
    vpmaddwd	ymm15, ymm13, ymm14 # 14003102d
    vpaddd	ymm3, ymm15, ymm3 # 140031032
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 140031036
    vpmaddwd	ymm15, ymm13, ymm14 # 14003103c
    vpaddd	ymm5, ymm15, ymm5 # 140031041
    vmovups	ymm11, ymmword ptr [rcx + 0x100] # 140031045
    vpaddd	ymm2, ymm2, ymm3 # 14003104d
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 140031051
    vcvtdq2ps	ymm2, ymm2 # 140031057
    vmulps	ymm2, ymm14, ymm2 # 14003105b
    vmulps	ymm2, ymm11, ymm2 # 14003105f
    vaddps	ymm0, ymm0, ymm2 # 140031063
    add	rdx, 0x48 # 140031067
    vpaddd	ymm4, ymm4, ymm5 # 14003106b
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14003106f
    vcvtdq2ps	ymm4, ymm4 # 140031075
    vmulps	ymm4, ymm14, ymm4 # 140031079
    vmulps	ymm4, ymm11, ymm4 # 14003107d
    vaddps	ymm1, ymm1, ymm4 # 140031081
    add	rax, 0x48 # 140031085
    add	rcx, 0x120 # 140031089
    dec	r8 # 140031090
    jne .Lexpanded2 # 140031093
# LLVM-MCA-END expanded2
# LLVM-MCA-BEGIN expanded4
.Lexpanded4:
    vpmovsxbw	ymm13, xmmword ptr [rcx] # 140031180
    vpbroadcastd	ymm14, dword ptr [rdx] # 140031185
    vpmaddwd	ymm4, ymm13, ymm14 # 14003118a
    vpbroadcastd	ymm14, dword ptr [r10] # 14003118f
    vpmaddwd	ymm5, ymm13, ymm14 # 140031194
    vpbroadcastd	ymm14, dword ptr [rax] # 140031199
    vpmaddwd	ymm6, ymm13, ymm14 # 14003119e
    vpbroadcastd	ymm14, dword ptr [r11] # 1400311a3
    vpmaddwd	ymm7, ymm13, ymm14 # 1400311a8
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x10] # 1400311ad
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 1400311b3
    vpmaddwd	ymm15, ymm13, ymm14 # 1400311b9
    vpaddd	ymm4, ymm15, ymm4 # 1400311be
    vpbroadcastd	ymm14, dword ptr [r10 + 0x4] # 1400311c2
    vpmaddwd	ymm15, ymm13, ymm14 # 1400311c8
    vpaddd	ymm5, ymm15, ymm5 # 1400311cd
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 1400311d1
    vpmaddwd	ymm15, ymm13, ymm14 # 1400311d7
    vpaddd	ymm6, ymm15, ymm6 # 1400311dc
    vpbroadcastd	ymm14, dword ptr [r11 + 0x4] # 1400311e0
    vpmaddwd	ymm15, ymm13, ymm14 # 1400311e6
    vpaddd	ymm7, ymm15, ymm7 # 1400311eb
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x20] # 1400311ef
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 1400311f5
    vpmaddwd	ymm15, ymm13, ymm14 # 1400311fb
    vpaddd	ymm4, ymm15, ymm4 # 140031200
    vpbroadcastd	ymm14, dword ptr [r10 + 0x8] # 140031204
    vpmaddwd	ymm15, ymm13, ymm14 # 14003120a
    vpaddd	ymm5, ymm15, ymm5 # 14003120f
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 140031213
    vpmaddwd	ymm15, ymm13, ymm14 # 140031219
    vpaddd	ymm6, ymm15, ymm6 # 14003121e
    vpbroadcastd	ymm14, dword ptr [r11 + 0x8] # 140031222
    vpmaddwd	ymm15, ymm13, ymm14 # 140031228
    vpaddd	ymm7, ymm15, ymm7 # 14003122d
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x30] # 140031231
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 140031237
    vpmaddwd	ymm15, ymm13, ymm14 # 14003123d
    vpaddd	ymm4, ymm15, ymm4 # 140031242
    vpbroadcastd	ymm14, dword ptr [r10 + 0xc] # 140031246
    vpmaddwd	ymm15, ymm13, ymm14 # 14003124c
    vpaddd	ymm5, ymm15, ymm5 # 140031251
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 140031255
    vpmaddwd	ymm15, ymm13, ymm14 # 14003125b
    vpaddd	ymm6, ymm15, ymm6 # 140031260
    vpbroadcastd	ymm14, dword ptr [r11 + 0xc] # 140031264
    vpmaddwd	ymm15, ymm13, ymm14 # 14003126a
    vpaddd	ymm7, ymm15, ymm7 # 14003126f
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x40] # 140031273
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 140031279
    vpmaddwd	ymm15, ymm13, ymm14 # 14003127f
    vpaddd	ymm4, ymm15, ymm4 # 140031284
    vpbroadcastd	ymm14, dword ptr [r10 + 0x10] # 140031288
    vpmaddwd	ymm15, ymm13, ymm14 # 14003128e
    vpaddd	ymm5, ymm15, ymm5 # 140031293
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 140031297
    vpmaddwd	ymm15, ymm13, ymm14 # 14003129d
    vpaddd	ymm6, ymm15, ymm6 # 1400312a2
    vpbroadcastd	ymm14, dword ptr [r11 + 0x10] # 1400312a6
    vpmaddwd	ymm15, ymm13, ymm14 # 1400312ac
    vpaddd	ymm7, ymm15, ymm7 # 1400312b1
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x50] # 1400312b5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 1400312bb
    vpmaddwd	ymm15, ymm13, ymm14 # 1400312c1
    vpaddd	ymm4, ymm15, ymm4 # 1400312c6
    vpbroadcastd	ymm14, dword ptr [r10 + 0x14] # 1400312ca
    vpmaddwd	ymm15, ymm13, ymm14 # 1400312d0
    vpaddd	ymm5, ymm15, ymm5 # 1400312d5
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 1400312d9
    vpmaddwd	ymm15, ymm13, ymm14 # 1400312df
    vpaddd	ymm6, ymm15, ymm6 # 1400312e4
    vpbroadcastd	ymm14, dword ptr [r11 + 0x14] # 1400312e8
    vpmaddwd	ymm15, ymm13, ymm14 # 1400312ee
    vpaddd	ymm7, ymm15, ymm7 # 1400312f3
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x60] # 1400312f7
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 1400312fd
    vpmaddwd	ymm15, ymm13, ymm14 # 140031303
    vpaddd	ymm4, ymm15, ymm4 # 140031308
    vpbroadcastd	ymm14, dword ptr [r10 + 0x18] # 14003130c
    vpmaddwd	ymm15, ymm13, ymm14 # 140031312
    vpaddd	ymm5, ymm15, ymm5 # 140031317
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14003131b
    vpmaddwd	ymm15, ymm13, ymm14 # 140031321
    vpaddd	ymm6, ymm15, ymm6 # 140031326
    vpbroadcastd	ymm14, dword ptr [r11 + 0x18] # 14003132a
    vpmaddwd	ymm15, ymm13, ymm14 # 140031330
    vpaddd	ymm7, ymm15, ymm7 # 140031335
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x70] # 140031339
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14003133f
    vpmaddwd	ymm15, ymm13, ymm14 # 140031345
    vpaddd	ymm4, ymm15, ymm4 # 14003134a
    vpbroadcastd	ymm14, dword ptr [r10 + 0x1c] # 14003134e
    vpmaddwd	ymm15, ymm13, ymm14 # 140031354
    vpaddd	ymm5, ymm15, ymm5 # 140031359
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14003135d
    vpmaddwd	ymm15, ymm13, ymm14 # 140031363
    vpaddd	ymm6, ymm15, ymm6 # 140031368
    vpbroadcastd	ymm14, dword ptr [r11 + 0x1c] # 14003136c
    vpmaddwd	ymm15, ymm13, ymm14 # 140031372
    vpaddd	ymm7, ymm15, ymm7 # 140031377
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x80] # 14003137b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 140031384
    vpmaddwd	ymm15, ymm13, ymm14 # 14003138a
    vpaddd	ymm4, ymm15, ymm4 # 14003138f
    vpbroadcastd	ymm14, dword ptr [r10 + 0x20] # 140031393
    vpmaddwd	ymm15, ymm13, ymm14 # 140031399
    vpaddd	ymm5, ymm15, ymm5 # 14003139e
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 1400313a2
    vpmaddwd	ymm15, ymm13, ymm14 # 1400313a8
    vpaddd	ymm6, ymm15, ymm6 # 1400313ad
    vpbroadcastd	ymm14, dword ptr [r11 + 0x20] # 1400313b1
    vpmaddwd	ymm15, ymm13, ymm14 # 1400313b7
    vpaddd	ymm7, ymm15, ymm7 # 1400313bc
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x90] # 1400313c0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 1400313c9
    vpmaddwd	ymm15, ymm13, ymm14 # 1400313cf
    vpaddd	ymm4, ymm15, ymm4 # 1400313d4
    vpbroadcastd	ymm14, dword ptr [r10 + 0x24] # 1400313d8
    vpmaddwd	ymm15, ymm13, ymm14 # 1400313de
    vpaddd	ymm5, ymm15, ymm5 # 1400313e3
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 1400313e7
    vpmaddwd	ymm15, ymm13, ymm14 # 1400313ed
    vpaddd	ymm6, ymm15, ymm6 # 1400313f2
    vpbroadcastd	ymm14, dword ptr [r11 + 0x24] # 1400313f6
    vpmaddwd	ymm15, ymm13, ymm14 # 1400313fc
    vpaddd	ymm7, ymm15, ymm7 # 140031401
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xa0] # 140031405
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14003140e
    vpmaddwd	ymm15, ymm13, ymm14 # 140031414
    vpaddd	ymm4, ymm15, ymm4 # 140031419
    vpbroadcastd	ymm14, dword ptr [r10 + 0x28] # 14003141d
    vpmaddwd	ymm15, ymm13, ymm14 # 140031423
    vpaddd	ymm5, ymm15, ymm5 # 140031428
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14003142c
    vpmaddwd	ymm15, ymm13, ymm14 # 140031432
    vpaddd	ymm6, ymm15, ymm6 # 140031437
    vpbroadcastd	ymm14, dword ptr [r11 + 0x28] # 14003143b
    vpmaddwd	ymm15, ymm13, ymm14 # 140031441
    vpaddd	ymm7, ymm15, ymm7 # 140031446
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xb0] # 14003144a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 140031453
    vpmaddwd	ymm15, ymm13, ymm14 # 140031459
    vpaddd	ymm4, ymm15, ymm4 # 14003145e
    vpbroadcastd	ymm14, dword ptr [r10 + 0x2c] # 140031462
    vpmaddwd	ymm15, ymm13, ymm14 # 140031468
    vpaddd	ymm5, ymm15, ymm5 # 14003146d
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 140031471
    vpmaddwd	ymm15, ymm13, ymm14 # 140031477
    vpaddd	ymm6, ymm15, ymm6 # 14003147c
    vpbroadcastd	ymm14, dword ptr [r11 + 0x2c] # 140031480
    vpmaddwd	ymm15, ymm13, ymm14 # 140031486
    vpaddd	ymm7, ymm15, ymm7 # 14003148b
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xc0] # 14003148f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 140031498
    vpmaddwd	ymm15, ymm13, ymm14 # 14003149e
    vpaddd	ymm4, ymm15, ymm4 # 1400314a3
    vpbroadcastd	ymm14, dword ptr [r10 + 0x30] # 1400314a7
    vpmaddwd	ymm15, ymm13, ymm14 # 1400314ad
    vpaddd	ymm5, ymm15, ymm5 # 1400314b2
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 1400314b6
    vpmaddwd	ymm15, ymm13, ymm14 # 1400314bc
    vpaddd	ymm6, ymm15, ymm6 # 1400314c1
    vpbroadcastd	ymm14, dword ptr [r11 + 0x30] # 1400314c5
    vpmaddwd	ymm15, ymm13, ymm14 # 1400314cb
    vpaddd	ymm7, ymm15, ymm7 # 1400314d0
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xd0] # 1400314d4
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 1400314dd
    vpmaddwd	ymm15, ymm13, ymm14 # 1400314e3
    vpaddd	ymm4, ymm15, ymm4 # 1400314e8
    vpbroadcastd	ymm14, dword ptr [r10 + 0x34] # 1400314ec
    vpmaddwd	ymm15, ymm13, ymm14 # 1400314f2
    vpaddd	ymm5, ymm15, ymm5 # 1400314f7
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 1400314fb
    vpmaddwd	ymm15, ymm13, ymm14 # 140031501
    vpaddd	ymm6, ymm15, ymm6 # 140031506
    vpbroadcastd	ymm14, dword ptr [r11 + 0x34] # 14003150a
    vpmaddwd	ymm15, ymm13, ymm14 # 140031510
    vpaddd	ymm7, ymm15, ymm7 # 140031515
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xe0] # 140031519
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 140031522
    vpmaddwd	ymm15, ymm13, ymm14 # 140031528
    vpaddd	ymm4, ymm15, ymm4 # 14003152d
    vpbroadcastd	ymm14, dword ptr [r10 + 0x38] # 140031531
    vpmaddwd	ymm15, ymm13, ymm14 # 140031537
    vpaddd	ymm5, ymm15, ymm5 # 14003153c
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 140031540
    vpmaddwd	ymm15, ymm13, ymm14 # 140031546
    vpaddd	ymm6, ymm15, ymm6 # 14003154b
    vpbroadcastd	ymm14, dword ptr [r11 + 0x38] # 14003154f
    vpmaddwd	ymm15, ymm13, ymm14 # 140031555
    vpaddd	ymm7, ymm15, ymm7 # 14003155a
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xf0] # 14003155e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 140031567
    vpmaddwd	ymm15, ymm13, ymm14 # 14003156d
    vpaddd	ymm4, ymm15, ymm4 # 140031572
    vpbroadcastd	ymm14, dword ptr [r10 + 0x3c] # 140031576
    vpmaddwd	ymm15, ymm13, ymm14 # 14003157c
    vpaddd	ymm5, ymm15, ymm5 # 140031581
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 140031585
    vpmaddwd	ymm15, ymm13, ymm14 # 14003158b
    vpaddd	ymm6, ymm15, ymm6 # 140031590
    vpbroadcastd	ymm14, dword ptr [r11 + 0x3c] # 140031594
    vpmaddwd	ymm15, ymm13, ymm14 # 14003159a
    vpaddd	ymm7, ymm15, ymm7 # 14003159f
    vmovups	ymm11, ymmword ptr [rcx + 0x100] # 1400315a3
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 1400315ab
    vcvtdq2ps	ymm4, ymm4 # 1400315b1
    vmulps	ymm4, ymm14, ymm4 # 1400315b5
    vmulps	ymm4, ymm11, ymm4 # 1400315b9
    vaddps	ymm0, ymm0, ymm4 # 1400315bd
    add	rdx, 0x48 # 1400315c1
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 1400315c5
    vcvtdq2ps	ymm5, ymm5 # 1400315cb
    vmulps	ymm5, ymm14, ymm5 # 1400315cf
    vmulps	ymm5, ymm11, ymm5 # 1400315d3
    vaddps	ymm1, ymm1, ymm5 # 1400315d7
    add	r10, 0x48 # 1400315db
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 1400315df
    vcvtdq2ps	ymm6, ymm6 # 1400315e5
    vmulps	ymm6, ymm14, ymm6 # 1400315e9
    vmulps	ymm6, ymm11, ymm6 # 1400315ed
    vaddps	ymm2, ymm2, ymm6 # 1400315f1
    add	rax, 0x48 # 1400315f5
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 1400315f9
    vcvtdq2ps	ymm7, ymm7 # 1400315ff
    vmulps	ymm7, ymm14, ymm7 # 140031603
    vmulps	ymm7, ymm11, ymm7 # 140031607
    vaddps	ymm3, ymm3, ymm7 # 14003160b
    add	r11, 0x48 # 14003160f
    add	rcx, 0x120 # 140031613
    dec	r8 # 14003161a
    jne .Lexpanded4 # 14003161d
# LLVM-MCA-END expanded4
