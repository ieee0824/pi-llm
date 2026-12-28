.intel_syntax noprefix
.Lloop:
    xor	r9d, r9d # 140025a67
    sub	r9d, dword ptr [r10 - 0x4] # 140025a6a
    vmovd	xmm3, r9d # 140025a6e
    vpbroadcastd	ymm5, xmm3 # 140025a73
    vmovdqu	xmm3, xmmword ptr [rbx - 0x40] # 140025a78
    vmovdqu	xmm6, xmmword ptr [rbx - 0x30] # 140025a7d
    vmovdqu	xmm4, xmmword ptr [rbx - 0x20] # 140025a82
    vinserti128	ymm7, ymm3, xmmword ptr [rbx + rcx - 0x40], 0x1 # 140025a87
    vmovdqu	xmm3, xmmword ptr [rbx - 0x10] # 140025a8f
    vpsrlw	ymm8, ymm7, 0x4 # 140025a94
    vpsrlw	ymm9, ymm7, 0x8 # 140025a99
    vpsrlw	ymm10, ymm7, 0xc # 140025a9e
    vpbroadcastd	ymm11, dword ptr [r10 - 0x44] # 140025aa3
    vpand	ymm7, ymm7, ymm0 # 140025aa9
    vpmaddwd	ymm7, ymm11, ymm7 # 140025aad
    vpaddd	ymm5, ymm7, ymm5 # 140025ab1
    vpbroadcastd	ymm7, dword ptr [r10 - 0x40] # 140025ab5
    vpand	ymm8, ymm8, ymm0 # 140025abb
    vpmaddwd	ymm7, ymm8, ymm7 # 140025abf
    vpaddd	ymm5, ymm5, ymm7 # 140025ac3
    vpbroadcastd	ymm7, dword ptr [r10 - 0x3c] # 140025ac7
    vpand	ymm8, ymm9, ymm0 # 140025acd
    vpmaddwd	ymm7, ymm8, ymm7 # 140025ad1
    vpbroadcastd	ymm8, dword ptr [r10 - 0x38] # 140025ad5
    vpmaddwd	ymm8, ymm10, ymm8 # 140025adb
    vpaddd	ymm7, ymm8, ymm7 # 140025ae0
    vinserti128	ymm6, ymm6, xmmword ptr [rbx + rcx - 0x30], 0x1 # 140025ae4
    vpaddd	ymm5, ymm5, ymm7 # 140025aec
    vpsrlw	ymm7, ymm6, 0x4 # 140025af0
    vpsrlw	ymm8, ymm6, 0x8 # 140025af5
    vpsrlw	ymm9, ymm6, 0xc # 140025afa
    vpbroadcastd	ymm10, dword ptr [r10 - 0x34] # 140025aff
    vpand	ymm6, ymm6, ymm0 # 140025b05
    vpmaddwd	ymm6, ymm10, ymm6 # 140025b09
    vpbroadcastd	ymm10, dword ptr [r10 - 0x30] # 140025b0d
    vpand	ymm7, ymm7, ymm0 # 140025b13
    vpmaddwd	ymm7, ymm10, ymm7 # 140025b17
    vpaddd	ymm6, ymm6, ymm7 # 140025b1b
    vpbroadcastd	ymm7, dword ptr [r10 - 0x2c] # 140025b1f
    vpand	ymm8, ymm8, ymm0 # 140025b25
    vpmaddwd	ymm7, ymm8, ymm7 # 140025b29
    vpaddd	ymm6, ymm6, ymm7 # 140025b2d
    vpbroadcastd	ymm7, dword ptr [r10 - 0x28] # 140025b31
    vpaddd	ymm5, ymm5, ymm6 # 140025b37
    vpmaddwd	ymm6, ymm9, ymm7 # 140025b3b
    vinserti128	ymm4, ymm4, xmmword ptr [rbx + rcx - 0x20], 0x1 # 140025b3f
    vpsrlw	ymm7, ymm4, 0x4 # 140025b47
    vpsrlw	ymm8, ymm4, 0x8 # 140025b4c
    vpbroadcastd	ymm9, dword ptr [r10 - 0x24] # 140025b51
    vpsrlw	ymm10, ymm4, 0xc # 140025b57
    vpand	ymm4, ymm4, ymm0 # 140025b5c
    vpmaddwd	ymm4, ymm9, ymm4 # 140025b60
    vpaddd	ymm4, ymm6, ymm4 # 140025b64
    vpbroadcastd	ymm6, dword ptr [r10 - 0x20] # 140025b68
    vpand	ymm7, ymm7, ymm0 # 140025b6e
    vpmaddwd	ymm6, ymm7, ymm6 # 140025b72
    vpaddd	ymm4, ymm4, ymm6 # 140025b76
    vpbroadcastd	ymm6, dword ptr [r10 - 0x1c] # 140025b7a
    vpand	ymm7, ymm8, ymm0 # 140025b80
    vpmaddwd	ymm6, ymm7, ymm6 # 140025b84
    vpaddd	ymm4, ymm4, ymm6 # 140025b88
    vpbroadcastd	ymm6, dword ptr [r10 - 0x18] # 140025b8c
    vpmaddwd	ymm6, ymm10, ymm6 # 140025b92
    vpaddd	ymm4, ymm4, ymm6 # 140025b96
    vinserti128	ymm3, ymm3, xmmword ptr [rbx + rcx - 0x10], 0x1 # 140025b9a
    vpaddd	ymm4, ymm5, ymm4 # 140025ba2
    vpsrlw	ymm5, ymm3, 0x4 # 140025ba6
    vpsrlw	ymm6, ymm3, 0x8 # 140025bab
    vpsrlw	ymm7, ymm3, 0xc # 140025bb0
    vpbroadcastd	ymm8, dword ptr [r10 - 0x14] # 140025bb5
    vpand	ymm3, ymm3, ymm0 # 140025bbb
    vpmaddwd	ymm3, ymm8, ymm3 # 140025bbf
    vpbroadcastd	ymm8, dword ptr [r10 - 0x10] # 140025bc3
    vpand	ymm5, ymm5, ymm0 # 140025bc9
    vpmaddwd	ymm5, ymm8, ymm5 # 140025bcd
    vpaddd	ymm3, ymm3, ymm5 # 140025bd1
    vpbroadcastd	ymm5, dword ptr [r10 - 0xc] # 140025bd5
    vpand	ymm6, ymm6, ymm0 # 140025bdb
    vpmaddwd	ymm5, ymm6, ymm5 # 140025bdf
    vpaddd	ymm3, ymm3, ymm5 # 140025be3
    vpbroadcastd	ymm5, dword ptr [r10 - 0x8] # 140025be7
    vpmaddwd	ymm5, ymm7, ymm5 # 140025bed
    vpaddd	ymm3, ymm3, ymm5 # 140025bf1
    vpaddd	ymm3, ymm4, ymm3 # 140025bf5
    vcvtdq2ps	ymm3, ymm3 # 140025bf9
    vbroadcastss	ymm4, dword ptr [r10] # 140025bfd
    vmulps	ymm3, ymm4, ymm3 # 140025c02
    vmulps	ymm2, ymm2, ymm3 # 140025c06
    vaddps	ymm1, ymm1, ymm2 # 140025c0a
    add	rbx, rax # 140025c0e
    add	r10, 0x48 # 140025c11
    dec	rdx # 140025c15
    je .Lloop # 140025c18
    cmp	rax, 0x50 # 140025c1a
    jne .Lloop # 140025c1e
    vmovdqu	xmm2, xmmword ptr [rbx] # 140025c24
    vinserti128	ymm2, ymm2, xmmword ptr [rbx + rcx], 0x1 # 140025c28
    jmp .Lloop # 140025c2f
