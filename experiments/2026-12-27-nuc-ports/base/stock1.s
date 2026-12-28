.intel_syntax noprefix
.Lloop:
    vmovdqu	ymm9, ymmword ptr [rsp + 0x130] # 1400256ba
    vpaddd	ymm4, ymm9, ymm4 # 1400256c3
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0xf0] # 1400256c7
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x110] # 1400256d0
    vpaddd	ymm4, ymm4, ymm5 # 1400256d9
    vpaddd	ymm5, ymm7, ymmword ptr [rsp + 0x190] # 1400256dd
    vpaddd	ymm5, ymm5, ymm6 # 1400256e6
    vpaddd	ymm4, ymm4, ymm5 # 1400256ea
    vpaddd	ymm5, ymm10, ymm11 # 1400256ee
    vpaddd	ymm5, ymm12, ymm5 # 1400256f3
    vpaddd	ymm5, ymm13, ymm5 # 1400256f7
    vpaddd	ymm5, ymm14, ymm5 # 1400256fb
    vpaddd	ymm4, ymm4, ymm5 # 1400256ff
    vpaddd	ymm0, ymm15, ymm0 # 140025703
    vpaddd	ymm0, ymm0, ymm2 # 140025707
    vpaddd	ymm0, ymm8, ymm0 # 14002570b
    vbroadcastss	ymm2, dword ptr [r10] # 14002570f
    vpaddd	ymm0, ymm4, ymm0 # 140025714
    vcvtdq2ps	ymm0, ymm0 # 140025718
    vmulps	ymm0, ymm2, ymm0 # 14002571c
    vmulps	ymm0, ymm0, ymm3 # 140025720
    vaddps	ymm1, ymm1, ymm0 # 140025724
    add	r15, rcx # 140025728
    add	r10, 0x48 # 14002572b
    dec	rdx # 14002572f
    je .Lloop # 140025732
    xor	r9d, r9d # 140025738
    sub	r9d, dword ptr [r10 - 0x4] # 14002573b
    vmovdqu	ymm2, ymmword ptr [r15 - 0x80] # 14002573f
    vmovdqu	ymm3, ymmword ptr [r15 - 0x60] # 140025745
    vmovdqu	ymm0, ymmword ptr [r15 - 0x40] # 14002574b
    vmovdqu	ymm8, ymmword ptr [r15 - 0x20] # 140025751
    vpsrlw	ymm4, ymm2, 0x4 # 140025757
    vpsrlw	ymm5, ymm2, 0x8 # 14002575c
    vpsrlw	ymm6, ymm2, 0xc # 140025761
    vpbroadcastd	ymm7, dword ptr [r10 - 0x44] # 140025766
    vpbroadcastw	ymm9, word ptr [rip + 0x37f63] # 14002576c
    vpand	ymm2, ymm9, ymm2 # 140025775
    vpmaddwd	ymm2, ymm2, ymm7 # 140025779
    vmovdqu	ymmword ptr [rsp + 0x130], ymm2 # 14002577d
    vpbroadcastd	ymm2, dword ptr [r10 - 0x40] # 140025786
    vpand	ymm4, ymm9, ymm4 # 14002578c
    vpmaddwd	ymm2, ymm4, ymm2 # 140025790
    vmovdqu	ymmword ptr [rsp + 0xf0], ymm2 # 140025794
    vpbroadcastd	ymm2, dword ptr [r10 - 0x3c] # 14002579d
    vpand	ymm4, ymm9, ymm5 # 1400257a3
    vpmaddwd	ymm2, ymm4, ymm2 # 1400257a7
    vmovdqu	ymmword ptr [rsp + 0x110], ymm2 # 1400257ab
    vpbroadcastd	ymm2, dword ptr [r10 - 0x38] # 1400257b4
    vpmaddwd	ymm5, ymm6, ymm2 # 1400257ba
    vpsrlw	ymm2, ymm3, 0x4 # 1400257be
    vpsrlw	ymm4, ymm3, 0x8 # 1400257c3
    vpsrlw	ymm10, ymm3, 0xc # 1400257c8
    vpbroadcastd	ymm6, dword ptr [r10 - 0x34] # 1400257cd
    vpand	ymm3, ymm9, ymm3 # 1400257d3
    vpmaddwd	ymm3, ymm3, ymm6 # 1400257d7
    vmovdqu	ymmword ptr [rsp + 0x190], ymm3 # 1400257db
    vpbroadcastd	ymm3, dword ptr [r10 - 0x30] # 1400257e4
    vpand	ymm2, ymm9, ymm2 # 1400257ea
    vpmaddwd	ymm7, ymm2, ymm3 # 1400257ee
    vpbroadcastd	ymm2, dword ptr [r10 - 0x2c] # 1400257f2
    vpand	ymm3, ymm9, ymm4 # 1400257f8
    vpmaddwd	ymm6, ymm3, ymm2 # 1400257fc
    vpbroadcastd	ymm2, dword ptr [r10 - 0x28] # 140025800
    vpmaddwd	ymm10, ymm10, ymm2 # 140025806
    vpsrlw	ymm2, ymm0, 0x4 # 14002580a
    vpsrlw	ymm3, ymm0, 0x8 # 14002580f
    vpsrlw	ymm4, ymm0, 0xc # 140025814
    vpbroadcastd	ymm11, dword ptr [r10 - 0x24] # 140025819
    vpand	ymm0, ymm9, ymm0 # 14002581f
    vpmaddwd	ymm11, ymm11, ymm0 # 140025823
    vpbroadcastd	ymm0, dword ptr [r10 - 0x20] # 140025827
    vpand	ymm2, ymm9, ymm2 # 14002582d
    vpmaddwd	ymm12, ymm2, ymm0 # 140025831
    vpbroadcastd	ymm0, dword ptr [r10 - 0x1c] # 140025835
    vpand	ymm2, ymm9, ymm3 # 14002583b
    vpmaddwd	ymm13, ymm2, ymm0 # 14002583f
    vpbroadcastd	ymm0, dword ptr [r10 - 0x18] # 140025843
    vpmaddwd	ymm14, ymm4, ymm0 # 140025849
    vpsrlw	ymm2, ymm8, 0x4 # 14002584d
    vpbroadcastd	ymm0, dword ptr [r10 - 0x14] # 140025853
    vpand	ymm3, ymm8, ymm9 # 140025859
    vpmaddwd	ymm0, ymm3, ymm0 # 14002585e
    vpbroadcastd	ymm3, dword ptr [r10 - 0x10] # 140025862
    vpand	ymm2, ymm9, ymm2 # 140025868
    vpmaddwd	ymm15, ymm2, ymm3 # 14002586c
    vpsrlw	ymm2, ymm8, 0x8 # 140025870
    vpand	ymm2, ymm9, ymm2 # 140025876
    vpbroadcastd	ymm3, dword ptr [r10 - 0xc] # 14002587a
    vpmaddwd	ymm2, ymm2, ymm3 # 140025880
    vpsrlw	ymm3, ymm8, 0xc # 140025884
    vpbroadcastd	ymm4, dword ptr [r10 - 0x8] # 14002588a
    vpmaddwd	ymm8, ymm3, ymm4 # 140025890
    vmovd	xmm3, r9d # 140025894
    vpbroadcastd	ymm4, xmm3 # 140025899
    cmp	rax, 0x50 # 14002589e
    jne .Lloop # 1400258a2
    vmovdqu	ymm3, ymmword ptr [r15] # 1400258a8
    jmp .Lloop # 1400258ad
