.intel_syntax noprefix
.Lloop:
    vmovdqu	ymm9, ymmword ptr [rsp + 0x110] # 14002494a
    vpaddd	ymm4, ymm9, ymm4 # 140024953
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x130] # 140024957
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0xd0] # 140024960
    vpaddd	ymm4, ymm4, ymm5 # 140024969
    vpaddd	ymm5, ymm7, ymmword ptr [rsp + 0xf0] # 14002496d
    vpaddd	ymm5, ymm5, ymm6 # 140024976
    vpaddd	ymm4, ymm4, ymm5 # 14002497a
    vpaddd	ymm5, ymm10, ymm11 # 14002497e
    vpaddd	ymm5, ymm12, ymm5 # 140024983
    vpaddd	ymm5, ymm13, ymm5 # 140024987
    vpaddd	ymm5, ymm14, ymm5 # 14002498b
    vpaddd	ymm4, ymm4, ymm5 # 14002498f
    vpaddd	ymm0, ymm15, ymm0 # 140024993
    vpaddd	ymm0, ymm0, ymm2 # 140024997
    vpaddd	ymm0, ymm8, ymm0 # 14002499b
    vbroadcastss	ymm2, dword ptr [r10] # 14002499f
    vpaddd	ymm0, ymm4, ymm0 # 1400249a4
    vcvtdq2ps	ymm0, ymm0 # 1400249a8
    vmulps	ymm0, ymm2, ymm0 # 1400249ac
    vmulps	ymm0, ymm0, ymm3 # 1400249b0
    vaddps	ymm1, ymm1, ymm0 # 1400249b4
    add	rbx, rcx # 1400249b8
    add	r10, 0x48 # 1400249bb
    dec	rdx # 1400249bf
    je .Lloop # 1400249c2
    xor	r9d, r9d # 1400249c8
    sub	r9d, dword ptr [r10 - 0x4] # 1400249cb
    vmovdqu	ymm2, ymmword ptr [rbx - 0x80] # 1400249cf
    vmovdqu	ymm3, ymmword ptr [rbx - 0x60] # 1400249d4
    vmovdqu	ymm0, ymmword ptr [rbx - 0x40] # 1400249d9
    vmovdqu	ymm8, ymmword ptr [rbx - 0x20] # 1400249de
    vpsrlw	ymm4, ymm2, 0x4 # 1400249e3
    vpsrlw	ymm5, ymm2, 0x8 # 1400249e8
    vpsrlw	ymm6, ymm2, 0xc # 1400249ed
    vpbroadcastd	ymm7, dword ptr [r10 - 0x44] # 1400249f2
    vpbroadcastw	ymm9, word ptr [rip + 0x36cd7] # 1400249f8
    vpand	ymm2, ymm9, ymm2 # 140024a01
    vpmaddwd	ymm2, ymm2, ymm7 # 140024a05
    vmovdqu	ymmword ptr [rsp + 0x110], ymm2 # 140024a09
    vpbroadcastd	ymm2, dword ptr [r10 - 0x40] # 140024a12
    vpand	ymm4, ymm9, ymm4 # 140024a18
    vpmaddwd	ymm2, ymm4, ymm2 # 140024a1c
    vmovdqu	ymmword ptr [rsp + 0x130], ymm2 # 140024a20
    vpbroadcastd	ymm2, dword ptr [r10 - 0x3c] # 140024a29
    vpand	ymm4, ymm9, ymm5 # 140024a2f
    vpmaddwd	ymm2, ymm4, ymm2 # 140024a33
    vmovdqu	ymmword ptr [rsp + 0xd0], ymm2 # 140024a37
    vpbroadcastd	ymm2, dword ptr [r10 - 0x38] # 140024a40
    vpmaddwd	ymm5, ymm6, ymm2 # 140024a46
    vpsrlw	ymm2, ymm3, 0x4 # 140024a4a
    vpsrlw	ymm4, ymm3, 0x8 # 140024a4f
    vpsrlw	ymm10, ymm3, 0xc # 140024a54
    vpbroadcastd	ymm6, dword ptr [r10 - 0x34] # 140024a59
    vpand	ymm3, ymm9, ymm3 # 140024a5f
    vpmaddwd	ymm3, ymm3, ymm6 # 140024a63
    vmovdqu	ymmword ptr [rsp + 0xf0], ymm3 # 140024a67
    vpbroadcastd	ymm3, dword ptr [r10 - 0x30] # 140024a70
    vpand	ymm2, ymm9, ymm2 # 140024a76
    vpmaddwd	ymm7, ymm2, ymm3 # 140024a7a
    vpbroadcastd	ymm2, dword ptr [r10 - 0x2c] # 140024a7e
    vpand	ymm3, ymm9, ymm4 # 140024a84
    vpmaddwd	ymm6, ymm3, ymm2 # 140024a88
    vpbroadcastd	ymm2, dword ptr [r10 - 0x28] # 140024a8c
    vpmaddwd	ymm10, ymm10, ymm2 # 140024a92
    vpsrlw	ymm2, ymm0, 0x4 # 140024a96
    vpsrlw	ymm3, ymm0, 0x8 # 140024a9b
    vpsrlw	ymm4, ymm0, 0xc # 140024aa0
    vpbroadcastd	ymm11, dword ptr [r10 - 0x24] # 140024aa5
    vpand	ymm0, ymm9, ymm0 # 140024aab
    vpmaddwd	ymm11, ymm11, ymm0 # 140024aaf
    vpbroadcastd	ymm0, dword ptr [r10 - 0x20] # 140024ab3
    vpand	ymm2, ymm9, ymm2 # 140024ab9
    vpmaddwd	ymm12, ymm2, ymm0 # 140024abd
    vpbroadcastd	ymm0, dword ptr [r10 - 0x1c] # 140024ac1
    vpand	ymm2, ymm9, ymm3 # 140024ac7
    vpmaddwd	ymm13, ymm2, ymm0 # 140024acb
    vpbroadcastd	ymm0, dword ptr [r10 - 0x18] # 140024acf
    vpmaddwd	ymm14, ymm4, ymm0 # 140024ad5
    vpsrlw	ymm2, ymm8, 0x4 # 140024ad9
    vpbroadcastd	ymm0, dword ptr [r10 - 0x14] # 140024adf
    vpand	ymm3, ymm8, ymm9 # 140024ae5
    vpmaddwd	ymm0, ymm3, ymm0 # 140024aea
    vpbroadcastd	ymm3, dword ptr [r10 - 0x10] # 140024aee
    vpand	ymm2, ymm9, ymm2 # 140024af4
    vpmaddwd	ymm15, ymm2, ymm3 # 140024af8
    vpsrlw	ymm2, ymm8, 0x8 # 140024afc
    vpand	ymm2, ymm9, ymm2 # 140024b02
    vpbroadcastd	ymm3, dword ptr [r10 - 0xc] # 140024b06
    vpmaddwd	ymm2, ymm2, ymm3 # 140024b0c
    vpsrlw	ymm3, ymm8, 0xc # 140024b10
    vpbroadcastd	ymm4, dword ptr [r10 - 0x8] # 140024b16
    vpmaddwd	ymm8, ymm3, ymm4 # 140024b1c
    vmovd	xmm3, r9d # 140024b20
    vpbroadcastd	ymm4, xmm3 # 140024b25
    cmp	rax, 0x50 # 140024b2a
    jne .Lloop # 140024b2e
    vmovdqu	ymm3, ymmword ptr [rbx] # 140024b34
    jmp .Lloop # 140024b38
