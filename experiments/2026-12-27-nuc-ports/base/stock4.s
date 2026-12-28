.intel_syntax noprefix
.Lloop:
    lea	rdi, [rax + r9] # 1400247a0
    cmp	rdi, rdx # 1400247a4
    jae .Lloop # 1400247a7
    lea	rcx, [r9 + rbp] # 1400247ad
    cmp	rcx, rdx # 1400247b1
    jae .Lloop # 1400247b4
    lea	rcx, [rax + 2*rax] # 1400247ba
    lea	rdi, [rcx + r9] # 1400247be
    cmp	rdi, rdx # 1400247c2
    jae .Lloop # 1400247c5
    cmp	r14, 0x50 # 1400247cb
    vmovdqu	ymmword ptr [rsp + 0x130], ymm1 # 1400247cf
    vmovups	ymmword ptr [rsp + 0xf0], ymm2 # 1400247d8
    vmovups	ymmword ptr [rsp + 0x110], ymm4 # 1400247e1
    vmovups	ymmword ptr [rsp + 0x190], ymm6 # 1400247ea
    jne .Lloop # 1400247f3
    vmovdqu	ymm5, ymmword ptr [r8] # 1400247f5
    jmp .Lloop # 1400247fa
    xor	edi, edi # 14002480a
    sub	edi, dword ptr [r10 + r13 - 0x4] # 14002480c
    vmovd	xmm0, edi # 140024811
    vpbroadcastd	ymm0, xmm0 # 140024815
    xor	edi, edi # 14002481a
    sub	edi, dword ptr [r10 + r11 - 0x4] # 14002481c
    vmovd	xmm1, edi # 140024821
    vpbroadcastd	ymm1, xmm1 # 140024825
    xor	edi, edi # 14002482a
    sub	edi, dword ptr [r10 + rsi - 0x4] # 14002482c
    xor	ecx, ecx # 140024831
    sub	ecx, dword ptr [r10 + rbx - 0x4] # 140024833
    vmovd	xmm2, edi # 140024838
    vpbroadcastd	ymm13, xmm2 # 14002483c
    vmovd	xmm2, ecx # 140024841
    vpbroadcastd	ymm11, xmm2 # 140024845
    vmovdqu	ymm2, ymmword ptr [r8 - 0x80] # 14002484a
    vmovdqu	ymm7, ymmword ptr [r8 - 0x60] # 140024850
    vmovdqu	ymm6, ymmword ptr [r8 - 0x40] # 140024856
    vpsrlw	ymm9, ymm2, 0xc # 14002485c
    vpsrlw	ymm3, ymm2, 0x8 # 140024861
    vpsrlw	ymm8, ymm2, 0x4 # 140024866
    vpbroadcastd	ymm10, dword ptr [r10 + r13 - 0x44] # 14002486b
    vpbroadcastw	ymm4, word ptr [rip + 0x38e5d] # 140024872
    vpand	ymm12, ymm2, ymm4 # 14002487b
    vpmaddwd	ymm2, ymm12, ymm10 # 14002487f
    vpaddd	ymm0, ymm2, ymm0 # 140024884
    vpbroadcastd	ymm2, dword ptr [r10 + r13 - 0x40] # 140024888
    vpand	ymm15, ymm8, ymm4 # 14002488f
    vpmaddwd	ymm2, ymm15, ymm2 # 140024893
    vpbroadcastd	ymm8, dword ptr [r10 + r13 - 0x3c] # 140024897
    vpaddd	ymm2, ymm0, ymm2 # 14002489e
    vpand	ymm0, ymm3, ymm4 # 1400248a2
    vpbroadcastd	ymm3, dword ptr [r10 + r13 - 0x38] # 1400248a6
    vpmaddwd	ymm8, ymm8, ymm0 # 1400248ad
    vpmaddwd	ymm3, ymm9, ymm3 # 1400248b1
    vpaddd	ymm3, ymm8, ymm3 # 1400248b5
    vpaddd	ymm10, ymm2, ymm3 # 1400248b9
    vpbroadcastd	ymm2, dword ptr [r10 + r11 - 0x44] # 1400248bd
    vpmaddwd	ymm2, ymm12, ymm2 # 1400248c4
    vpaddd	ymm1, ymm2, ymm1 # 1400248c8
    vpbroadcastd	ymm2, dword ptr [r10 + r11 - 0x40] # 1400248cc
    vpmaddwd	ymm2, ymm15, ymm2 # 1400248d3
    vpaddd	ymm1, ymm1, ymm2 # 1400248d7
    vpbroadcastd	ymm2, dword ptr [r10 + r11 - 0x3c] # 1400248db
    vpbroadcastd	ymm3, dword ptr [r10 + r11 - 0x38] # 1400248e2
    vpmaddwd	ymm2, ymm0, ymm2 # 1400248e9
    vpmaddwd	ymm3, ymm9, ymm3 # 1400248ed
    vpaddd	ymm2, ymm2, ymm3 # 1400248f1
    vpaddd	ymm8, ymm1, ymm2 # 1400248f5
    vpbroadcastd	ymm1, dword ptr [r10 + rsi - 0x44] # 1400248f9
    vpmaddwd	ymm1, ymm12, ymm1 # 140024900
    vpaddd	ymm1, ymm13, ymm1 # 140024904
    vpbroadcastd	ymm2, dword ptr [r10 + rsi - 0x40] # 140024908
    vpmaddwd	ymm2, ymm15, ymm2 # 14002490f
    vpaddd	ymm1, ymm1, ymm2 # 140024913
    vpbroadcastd	ymm2, dword ptr [r10 + rsi - 0x3c] # 140024917
    vpbroadcastd	ymm3, dword ptr [r10 + rsi - 0x38] # 14002491e
    vpmaddwd	ymm2, ymm0, ymm2 # 140024925
    vpmaddwd	ymm3, ymm9, ymm3 # 140024929
    vpaddd	ymm2, ymm2, ymm3 # 14002492d
    vpaddd	ymm14, ymm1, ymm2 # 140024931
    vpbroadcastd	ymm1, dword ptr [r10 + rbx - 0x44] # 140024935
    vpmaddwd	ymm1, ymm12, ymm1 # 14002493c
    vpaddd	ymm1, ymm11, ymm1 # 140024940
    vpbroadcastd	ymm2, dword ptr [r10 + rbx - 0x40] # 140024944
    vpmaddwd	ymm2, ymm15, ymm2 # 14002494b
    vpaddd	ymm1, ymm1, ymm2 # 14002494f
    vpbroadcastd	ymm2, dword ptr [r10 + rbx - 0x3c] # 140024953
    vpbroadcastd	ymm3, dword ptr [r10 + rbx - 0x38] # 14002495a
    vpmaddwd	ymm0, ymm0, ymm2 # 140024961
    vpmaddwd	ymm2, ymm9, ymm3 # 140024965
    vpaddd	ymm0, ymm0, ymm2 # 140024969
    vpaddd	ymm12, ymm1, ymm0 # 14002496d
    vpsrlw	ymm13, ymm7, 0xc # 140024971
    vpsrlw	ymm1, ymm7, 0x8 # 140024976
    vpbroadcastd	ymm2, dword ptr [r10 + r13 - 0x34] # 14002497b
    vpsrlw	ymm3, ymm7, 0x4 # 140024982
    vpand	ymm0, ymm7, ymm4 # 140024987
    vpbroadcastd	ymm7, dword ptr [r10 + r13 - 0x30] # 14002498b
    vpmaddwd	ymm9, ymm0, ymm2 # 140024992
    vpand	ymm2, ymm3, ymm4 # 140024996
    vpmaddwd	ymm3, ymm2, ymm7 # 14002499a
    vpaddd	ymm7, ymm9, ymm3 # 14002499e
    vpbroadcastd	ymm9, dword ptr [r10 + r13 - 0x2c] # 1400249a2
    vpand	ymm3, ymm1, ymm4 # 1400249a9
    vpmaddwd	ymm1, ymm9, ymm3 # 1400249ad
    vpaddd	ymm1, ymm7, ymm1 # 1400249b1
    vpaddd	ymm9, ymm10, ymm1 # 1400249b5
    vpbroadcastd	ymm1, dword ptr [r10 + r13 - 0x28] # 1400249b9
    vpmaddwd	ymm15, ymm13, ymm1 # 1400249c0
    vpbroadcastd	ymm1, dword ptr [r10 + r11 - 0x34] # 1400249c4
    vpmaddwd	ymm1, ymm0, ymm1 # 1400249cb
    vpbroadcastd	ymm7, dword ptr [r10 + r11 - 0x30] # 1400249cf
    vpmaddwd	ymm7, ymm2, ymm7 # 1400249d6
    vpaddd	ymm1, ymm1, ymm7 # 1400249da
    vpbroadcastd	ymm7, dword ptr [r10 + r11 - 0x2c] # 1400249de
    vpmaddwd	ymm7, ymm3, ymm7 # 1400249e5
    vpaddd	ymm1, ymm1, ymm7 # 1400249e9
    vpbroadcastd	ymm7, dword ptr [r10 + r11 - 0x28] # 1400249ed
    vpbroadcastd	ymm10, dword ptr [r10 + rsi - 0x34] # 1400249f4
    vpaddd	ymm11, ymm8, ymm1 # 1400249fb
    vpmaddwd	ymm1, ymm10, ymm0 # 1400249ff
    vpbroadcastd	ymm8, dword ptr [r10 + rsi - 0x30] # 140024a03
    vpmaddwd	ymm8, ymm8, ymm2 # 140024a0a
    vpaddd	ymm8, ymm8, ymm1 # 140024a0e
    vpbroadcastd	ymm10, dword ptr [r10 + rsi - 0x2c] # 140024a12
    vpmaddwd	ymm1, ymm13, ymm7 # 140024a19
    vpmaddwd	ymm7, ymm10, ymm3 # 140024a1d
    vpaddd	ymm7, ymm8, ymm7 # 140024a21
    vpaddd	ymm7, ymm14, ymm7 # 140024a25
    vpbroadcastd	ymm8, dword ptr [r10 + rsi - 0x28] # 140024a29
    vpbroadcastd	ymm10, dword ptr [r10 + rbx - 0x34] # 140024a30
    vpmaddwd	ymm14, ymm13, ymm8 # 140024a37
    vpmaddwd	ymm0, ymm10, ymm0 # 140024a3c
    vpbroadcastd	ymm8, dword ptr [r10 + rbx - 0x30] # 140024a40
    vpmaddwd	ymm2, ymm8, ymm2 # 140024a47
    vpaddd	ymm0, ymm0, ymm2 # 140024a4b
    vpbroadcastd	ymm2, dword ptr [r10 + rbx - 0x2c] # 140024a4f
    vpmaddwd	ymm2, ymm3, ymm2 # 140024a56
    vpaddd	ymm0, ymm0, ymm2 # 140024a5a
    vpbroadcastd	ymm2, dword ptr [r10 + rbx - 0x28] # 140024a5e
    vpaddd	ymm8, ymm12, ymm0 # 140024a65
    vpmaddwd	ymm12, ymm13, ymm2 # 140024a69
    vpsrlw	ymm10, ymm6, 0xc # 140024a6d
    vpsrlw	ymm0, ymm6, 0x4 # 140024a72
    vpbroadcastd	ymm2, dword ptr [r10 + r13 - 0x24] # 140024a77
    vpand	ymm13, ymm6, ymm4 # 140024a7e
    vpmaddwd	ymm2, ymm13, ymm2 # 140024a82
    vpaddd	ymm2, ymm15, ymm2 # 140024a86
    vpbroadcastd	ymm3, dword ptr [r10 + r13 - 0x20] # 140024a8a
    vpand	ymm15, ymm0, ymm4 # 140024a91
    vpmaddwd	ymm0, ymm15, ymm3 # 140024a95
    vpaddd	ymm2, ymm2, ymm0 # 140024a99
    vpbroadcastd	ymm3, dword ptr [r10 + r13 - 0x1c] # 140024a9d
    vpsrlw	ymm0, ymm6, 0x8 # 140024aa4
    vpand	ymm0, ymm0, ymm4 # 140024aa9
    vpmaddwd	ymm3, ymm0, ymm3 # 140024aad
    vpaddd	ymm2, ymm2, ymm3 # 140024ab1
    vpbroadcastd	ymm3, dword ptr [r10 + r13 - 0x18] # 140024ab5
    vpmaddwd	ymm3, ymm10, ymm3 # 140024abc
    vpaddd	ymm2, ymm2, ymm3 # 140024ac0
    vpaddd	ymm6, ymm9, ymm2 # 140024ac4
    vpbroadcastd	ymm2, dword ptr [r10 + r11 - 0x24] # 140024ac8
    vpmaddwd	ymm2, ymm13, ymm2 # 140024acf
    vpaddd	ymm1, ymm1, ymm2 # 140024ad3
    vpbroadcastd	ymm2, dword ptr [r10 + r11 - 0x20] # 140024ad7
    vpmaddwd	ymm2, ymm15, ymm2 # 140024ade
    vpaddd	ymm1, ymm1, ymm2 # 140024ae2
    vpbroadcastd	ymm2, dword ptr [r10 + r11 - 0x1c] # 140024ae6
    vpmaddwd	ymm2, ymm0, ymm2 # 140024aed
    vpaddd	ymm1, ymm1, ymm2 # 140024af1
    vpbroadcastd	ymm2, dword ptr [r10 + r11 - 0x18] # 140024af5
    vpmaddwd	ymm2, ymm10, ymm2 # 140024afc
    vpaddd	ymm1, ymm1, ymm2 # 140024b00
    vpaddd	ymm9, ymm11, ymm1 # 140024b04
    vpbroadcastd	ymm1, dword ptr [r10 + rsi - 0x24] # 140024b08
    vpmaddwd	ymm1, ymm13, ymm1 # 140024b0f
    vpaddd	ymm1, ymm14, ymm1 # 140024b13
    vpbroadcastd	ymm2, dword ptr [r10 + rsi - 0x20] # 140024b17
    vpmaddwd	ymm2, ymm15, ymm2 # 140024b1e
    vpaddd	ymm1, ymm1, ymm2 # 140024b22
    vpbroadcastd	ymm2, dword ptr [r10 + rsi - 0x1c] # 140024b26
    vpmaddwd	ymm2, ymm0, ymm2 # 140024b2d
    vpaddd	ymm1, ymm1, ymm2 # 140024b31
    vpbroadcastd	ymm2, dword ptr [r10 + rsi - 0x18] # 140024b35
    vpmaddwd	ymm2, ymm10, ymm2 # 140024b3c
    vpaddd	ymm1, ymm1, ymm2 # 140024b40
    vpbroadcastd	ymm2, dword ptr [r10 + rbx - 0x24] # 140024b44
    vpaddd	ymm7, ymm7, ymm1 # 140024b4b
    vpmaddwd	ymm1, ymm13, ymm2 # 140024b4f
    vmovdqu	ymm2, ymmword ptr [r8 - 0x20] # 140024b53
    vpaddd	ymm1, ymm12, ymm1 # 140024b59
    vpbroadcastd	ymm3, dword ptr [r10 + rbx - 0x20] # 140024b5d
    vpmaddwd	ymm3, ymm15, ymm3 # 140024b64
    vpaddd	ymm1, ymm1, ymm3 # 140024b68
    vpbroadcastd	ymm3, dword ptr [r10 + rbx - 0x1c] # 140024b6c
    vpmaddwd	ymm0, ymm0, ymm3 # 140024b73
    vpaddd	ymm0, ymm1, ymm0 # 140024b77
    vpbroadcastd	ymm1, dword ptr [r10 + rbx - 0x18] # 140024b7b
    vpmaddwd	ymm1, ymm10, ymm1 # 140024b82
    vpaddd	ymm0, ymm0, ymm1 # 140024b86
    vpaddd	ymm8, ymm8, ymm0 # 140024b8a
    vpsrlw	ymm10, ymm2, 0xc # 140024b8e
    vpsrlw	ymm3, ymm2, 0x8 # 140024b93
    vpsrlw	ymm1, ymm2, 0x4 # 140024b98
    vpbroadcastd	ymm11, dword ptr [r10 + r13 - 0x14] # 140024b9d
    vpand	ymm0, ymm2, ymm4 # 140024ba4
    vpmaddwd	ymm2, ymm11, ymm0 # 140024ba8
    vpbroadcastd	ymm11, dword ptr [r10 + r13 - 0x10] # 140024bac
    vpand	ymm1, ymm1, ymm4 # 140024bb3
    vpmaddwd	ymm11, ymm11, ymm1 # 140024bb7
    vpaddd	ymm2, ymm11, ymm2 # 140024bbb
    vpbroadcastd	ymm12, dword ptr [r10 + r13 - 0xc] # 140024bbf
    vpand	ymm11, ymm3, ymm4 # 140024bc6
    vpmaddwd	ymm3, ymm11, ymm12 # 140024bca
    vpaddd	ymm2, ymm2, ymm3 # 140024bcf
    vpbroadcastd	ymm3, dword ptr [r10 + r13 - 0x8] # 140024bd3
    vpmaddwd	ymm3, ymm10, ymm3 # 140024bda
    vpaddd	ymm2, ymm2, ymm3 # 140024bde
    vpbroadcastd	ymm3, dword ptr [r10 + r11 - 0x14] # 140024be2
    vpaddd	ymm6, ymm6, ymm2 # 140024be9
    vpmaddwd	ymm2, ymm0, ymm3 # 140024bed
    vpbroadcastd	ymm3, dword ptr [r10 + r11 - 0x10] # 140024bf1
    vpmaddwd	ymm3, ymm1, ymm3 # 140024bf8
    vpaddd	ymm2, ymm2, ymm3 # 140024bfc
    vpbroadcastd	ymm3, dword ptr [r10 + r11 - 0xc] # 140024c00
    vpmaddwd	ymm3, ymm11, ymm3 # 140024c07
    vpaddd	ymm2, ymm2, ymm3 # 140024c0b
    vpbroadcastd	ymm3, dword ptr [r10 + r11 - 0x8] # 140024c0f
    vpmaddwd	ymm3, ymm10, ymm3 # 140024c16
    vpaddd	ymm2, ymm2, ymm3 # 140024c1a
    vpbroadcastd	ymm3, dword ptr [r10 + rsi - 0x14] # 140024c1e
    vpaddd	ymm2, ymm9, ymm2 # 140024c25
    vpmaddwd	ymm3, ymm0, ymm3 # 140024c29
    vpbroadcastd	ymm9, dword ptr [r10 + rsi - 0x10] # 140024c2d
    vpmaddwd	ymm9, ymm9, ymm1 # 140024c34
    vpaddd	ymm3, ymm9, ymm3 # 140024c38
    vpbroadcastd	ymm9, dword ptr [r10 + rsi - 0xc] # 140024c3c
    vpmaddwd	ymm9, ymm11, ymm9 # 140024c43
    vpaddd	ymm3, ymm9, ymm3 # 140024c48
    vpbroadcastd	ymm9, dword ptr [r10 + rsi - 0x8] # 140024c4c
    vpmaddwd	ymm9, ymm10, ymm9 # 140024c53
    vpaddd	ymm3, ymm9, ymm3 # 140024c58
    vpbroadcastd	ymm9, dword ptr [r10 + rbx - 0x14] # 140024c5c
    vpaddd	ymm3, ymm7, ymm3 # 140024c63
    vpmaddwd	ymm0, ymm9, ymm0 # 140024c67
    vpbroadcastd	ymm7, dword ptr [r10 + rbx - 0x10] # 140024c6b
    vpmaddwd	ymm1, ymm1, ymm7 # 140024c72
    vpaddd	ymm0, ymm0, ymm1 # 140024c76
    vpbroadcastd	ymm1, dword ptr [r10 + rbx - 0xc] # 140024c7a
    vpmaddwd	ymm1, ymm11, ymm1 # 140024c81
    vpaddd	ymm0, ymm0, ymm1 # 140024c85
    vpbroadcastd	ymm1, dword ptr [r10 + rbx - 0x8] # 140024c89
    vpmaddwd	ymm1, ymm10, ymm1 # 140024c90
    vpaddd	ymm0, ymm0, ymm1 # 140024c94
    vbroadcastss	ymm1, dword ptr [r10 + r13] # 140024c98
    vpaddd	ymm0, ymm8, ymm0 # 140024c9e
    vcvtdq2ps	ymm6, ymm6 # 140024ca2
    vmulps	ymm1, ymm1, ymm6 # 140024ca6
    vmulps	ymm1, ymm1, ymm5 # 140024caa
    vmovups	ymm6, ymmword ptr [rsp + 0x190] # 140024cae
    vaddps	ymm6, ymm6, ymm1 # 140024cb7
    vbroadcastss	ymm1, dword ptr [r10 + r11] # 140024cbb
    vcvtdq2ps	ymm2, ymm2 # 140024cc1
    vmulps	ymm1, ymm1, ymm2 # 140024cc5
    vmulps	ymm1, ymm1, ymm5 # 140024cc9
    vbroadcastss	ymm2, dword ptr [r10 + rsi] # 140024ccd
    vmovups	ymm4, ymmword ptr [rsp + 0x110] # 140024cd3
    vaddps	ymm4, ymm4, ymm1 # 140024cdc
    vcvtdq2ps	ymm1, ymm3 # 140024ce0
    vmulps	ymm1, ymm2, ymm1 # 140024ce4
    vmulps	ymm1, ymm1, ymm5 # 140024ce8
    vmovups	ymm2, ymmword ptr [rsp + 0xf0] # 140024cec
    vaddps	ymm2, ymm2, ymm1 # 140024cf5
    vbroadcastss	ymm1, dword ptr [r10 + rbx] # 140024cf9
    vcvtdq2ps	ymm0, ymm0 # 140024cff
    vmulps	ymm0, ymm1, ymm0 # 140024d03
    vmulps	ymm0, ymm0, ymm5 # 140024d07
    vmovups	ymm1, ymmword ptr [rsp + 0x130] # 140024d0b
    vaddps	ymm1, ymm1, ymm0 # 140024d14
    cmp	r15, r9 # 140024d18
    je .Lloop # 140024d1b
    inc	r9 # 140024d1d
    add	r8, r14 # 140024d20
    add	r8, r14 # 140024d23
    add	r10, 0x48 # 140024d26
    cmp	rdx, r9 # 140024d2a
    jne .Lloop # 140024d2d
