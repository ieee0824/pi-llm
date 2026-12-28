.intel_syntax noprefix
.Lloop:
    vpaddd	ymm10, ymm11, ymm10 # 1400250aa
    vpaddd	ymm10, ymm10, ymmword ptr [rsp + 0x250] # 1400250af
    vmovdqu	ymm11, ymmword ptr [rsp + 0x230] # 1400250b8
    vpaddd	ymm11, ymm11, ymmword ptr [rsp + 0x170] # 1400250c1
    vpaddd	ymm10, ymm10, ymm11 # 1400250ca
    vmovdqu	ymm11, ymmword ptr [rsp + 0x1f0] # 1400250cf
    vpaddd	ymm11, ymm11, ymmword ptr [rsp + 0x270] # 1400250d8
    vpaddd	ymm11, ymm11, ymmword ptr [rsp + 0xd0] # 1400250e1
    vpaddd	ymm10, ymm10, ymm11 # 1400250ea
    vmovdqu	ymm11, ymmword ptr [rsp + 0x1d0] # 1400250ef
    vpaddd	ymm11, ymm11, ymmword ptr [rsp + 0x350] # 1400250f8
    vpaddd	ymm11, ymm11, ymmword ptr [rsp + 0x2d0] # 140025101
    vpaddd	ymm11, ymm11, ymm12 # 14002510a
    vpaddd	ymm11, ymm11, ymm14 # 14002510f
    vpaddd	ymm10, ymm10, ymm11 # 140025114
    vpaddd	ymm5, ymm5, ymm7 # 140025119
    vpaddd	ymm5, ymm8, ymm5 # 14002511d
    vpaddd	ymm0, ymm5, ymm0 # 140025121
    vpaddd	ymm0, ymm10, ymm0 # 140025125
    vcvtdq2ps	ymm0, ymm0 # 140025129
    vbroadcastss	ymm5, dword ptr [r15 + r11] # 14002512d
    vmulps	ymm0, ymm5, ymm0 # 140025133
    vmulps	ymm0, ymm0, ymm6 # 140025137
    vaddps	ymm2, ymm2, ymm0 # 14002513b
    vpaddd	ymm0, ymm9, ymmword ptr [rsp + 0x130] # 14002513f
    vpaddd	ymm0, ymm0, ymmword ptr [rsp + 0xf0] # 140025148
    vmovdqu	ymm5, ymmword ptr [rsp + 0x190] # 140025151
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x110] # 14002515a
    vpaddd	ymm0, ymm0, ymm5 # 140025163
    vmovdqu	ymm5, ymmword ptr [rsp + 0x290] # 140025167
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x2b0] # 140025170
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x150] # 140025179
    vpaddd	ymm0, ymm0, ymm5 # 140025182
    vmovdqu	ymm5, ymmword ptr [rsp + 0x370] # 140025186
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x210] # 14002518f
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x330] # 140025198
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x310] # 1400251a1
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x2f0] # 1400251aa
    vpaddd	ymm0, ymm0, ymm5 # 1400251b3
    vpaddd	ymm5, ymm13, ymm15 # 1400251b7
    vpaddd	ymm3, ymm5, ymm3 # 1400251bc
    vpaddd	ymm3, ymm3, ymm4 # 1400251c0
    vpaddd	ymm0, ymm0, ymm3 # 1400251c4
    vbroadcastss	ymm3, dword ptr [r15 + rsi] # 1400251c8
    vcvtdq2ps	ymm0, ymm0 # 1400251ce
    vmulps	ymm0, ymm3, ymm0 # 1400251d2
    vmulps	ymm0, ymm0, ymm6 # 1400251d6
    vaddps	ymm1, ymm1, ymm0 # 1400251da
    inc	rbx # 1400251de
    add	r15, 0x48 # 1400251e1
    add	r9, r10 # 1400251e5
    cmp	rax, rbx # 1400251e8
    je .Lloop # 1400251eb
    cmp	rdx, rbx # 1400251f1
    je .Lloop # 1400251f4
    lea	r14, [rax + rbx] # 1400251fa
    cmp	r14, rdx # 1400251fe
    jae .Lloop # 140025201
    vmovdqu	ymm0, ymmword ptr [r9 - 0x80] # 140025207
    vmovdqu	ymm3, ymmword ptr [r9 - 0x60] # 14002520d
    vpsrlw	ymm4, ymm0, 0x4 # 140025213
    vpsrlw	ymm5, ymm0, 0x8 # 140025218
    vpsrlw	ymm6, ymm0, 0xc # 14002521d
    vpbroadcastd	ymm7, dword ptr [r15 + r11 - 0x44] # 140025222
    vpbroadcastw	ymm8, word ptr [rip + 0x384a6] # 140025229
    vpand	ymm0, ymm8, ymm0 # 140025232
    vpmaddwd	ymm11, ymm0, ymm7 # 140025236
    vpbroadcastd	ymm7, dword ptr [r15 + r11 - 0x40] # 14002523a
    vpand	ymm4, ymm8, ymm4 # 140025241
    vpmaddwd	ymm7, ymm4, ymm7 # 140025245
    vmovdqu	ymmword ptr [rsp + 0x250], ymm7 # 140025249
    vpbroadcastd	ymm7, dword ptr [r15 + r11 - 0x3c] # 140025252
    vpand	ymm5, ymm8, ymm5 # 140025259
    vpmaddwd	ymm7, ymm5, ymm7 # 14002525d
    vmovdqu	ymmword ptr [rsp + 0x170], ymm7 # 140025261
    vpbroadcastd	ymm7, dword ptr [r15 + r11 - 0x38] # 14002526a
    vpmaddwd	ymm7, ymm6, ymm7 # 140025271
    vmovdqu	ymmword ptr [rsp + 0x230], ymm7 # 140025275
    vpbroadcastd	ymm7, dword ptr [r15 + rsi - 0x44] # 14002527e
    vpmaddwd	ymm0, ymm0, ymm7 # 140025285
    vmovdqu	ymmword ptr [rsp + 0x130], ymm0 # 140025289
    vpbroadcastd	ymm0, dword ptr [r15 + rsi - 0x40] # 140025292
    vpbroadcastd	ymm7, dword ptr [r15 + rsi - 0x3c] # 140025299
    vpmaddwd	ymm0, ymm4, ymm0 # 1400252a0
    vmovdqu	ymmword ptr [rsp + 0xf0], ymm0 # 1400252a4
    vpmaddwd	ymm0, ymm5, ymm7 # 1400252ad
    vmovdqu	ymmword ptr [rsp + 0x110], ymm0 # 1400252b1
    vpbroadcastd	ymm0, dword ptr [r15 + rsi - 0x38] # 1400252ba
    vpmaddwd	ymm0, ymm6, ymm0 # 1400252c1
    vmovdqu	ymmword ptr [rsp + 0x190], ymm0 # 1400252c5
    vpsrlw	ymm0, ymm3, 0x4 # 1400252ce
    vpsrlw	ymm4, ymm3, 0x8 # 1400252d3
    vpsrlw	ymm5, ymm3, 0xc # 1400252d8
    vpand	ymm3, ymm8, ymm3 # 1400252dd
    vpbroadcastd	ymm6, dword ptr [r15 + r11 - 0x34] # 1400252e1
    vpmaddwd	ymm6, ymm3, ymm6 # 1400252e8
    vmovdqu	ymmword ptr [rsp + 0x270], ymm6 # 1400252ec
    vpand	ymm0, ymm8, ymm0 # 1400252f5
    vpbroadcastd	ymm6, dword ptr [r15 + r11 - 0x30] # 1400252f9
    vpmaddwd	ymm6, ymm0, ymm6 # 140025300
    vmovdqu	ymmword ptr [rsp + 0x1f0], ymm6 # 140025304
    vpbroadcastd	ymm6, dword ptr [r15 + r11 - 0x2c] # 14002530d
    vpbroadcastd	ymm7, dword ptr [r15 + rsi - 0x34] # 140025314
    vpand	ymm4, ymm8, ymm4 # 14002531b
    vpmaddwd	ymm3, ymm3, ymm7 # 14002531f
    vmovdqu	ymmword ptr [rsp + 0x2b0], ymm3 # 140025323
    vpbroadcastd	ymm3, dword ptr [r15 + rsi - 0x30] # 14002532c
    vpmaddwd	ymm6, ymm4, ymm6 # 140025333
    vmovdqu	ymmword ptr [rsp + 0xd0], ymm6 # 140025337
    vpmaddwd	ymm0, ymm0, ymm3 # 140025340
    vmovdqu	ymmword ptr [rsp + 0x290], ymm0 # 140025344
    vpbroadcastd	ymm0, dword ptr [r15 + rsi - 0x2c] # 14002534d
    vpmaddwd	ymm0, ymm4, ymm0 # 140025354
    vmovdqu	ymmword ptr [rsp + 0x150], ymm0 # 140025358
    vpbroadcastd	ymm0, dword ptr [r15 + r11 - 0x28] # 140025361
    vpmaddwd	ymm0, ymm5, ymm0 # 140025368
    vmovdqu	ymmword ptr [rsp + 0x350], ymm0 # 14002536c
    vpbroadcastd	ymm0, dword ptr [r15 + rsi - 0x28] # 140025375
    vpmaddwd	ymm0, ymm5, ymm0 # 14002537c
    vmovdqu	ymmword ptr [rsp + 0x210], ymm0 # 140025380
    vmovdqu	ymm0, ymmword ptr [r9 - 0x40] # 140025389
    vpand	ymm3, ymm8, ymm0 # 14002538f
    vpbroadcastd	ymm4, dword ptr [r15 + r11 - 0x24] # 140025393
    vpmaddwd	ymm4, ymm3, ymm4 # 14002539a
    vmovdqu	ymmword ptr [rsp + 0x1d0], ymm4 # 14002539e
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x24] # 1400253a7
    vpmaddwd	ymm3, ymm3, ymm4 # 1400253ae
    vmovdqu	ymmword ptr [rsp + 0x370], ymm3 # 1400253b2
    vpsrlw	ymm3, ymm0, 0x4 # 1400253bb
    vpand	ymm3, ymm8, ymm3 # 1400253c0
    vpbroadcastd	ymm4, dword ptr [r15 + r11 - 0x20] # 1400253c4
    vpmaddwd	ymm4, ymm3, ymm4 # 1400253cb
    vmovdqu	ymmword ptr [rsp + 0x2d0], ymm4 # 1400253cf
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x20] # 1400253d8
    vpmaddwd	ymm3, ymm3, ymm4 # 1400253df
    vmovdqu	ymmword ptr [rsp + 0x330], ymm3 # 1400253e3
    vpsrlw	ymm3, ymm0, 0x8 # 1400253ec
    vpand	ymm3, ymm8, ymm3 # 1400253f1
    vpbroadcastd	ymm4, dword ptr [r15 + r11 - 0x1c] # 1400253f5
    vpmaddwd	ymm12, ymm3, ymm4 # 1400253fc
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x1c] # 140025400
    vpmaddwd	ymm3, ymm3, ymm4 # 140025407
    vmovdqu	ymmword ptr [rsp + 0x310], ymm3 # 14002540b
    vpsrlw	ymm0, ymm0, 0xc # 140025414
    vpbroadcastd	ymm3, dword ptr [r15 + r11 - 0x18] # 140025419
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x18] # 140025420
    vpmaddwd	ymm14, ymm0, ymm3 # 140025427
    vpmaddwd	ymm0, ymm0, ymm4 # 14002542b
    vmovdqu	ymmword ptr [rsp + 0x2f0], ymm0 # 14002542f
    vmovdqu	ymm0, ymmword ptr [r9 - 0x20] # 140025438
    vpand	ymm3, ymm8, ymm0 # 14002543e
    vpbroadcastd	ymm4, dword ptr [r15 + r11 - 0x14] # 140025442
    vpbroadcastd	ymm6, dword ptr [r15 + rsi - 0x14] # 140025449
    vpmaddwd	ymm5, ymm3, ymm4 # 140025450
    vpmaddwd	ymm13, ymm3, ymm6 # 140025454
    vpsrlw	ymm3, ymm0, 0x4 # 140025458
    vpand	ymm3, ymm8, ymm3 # 14002545d
    vpbroadcastd	ymm4, dword ptr [r15 + r11 - 0x10] # 140025461
    vpbroadcastd	ymm6, dword ptr [r15 + rsi - 0x10] # 140025468
    vpmaddwd	ymm7, ymm3, ymm4 # 14002546f
    vpmaddwd	ymm15, ymm3, ymm6 # 140025473
    vpsrlw	ymm3, ymm0, 0x8 # 140025477
    vpand	ymm3, ymm8, ymm3 # 14002547c
    vpbroadcastd	ymm4, dword ptr [r15 + r11 - 0xc] # 140025480
    vpbroadcastd	ymm6, dword ptr [r15 + rsi - 0xc] # 140025487
    vpmaddwd	ymm8, ymm3, ymm4 # 14002548e
    vpmaddwd	ymm3, ymm3, ymm6 # 140025492
    vpbroadcastd	ymm4, dword ptr [r15 + r11 - 0x8] # 140025496
    vpsrlw	ymm6, ymm0, 0xc # 14002549d
    vpmaddwd	ymm0, ymm6, ymm4 # 1400254a2
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x8] # 1400254a6
    vpmaddwd	ymm4, ymm6, ymm4 # 1400254ad
    xor	ebp, ebp # 1400254b1
    sub	ebp, dword ptr [r15 + r11 - 0x4] # 1400254b3
    xor	r14d, r14d # 1400254b8
    sub	r14d, dword ptr [r15 + rsi - 0x4] # 1400254bb
    vmovd	xmm6, ebp # 1400254c0
    vpbroadcastd	ymm10, xmm6 # 1400254c4
    vmovd	xmm6, r14d # 1400254c9
    vpbroadcastd	ymm9, xmm6 # 1400254ce
    cmp	rcx, 0x50 # 1400254d3
    jne .Lloop # 1400254d7
    vmovdqu	ymm6, ymmword ptr [r9] # 1400254dd
    jmp .Lloop # 1400254e2
