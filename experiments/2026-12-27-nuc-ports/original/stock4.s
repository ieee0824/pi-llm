.intel_syntax noprefix
.Lloop:
    lea	r11, [r15 + rax] # 140023a30
    cmp	r11, rdx # 140023a34
    jae .Lloop # 140023a37
    lea	rcx, [rbx + rax] # 140023a3d
    cmp	rcx, rdx # 140023a41
    jae .Lloop # 140023a44
    lea	rcx, [r15 + 2*r15] # 140023a4a
    lea	r11, [rcx + rax] # 140023a4e
    cmp	r11, rdx # 140023a52
    jae .Lloop # 140023a55
    cmp	rdi, 0x50 # 140023a5b
    vmovdqu	ymmword ptr [rsp + 0x110], ymm1 # 140023a5f
    vmovdqu	ymmword ptr [rsp + 0x130], ymm2 # 140023a68
    vmovups	ymmword ptr [rsp + 0xd0], ymm4 # 140023a71
    vmovups	ymmword ptr [rsp + 0xf0], ymm6 # 140023a7a
    jne .Lloop # 140023a83
    vmovdqu	ymm5, ymmword ptr [r13] # 140023a85
    jmp .Lloop # 140023a8b
    xor	r11d, r11d # 140023a9b
    sub	r11d, dword ptr [r12 + r9 - 0x4] # 140023a9e
    vmovd	xmm0, r11d # 140023aa3
    vpbroadcastd	ymm0, xmm0 # 140023aa8
    xor	r11d, r11d # 140023aad
    sub	r11d, dword ptr [r12 + rbp - 0x4] # 140023ab0
    vmovd	xmm1, r11d # 140023ab5
    vpbroadcastd	ymm1, xmm1 # 140023aba
    xor	r11d, r11d # 140023abf
    sub	r11d, dword ptr [r12 + r10 - 0x4] # 140023ac2
    xor	ecx, ecx # 140023ac7
    sub	ecx, dword ptr [r12 + rsi - 0x4] # 140023ac9
    vmovd	xmm2, r11d # 140023ace
    vpbroadcastd	ymm13, xmm2 # 140023ad3
    vmovd	xmm2, ecx # 140023ad8
    vpbroadcastd	ymm11, xmm2 # 140023adc
    vmovdqu	ymm2, ymmword ptr [r13 - 0x80] # 140023ae1
    vmovdqu	ymm7, ymmword ptr [r13 - 0x60] # 140023ae7
    vmovdqu	ymm6, ymmword ptr [r13 - 0x40] # 140023aed
    vpsrlw	ymm9, ymm2, 0xc # 140023af3
    vpsrlw	ymm3, ymm2, 0x8 # 140023af8
    vpsrlw	ymm8, ymm2, 0x4 # 140023afd
    vpbroadcastd	ymm10, dword ptr [r12 + r9 - 0x44] # 140023b02
    vpbroadcastw	ymm4, word ptr [rip + 0x37bc6] # 140023b09
    vpand	ymm12, ymm2, ymm4 # 140023b12
    vpmaddwd	ymm2, ymm12, ymm10 # 140023b16
    vpaddd	ymm0, ymm2, ymm0 # 140023b1b
    vpbroadcastd	ymm2, dword ptr [r12 + r9 - 0x40] # 140023b1f
    vpand	ymm15, ymm8, ymm4 # 140023b26
    vpmaddwd	ymm2, ymm15, ymm2 # 140023b2a
    vpbroadcastd	ymm8, dword ptr [r12 + r9 - 0x3c] # 140023b2e
    vpaddd	ymm2, ymm0, ymm2 # 140023b35
    vpand	ymm0, ymm3, ymm4 # 140023b39
    vpbroadcastd	ymm3, dword ptr [r12 + r9 - 0x38] # 140023b3d
    vpmaddwd	ymm8, ymm8, ymm0 # 140023b44
    vpmaddwd	ymm3, ymm9, ymm3 # 140023b48
    vpaddd	ymm3, ymm8, ymm3 # 140023b4c
    vpaddd	ymm10, ymm2, ymm3 # 140023b50
    vpbroadcastd	ymm2, dword ptr [r12 + rbp - 0x44] # 140023b54
    vpmaddwd	ymm2, ymm12, ymm2 # 140023b5b
    vpaddd	ymm1, ymm2, ymm1 # 140023b5f
    vpbroadcastd	ymm2, dword ptr [r12 + rbp - 0x40] # 140023b63
    vpmaddwd	ymm2, ymm15, ymm2 # 140023b6a
    vpaddd	ymm1, ymm1, ymm2 # 140023b6e
    vpbroadcastd	ymm2, dword ptr [r12 + rbp - 0x3c] # 140023b72
    vpbroadcastd	ymm3, dword ptr [r12 + rbp - 0x38] # 140023b79
    vpmaddwd	ymm2, ymm0, ymm2 # 140023b80
    vpmaddwd	ymm3, ymm9, ymm3 # 140023b84
    vpaddd	ymm2, ymm2, ymm3 # 140023b88
    vpaddd	ymm8, ymm1, ymm2 # 140023b8c
    vpbroadcastd	ymm1, dword ptr [r12 + r10 - 0x44] # 140023b90
    vpmaddwd	ymm1, ymm12, ymm1 # 140023b97
    vpaddd	ymm1, ymm13, ymm1 # 140023b9b
    vpbroadcastd	ymm2, dword ptr [r12 + r10 - 0x40] # 140023b9f
    vpmaddwd	ymm2, ymm15, ymm2 # 140023ba6
    vpaddd	ymm1, ymm1, ymm2 # 140023baa
    vpbroadcastd	ymm2, dword ptr [r12 + r10 - 0x3c] # 140023bae
    vpbroadcastd	ymm3, dword ptr [r12 + r10 - 0x38] # 140023bb5
    vpmaddwd	ymm2, ymm0, ymm2 # 140023bbc
    vpmaddwd	ymm3, ymm9, ymm3 # 140023bc0
    vpaddd	ymm2, ymm2, ymm3 # 140023bc4
    vpaddd	ymm14, ymm1, ymm2 # 140023bc8
    vpbroadcastd	ymm1, dword ptr [r12 + rsi - 0x44] # 140023bcc
    vpmaddwd	ymm1, ymm12, ymm1 # 140023bd3
    vpaddd	ymm1, ymm11, ymm1 # 140023bd7
    vpbroadcastd	ymm2, dword ptr [r12 + rsi - 0x40] # 140023bdb
    vpmaddwd	ymm2, ymm15, ymm2 # 140023be2
    vpaddd	ymm1, ymm1, ymm2 # 140023be6
    vpbroadcastd	ymm2, dword ptr [r12 + rsi - 0x3c] # 140023bea
    vpbroadcastd	ymm3, dword ptr [r12 + rsi - 0x38] # 140023bf1
    vpmaddwd	ymm0, ymm0, ymm2 # 140023bf8
    vpmaddwd	ymm2, ymm9, ymm3 # 140023bfc
    vpaddd	ymm0, ymm0, ymm2 # 140023c00
    vpaddd	ymm12, ymm1, ymm0 # 140023c04
    vpsrlw	ymm13, ymm7, 0xc # 140023c08
    vpsrlw	ymm1, ymm7, 0x8 # 140023c0d
    vpbroadcastd	ymm2, dword ptr [r12 + r9 - 0x34] # 140023c12
    vpsrlw	ymm3, ymm7, 0x4 # 140023c19
    vpand	ymm0, ymm7, ymm4 # 140023c1e
    vpbroadcastd	ymm7, dword ptr [r12 + r9 - 0x30] # 140023c22
    vpmaddwd	ymm9, ymm0, ymm2 # 140023c29
    vpand	ymm2, ymm3, ymm4 # 140023c2d
    vpmaddwd	ymm3, ymm2, ymm7 # 140023c31
    vpaddd	ymm7, ymm9, ymm3 # 140023c35
    vpbroadcastd	ymm9, dword ptr [r12 + r9 - 0x2c] # 140023c39
    vpand	ymm3, ymm1, ymm4 # 140023c40
    vpmaddwd	ymm1, ymm9, ymm3 # 140023c44
    vpaddd	ymm1, ymm7, ymm1 # 140023c48
    vpaddd	ymm9, ymm10, ymm1 # 140023c4c
    vpbroadcastd	ymm1, dword ptr [r12 + r9 - 0x28] # 140023c50
    vpmaddwd	ymm15, ymm13, ymm1 # 140023c57
    vpbroadcastd	ymm1, dword ptr [r12 + rbp - 0x34] # 140023c5b
    vpmaddwd	ymm1, ymm0, ymm1 # 140023c62
    vpbroadcastd	ymm7, dword ptr [r12 + rbp - 0x30] # 140023c66
    vpmaddwd	ymm7, ymm2, ymm7 # 140023c6d
    vpaddd	ymm1, ymm1, ymm7 # 140023c71
    vpbroadcastd	ymm7, dword ptr [r12 + rbp - 0x2c] # 140023c75
    vpmaddwd	ymm7, ymm3, ymm7 # 140023c7c
    vpaddd	ymm1, ymm1, ymm7 # 140023c80
    vpbroadcastd	ymm7, dword ptr [r12 + rbp - 0x28] # 140023c84
    vpbroadcastd	ymm10, dword ptr [r12 + r10 - 0x34] # 140023c8b
    vpaddd	ymm11, ymm8, ymm1 # 140023c92
    vpmaddwd	ymm1, ymm10, ymm0 # 140023c96
    vpbroadcastd	ymm8, dword ptr [r12 + r10 - 0x30] # 140023c9a
    vpmaddwd	ymm8, ymm8, ymm2 # 140023ca1
    vpaddd	ymm8, ymm8, ymm1 # 140023ca5
    vpbroadcastd	ymm10, dword ptr [r12 + r10 - 0x2c] # 140023ca9
    vpmaddwd	ymm1, ymm13, ymm7 # 140023cb0
    vpmaddwd	ymm7, ymm10, ymm3 # 140023cb4
    vpaddd	ymm7, ymm8, ymm7 # 140023cb8
    vpaddd	ymm7, ymm14, ymm7 # 140023cbc
    vpbroadcastd	ymm8, dword ptr [r12 + r10 - 0x28] # 140023cc0
    vpbroadcastd	ymm10, dword ptr [r12 + rsi - 0x34] # 140023cc7
    vpmaddwd	ymm14, ymm13, ymm8 # 140023cce
    vpmaddwd	ymm0, ymm10, ymm0 # 140023cd3
    vpbroadcastd	ymm8, dword ptr [r12 + rsi - 0x30] # 140023cd7
    vpmaddwd	ymm2, ymm8, ymm2 # 140023cde
    vpaddd	ymm0, ymm0, ymm2 # 140023ce2
    vpbroadcastd	ymm2, dword ptr [r12 + rsi - 0x2c] # 140023ce6
    vpmaddwd	ymm2, ymm3, ymm2 # 140023ced
    vpaddd	ymm0, ymm0, ymm2 # 140023cf1
    vpbroadcastd	ymm2, dword ptr [r12 + rsi - 0x28] # 140023cf5
    vpaddd	ymm8, ymm12, ymm0 # 140023cfc
    vpmaddwd	ymm12, ymm13, ymm2 # 140023d00
    vpsrlw	ymm10, ymm6, 0xc # 140023d04
    vpsrlw	ymm0, ymm6, 0x4 # 140023d09
    vpbroadcastd	ymm2, dword ptr [r12 + r9 - 0x24] # 140023d0e
    vpand	ymm13, ymm6, ymm4 # 140023d15
    vpmaddwd	ymm2, ymm13, ymm2 # 140023d19
    vpaddd	ymm2, ymm15, ymm2 # 140023d1d
    vpbroadcastd	ymm3, dword ptr [r12 + r9 - 0x20] # 140023d21
    vpand	ymm15, ymm0, ymm4 # 140023d28
    vpmaddwd	ymm0, ymm15, ymm3 # 140023d2c
    vpaddd	ymm2, ymm2, ymm0 # 140023d30
    vpbroadcastd	ymm3, dword ptr [r12 + r9 - 0x1c] # 140023d34
    vpsrlw	ymm0, ymm6, 0x8 # 140023d3b
    vpand	ymm0, ymm0, ymm4 # 140023d40
    vpmaddwd	ymm3, ymm0, ymm3 # 140023d44
    vpaddd	ymm2, ymm2, ymm3 # 140023d48
    vpbroadcastd	ymm3, dword ptr [r12 + r9 - 0x18] # 140023d4c
    vpmaddwd	ymm3, ymm10, ymm3 # 140023d53
    vpaddd	ymm2, ymm2, ymm3 # 140023d57
    vpaddd	ymm6, ymm9, ymm2 # 140023d5b
    vpbroadcastd	ymm2, dword ptr [r12 + rbp - 0x24] # 140023d5f
    vpmaddwd	ymm2, ymm13, ymm2 # 140023d66
    vpaddd	ymm1, ymm1, ymm2 # 140023d6a
    vpbroadcastd	ymm2, dword ptr [r12 + rbp - 0x20] # 140023d6e
    vpmaddwd	ymm2, ymm15, ymm2 # 140023d75
    vpaddd	ymm1, ymm1, ymm2 # 140023d79
    vpbroadcastd	ymm2, dword ptr [r12 + rbp - 0x1c] # 140023d7d
    vpmaddwd	ymm2, ymm0, ymm2 # 140023d84
    vpaddd	ymm1, ymm1, ymm2 # 140023d88
    vpbroadcastd	ymm2, dword ptr [r12 + rbp - 0x18] # 140023d8c
    vpmaddwd	ymm2, ymm10, ymm2 # 140023d93
    vpaddd	ymm1, ymm1, ymm2 # 140023d97
    vpaddd	ymm9, ymm11, ymm1 # 140023d9b
    vpbroadcastd	ymm1, dword ptr [r12 + r10 - 0x24] # 140023d9f
    vpmaddwd	ymm1, ymm13, ymm1 # 140023da6
    vpaddd	ymm1, ymm14, ymm1 # 140023daa
    vpbroadcastd	ymm2, dword ptr [r12 + r10 - 0x20] # 140023dae
    vpmaddwd	ymm2, ymm15, ymm2 # 140023db5
    vpaddd	ymm1, ymm1, ymm2 # 140023db9
    vpbroadcastd	ymm2, dword ptr [r12 + r10 - 0x1c] # 140023dbd
    vpmaddwd	ymm2, ymm0, ymm2 # 140023dc4
    vpaddd	ymm1, ymm1, ymm2 # 140023dc8
    vpbroadcastd	ymm2, dword ptr [r12 + r10 - 0x18] # 140023dcc
    vpmaddwd	ymm2, ymm10, ymm2 # 140023dd3
    vpaddd	ymm1, ymm1, ymm2 # 140023dd7
    vpbroadcastd	ymm2, dword ptr [r12 + rsi - 0x24] # 140023ddb
    vpaddd	ymm7, ymm7, ymm1 # 140023de2
    vpmaddwd	ymm1, ymm13, ymm2 # 140023de6
    vmovdqu	ymm2, ymmword ptr [r13 - 0x20] # 140023dea
    vpaddd	ymm1, ymm12, ymm1 # 140023df0
    vpbroadcastd	ymm3, dword ptr [r12 + rsi - 0x20] # 140023df4
    vpmaddwd	ymm3, ymm15, ymm3 # 140023dfb
    vpaddd	ymm1, ymm1, ymm3 # 140023dff
    vpbroadcastd	ymm3, dword ptr [r12 + rsi - 0x1c] # 140023e03
    vpmaddwd	ymm0, ymm0, ymm3 # 140023e0a
    vpaddd	ymm0, ymm1, ymm0 # 140023e0e
    vpbroadcastd	ymm1, dword ptr [r12 + rsi - 0x18] # 140023e12
    vpmaddwd	ymm1, ymm10, ymm1 # 140023e19
    vpaddd	ymm0, ymm0, ymm1 # 140023e1d
    vpaddd	ymm8, ymm8, ymm0 # 140023e21
    vpsrlw	ymm10, ymm2, 0xc # 140023e25
    vpsrlw	ymm3, ymm2, 0x8 # 140023e2a
    vpsrlw	ymm1, ymm2, 0x4 # 140023e2f
    vpbroadcastd	ymm11, dword ptr [r12 + r9 - 0x14] # 140023e34
    vpand	ymm0, ymm2, ymm4 # 140023e3b
    vpmaddwd	ymm2, ymm11, ymm0 # 140023e3f
    vpbroadcastd	ymm11, dword ptr [r12 + r9 - 0x10] # 140023e43
    vpand	ymm1, ymm1, ymm4 # 140023e4a
    vpmaddwd	ymm11, ymm11, ymm1 # 140023e4e
    vpaddd	ymm2, ymm11, ymm2 # 140023e52
    vpbroadcastd	ymm12, dword ptr [r12 + r9 - 0xc] # 140023e56
    vpand	ymm11, ymm3, ymm4 # 140023e5d
    vpmaddwd	ymm3, ymm11, ymm12 # 140023e61
    vpaddd	ymm2, ymm2, ymm3 # 140023e66
    vpbroadcastd	ymm3, dword ptr [r12 + r9 - 0x8] # 140023e6a
    vpmaddwd	ymm3, ymm10, ymm3 # 140023e71
    vpaddd	ymm2, ymm2, ymm3 # 140023e75
    vpbroadcastd	ymm3, dword ptr [r12 + rbp - 0x14] # 140023e79
    vpaddd	ymm6, ymm6, ymm2 # 140023e80
    vpmaddwd	ymm2, ymm0, ymm3 # 140023e84
    vpbroadcastd	ymm3, dword ptr [r12 + rbp - 0x10] # 140023e88
    vpmaddwd	ymm3, ymm1, ymm3 # 140023e8f
    vpaddd	ymm2, ymm2, ymm3 # 140023e93
    vpbroadcastd	ymm3, dword ptr [r12 + rbp - 0xc] # 140023e97
    vpmaddwd	ymm3, ymm11, ymm3 # 140023e9e
    vpaddd	ymm2, ymm2, ymm3 # 140023ea2
    vpbroadcastd	ymm3, dword ptr [r12 + rbp - 0x8] # 140023ea6
    vpmaddwd	ymm3, ymm10, ymm3 # 140023ead
    vpaddd	ymm2, ymm2, ymm3 # 140023eb1
    vpbroadcastd	ymm3, dword ptr [r12 + r10 - 0x14] # 140023eb5
    vpaddd	ymm2, ymm9, ymm2 # 140023ebc
    vpmaddwd	ymm3, ymm0, ymm3 # 140023ec0
    vpbroadcastd	ymm9, dword ptr [r12 + r10 - 0x10] # 140023ec4
    vpmaddwd	ymm9, ymm9, ymm1 # 140023ecb
    vpaddd	ymm3, ymm9, ymm3 # 140023ecf
    vpbroadcastd	ymm9, dword ptr [r12 + r10 - 0xc] # 140023ed3
    vpmaddwd	ymm9, ymm11, ymm9 # 140023eda
    vpaddd	ymm3, ymm9, ymm3 # 140023edf
    vpbroadcastd	ymm9, dword ptr [r12 + r10 - 0x8] # 140023ee3
    vpmaddwd	ymm9, ymm10, ymm9 # 140023eea
    vpaddd	ymm3, ymm9, ymm3 # 140023eef
    vpbroadcastd	ymm9, dword ptr [r12 + rsi - 0x14] # 140023ef3
    vpaddd	ymm3, ymm7, ymm3 # 140023efa
    vpmaddwd	ymm0, ymm9, ymm0 # 140023efe
    vpbroadcastd	ymm7, dword ptr [r12 + rsi - 0x10] # 140023f02
    vpmaddwd	ymm1, ymm1, ymm7 # 140023f09
    vpaddd	ymm0, ymm0, ymm1 # 140023f0d
    vpbroadcastd	ymm1, dword ptr [r12 + rsi - 0xc] # 140023f11
    vpmaddwd	ymm1, ymm11, ymm1 # 140023f18
    vpaddd	ymm0, ymm0, ymm1 # 140023f1c
    vpbroadcastd	ymm1, dword ptr [r12 + rsi - 0x8] # 140023f20
    vpmaddwd	ymm1, ymm10, ymm1 # 140023f27
    vpaddd	ymm0, ymm0, ymm1 # 140023f2b
    vbroadcastss	ymm1, dword ptr [r12 + r9] # 140023f2f
    vpaddd	ymm0, ymm8, ymm0 # 140023f35
    vcvtdq2ps	ymm6, ymm6 # 140023f39
    vmulps	ymm1, ymm1, ymm6 # 140023f3d
    vmulps	ymm1, ymm1, ymm5 # 140023f41
    vmovups	ymm6, ymmword ptr [rsp + 0xf0] # 140023f45
    vaddps	ymm6, ymm6, ymm1 # 140023f4e
    vbroadcastss	ymm1, dword ptr [r12 + rbp] # 140023f52
    vcvtdq2ps	ymm2, ymm2 # 140023f58
    vmulps	ymm1, ymm1, ymm2 # 140023f5c
    vmulps	ymm1, ymm1, ymm5 # 140023f60
    vbroadcastss	ymm2, dword ptr [r12 + r10] # 140023f64
    vmovups	ymm4, ymmword ptr [rsp + 0xd0] # 140023f6a
    vaddps	ymm4, ymm4, ymm1 # 140023f73
    vcvtdq2ps	ymm1, ymm3 # 140023f77
    vmulps	ymm1, ymm2, ymm1 # 140023f7b
    vmulps	ymm1, ymm1, ymm5 # 140023f7f
    vmovups	ymm2, ymmword ptr [rsp + 0x130] # 140023f83
    vaddps	ymm2, ymm2, ymm1 # 140023f8c
    vbroadcastss	ymm1, dword ptr [r12 + rsi] # 140023f90
    vcvtdq2ps	ymm0, ymm0 # 140023f96
    vmulps	ymm0, ymm1, ymm0 # 140023f9a
    vmulps	ymm0, ymm0, ymm5 # 140023f9e
    vmovups	ymm1, ymmword ptr [rsp + 0x110] # 140023fa2
    vaddps	ymm1, ymm1, ymm0 # 140023fab
    cmp	r8, rax # 140023faf
    je .Lloop # 140023fb2
    inc	rax # 140023fb4
    add	r13, rdi # 140023fb7
    add	r13, rdi # 140023fba
    add	r12, 0x48 # 140023fbd
    cmp	rdx, rax # 140023fc1
    jne .Lloop # 140023fc4
