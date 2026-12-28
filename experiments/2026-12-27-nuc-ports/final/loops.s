.intel_syntax noprefix
# LLVM-MCA-BEGIN stock1
.Lstock1:
    vmovdqu	ymm8, ymmword ptr [rsp + 0x1d0] # 14002992b
    vpaddd	ymm3, ymm8, ymm3 # 140029934
    vpaddd	ymm3, ymm3, ymmword ptr [rsp + 0x150] # 140029938
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x170] # 140029941
    vpaddd	ymm3, ymm3, ymm4 # 14002994a
    vpaddd	ymm4, ymm6, ymmword ptr [rsp + 0x1b0] # 14002994e
    vpaddd	ymm4, ymm4, ymm5 # 140029957
    vpaddd	ymm3, ymm3, ymm4 # 14002995b
    vpaddd	ymm4, ymm9, ymm10 # 14002995f
    vpaddd	ymm4, ymm11, ymm4 # 140029964
    vpaddd	ymm4, ymm12, ymm4 # 140029968
    vpaddd	ymm4, ymm13, ymm4 # 14002996c
    vpaddd	ymm3, ymm3, ymm4 # 140029970
    vpaddd	ymm4, ymm14, ymm15 # 140029974
    vpaddd	ymm1, ymm4, ymm1 # 140029979
    vpaddd	ymm1, ymm1, ymm7 # 14002997d
    vbroadcastss	ymm4, dword ptr [rdx] # 140029981
    vpaddd	ymm1, ymm3, ymm1 # 140029986
    vcvtdq2ps	ymm1, ymm1 # 14002998a
    vmulps	ymm1, ymm4, ymm1 # 14002998e
    vmulps	ymm1, ymm1, ymm2 # 140029992
    vaddps	ymm0, ymm0, ymm1 # 140029996
    add	r13, rcx # 14002999a
    add	rdx, 0x48 # 14002999d
    dec	r8 # 1400299a1
    je .Lstock1 # 1400299a4
    xor	r9d, r9d # 1400299aa
    sub	r9d, dword ptr [rdx - 0x4] # 1400299ad
    vmovdqu	ymm1, ymmword ptr [r13 - 0x80] # 1400299b1
    vmovdqu	ymm2, ymmword ptr [r13 - 0x60] # 1400299b7
    vmovdqu	ymm10, ymmword ptr [r13 - 0x40] # 1400299bd
    vmovdqu	ymm7, ymmword ptr [r13 - 0x20] # 1400299c3
    vpsrlw	ymm3, ymm1, 0x4 # 1400299c9
    vpsrlw	ymm4, ymm1, 0x8 # 1400299ce
    vpsrlw	ymm5, ymm1, 0xc # 1400299d3
    vpbroadcastd	ymm6, dword ptr [rdx - 0x44] # 1400299d8
    vpbroadcastw	ymm8, word ptr [rip + 0x3ecf1] # 1400299de
    vpand	ymm1, ymm8, ymm1 # 1400299e7
    vpmaddwd	ymm1, ymm1, ymm6 # 1400299eb
    vmovdqu	ymmword ptr [rsp + 0x1d0], ymm1 # 1400299ef
    vpbroadcastd	ymm1, dword ptr [rdx - 0x40] # 1400299f8
    vpand	ymm3, ymm8, ymm3 # 1400299fe
    vpmaddwd	ymm1, ymm3, ymm1 # 140029a02
    vmovdqu	ymmword ptr [rsp + 0x150], ymm1 # 140029a06
    vpbroadcastd	ymm1, dword ptr [rdx - 0x3c] # 140029a0f
    vpand	ymm3, ymm8, ymm4 # 140029a15
    vpmaddwd	ymm1, ymm3, ymm1 # 140029a19
    vmovdqu	ymmword ptr [rsp + 0x170], ymm1 # 140029a1d
    vpbroadcastd	ymm1, dword ptr [rdx - 0x38] # 140029a26
    vpmaddwd	ymm4, ymm5, ymm1 # 140029a2c
    vpsrlw	ymm1, ymm2, 0x4 # 140029a30
    vpsrlw	ymm3, ymm2, 0x8 # 140029a35
    vpsrlw	ymm9, ymm2, 0xc # 140029a3a
    vpbroadcastd	ymm5, dword ptr [rdx - 0x34] # 140029a3f
    vpand	ymm2, ymm8, ymm2 # 140029a45
    vpmaddwd	ymm2, ymm2, ymm5 # 140029a49
    vmovdqu	ymmword ptr [rsp + 0x1b0], ymm2 # 140029a4d
    vpbroadcastd	ymm2, dword ptr [rdx - 0x30] # 140029a56
    vpand	ymm1, ymm8, ymm1 # 140029a5c
    vpmaddwd	ymm6, ymm1, ymm2 # 140029a60
    vpbroadcastd	ymm1, dword ptr [rdx - 0x2c] # 140029a64
    vpand	ymm2, ymm8, ymm3 # 140029a6a
    vpmaddwd	ymm5, ymm2, ymm1 # 140029a6e
    vpbroadcastd	ymm1, dword ptr [rdx - 0x28] # 140029a72
    vpmaddwd	ymm9, ymm9, ymm1 # 140029a78
    vpsrlw	ymm1, ymm10, 0x4 # 140029a7c
    vpsrlw	ymm2, ymm10, 0x8 # 140029a82
    vpsrlw	ymm3, ymm10, 0xc # 140029a88
    vpbroadcastd	ymm11, dword ptr [rdx - 0x24] # 140029a8e
    vpand	ymm10, ymm10, ymm8 # 140029a94
    vpmaddwd	ymm10, ymm10, ymm11 # 140029a99
    vpbroadcastd	ymm11, dword ptr [rdx - 0x20] # 140029a9e
    vpand	ymm1, ymm8, ymm1 # 140029aa4
    vpmaddwd	ymm11, ymm11, ymm1 # 140029aa8
    vpbroadcastd	ymm1, dword ptr [rdx - 0x1c] # 140029aac
    vpand	ymm2, ymm8, ymm2 # 140029ab2
    vpmaddwd	ymm12, ymm2, ymm1 # 140029ab6
    vpbroadcastd	ymm1, dword ptr [rdx - 0x18] # 140029aba
    vpmaddwd	ymm13, ymm3, ymm1 # 140029ac0
    vpsrlw	ymm1, ymm7, 0x4 # 140029ac4
    vpbroadcastd	ymm2, dword ptr [rdx - 0x14] # 140029ac9
    vpand	ymm3, ymm8, ymm7 # 140029acf
    vpmaddwd	ymm14, ymm3, ymm2 # 140029ad3
    vpbroadcastd	ymm2, dword ptr [rdx - 0x10] # 140029ad7
    vpand	ymm1, ymm8, ymm1 # 140029add
    vpmaddwd	ymm15, ymm1, ymm2 # 140029ae1
    vpsrlw	ymm1, ymm7, 0x8 # 140029ae5
    vpand	ymm1, ymm8, ymm1 # 140029aea
    vpbroadcastd	ymm2, dword ptr [rdx - 0xc] # 140029aee
    vpmaddwd	ymm1, ymm1, ymm2 # 140029af4
    vpsrlw	ymm2, ymm7, 0xc # 140029af8
    vpbroadcastd	ymm3, dword ptr [rdx - 0x8] # 140029afd
    vpmaddwd	ymm7, ymm2, ymm3 # 140029b03
    vmovd	xmm2, r9d # 140029b07
    vpbroadcastd	ymm3, xmm2 # 140029b0c
    cmp	rax, 0x50 # 140029b11
    jne .Lstock1 # 140029b15
    vmovdqu	ymm2, ymmword ptr [r13] # 140029b1b
    jmp .Lstock1 # 140029b21
# LLVM-MCA-END stock1
# LLVM-MCA-BEGIN stock2
.Lstock2:
    vpaddd	ymm8, ymm9, ymm8 # 14002905a
    vpaddd	ymm8, ymm8, ymmword ptr [rsp + 0x230] # 14002905f
    vmovdqu	ymm9, ymmword ptr [rsp + 0x270] # 140029068
    vpaddd	ymm9, ymm9, ymmword ptr [rsp + 0x290] # 140029071
    vpaddd	ymm8, ymm8, ymm9 # 14002907a
    vmovdqu	ymm9, ymmword ptr [rsp + 0x250] # 14002907f
    vpaddd	ymm9, ymm9, ymmword ptr [rsp + 0x380] # 140029088
    vpaddd	ymm9, ymm9, ymmword ptr [rsp + 0x360] # 140029091
    vpaddd	ymm8, ymm8, ymm9 # 14002909a
    vmovdqu	ymm9, ymmword ptr [rsp + 0x320] # 14002909f
    vpaddd	ymm9, ymm9, ymmword ptr [rsp + 0x3e0] # 1400290a8
    vpaddd	ymm9, ymm9, ymmword ptr [rsp + 0x2e0] # 1400290b1
    vpaddd	ymm9, ymm9, ymm10 # 1400290ba
    vpaddd	ymm9, ymm9, ymm12 # 1400290bf
    vpaddd	ymm8, ymm8, ymm9 # 1400290c4
    vpaddd	ymm2, ymm2, ymm4 # 1400290c9
    vpaddd	ymm2, ymm2, ymm5 # 1400290cd
    vpaddd	ymm2, ymm2, ymm6 # 1400290d1
    vpaddd	ymm2, ymm8, ymm2 # 1400290d5
    vcvtdq2ps	ymm2, ymm2 # 1400290d9
    vbroadcastss	ymm4, dword ptr [rax + rsi] # 1400290dd
    vmulps	ymm2, ymm4, ymm2 # 1400290e3
    vmulps	ymm2, ymm2, ymm3 # 1400290e7
    vaddps	ymm1, ymm1, ymm2 # 1400290eb
    vpaddd	ymm2, ymm7, ymmword ptr [rsp + 0x1d0] # 1400290ef
    vpaddd	ymm2, ymm2, ymmword ptr [rsp + 0x150] # 1400290f8
    vmovdqu	ymm4, ymmword ptr [rsp + 0x1b0] # 140029101
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x170] # 14002910a
    vpaddd	ymm2, ymm2, ymm4 # 140029113
    vmovdqu	ymm4, ymmword ptr [rsp + 0x440] # 140029117
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x190] # 140029120
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x420] # 140029129
    vpaddd	ymm2, ymm2, ymm4 # 140029132
    vmovdqu	ymm4, ymmword ptr [rsp + 0x340] # 140029136
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x400] # 14002913f
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x3c0] # 140029148
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x3a0] # 140029151
    vpaddd	ymm4, ymm4, ymmword ptr [rsp + 0x300] # 14002915a
    vpaddd	ymm2, ymm2, ymm4 # 140029163
    vpaddd	ymm4, ymm11, ymm13 # 140029167
    vpaddd	ymm4, ymm14, ymm4 # 14002916c
    vpaddd	ymm4, ymm15, ymm4 # 140029170
    vpaddd	ymm2, ymm2, ymm4 # 140029174
    vbroadcastss	ymm4, dword ptr [rax + rdi] # 140029178
    vcvtdq2ps	ymm2, ymm2 # 14002917e
    vmulps	ymm2, ymm4, ymm2 # 140029182
    vmulps	ymm2, ymm2, ymm3 # 140029186
    vaddps	ymm0, ymm0, ymm2 # 14002918a
    inc	rbx # 14002918e
    add	rax, 0x48 # 140029191
    add	r9, r11 # 140029195
    cmp	r8, rbx # 140029198
    je .Lstock2 # 14002919b
    cmp	rdx, rbx # 1400291a1
    je .Lstock2 # 1400291a4
    lea	rcx, [r8 + rbx] # 1400291aa
    cmp	rcx, rdx # 1400291ae
    jae .Lstock2 # 1400291b1
    vmovdqu	ymm2, ymmword ptr [r9 - 0x80] # 1400291b7
    vmovdqu	ymm3, ymmword ptr [r9 - 0x60] # 1400291bd
    vpsrlw	ymm4, ymm2, 0x4 # 1400291c3
    vpsrlw	ymm5, ymm2, 0x8 # 1400291c8
    vpsrlw	ymm6, ymm2, 0xc # 1400291cd
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x44] # 1400291d2
    vpbroadcastw	ymm8, word ptr [rip + 0x3f4f6] # 1400291d9
    vpand	ymm2, ymm8, ymm2 # 1400291e2
    vpmaddwd	ymm9, ymm2, ymm7 # 1400291e6
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x40] # 1400291ea
    vpand	ymm4, ymm8, ymm4 # 1400291f1
    vpmaddwd	ymm7, ymm4, ymm7 # 1400291f5
    vmovdqu	ymmword ptr [rsp + 0x230], ymm7 # 1400291f9
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x3c] # 140029202
    vpand	ymm5, ymm8, ymm5 # 140029209
    vpmaddwd	ymm7, ymm5, ymm7 # 14002920d
    vmovdqu	ymmword ptr [rsp + 0x290], ymm7 # 140029211
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x38] # 14002921a
    vpmaddwd	ymm7, ymm6, ymm7 # 140029221
    vmovdqu	ymmword ptr [rsp + 0x270], ymm7 # 140029225
    vpbroadcastd	ymm7, dword ptr [rax + rdi - 0x44] # 14002922e
    vpmaddwd	ymm2, ymm2, ymm7 # 140029235
    vmovdqu	ymmword ptr [rsp + 0x1d0], ymm2 # 140029239
    vpbroadcastd	ymm2, dword ptr [rax + rdi - 0x40] # 140029242
    vpbroadcastd	ymm7, dword ptr [rax + rdi - 0x3c] # 140029249
    vpmaddwd	ymm2, ymm4, ymm2 # 140029250
    vmovdqu	ymmword ptr [rsp + 0x150], ymm2 # 140029254
    vpmaddwd	ymm2, ymm5, ymm7 # 14002925d
    vmovdqu	ymmword ptr [rsp + 0x170], ymm2 # 140029261
    vpbroadcastd	ymm2, dword ptr [rax + rdi - 0x38] # 14002926a
    vpmaddwd	ymm2, ymm6, ymm2 # 140029271
    vmovdqu	ymmword ptr [rsp + 0x1b0], ymm2 # 140029275
    vpsrlw	ymm2, ymm3, 0x4 # 14002927e
    vpsrlw	ymm4, ymm3, 0x8 # 140029283
    vpsrlw	ymm5, ymm3, 0xc # 140029288
    vpand	ymm3, ymm8, ymm3 # 14002928d
    vpbroadcastd	ymm6, dword ptr [rax + rsi - 0x34] # 140029291
    vpmaddwd	ymm6, ymm3, ymm6 # 140029298
    vmovdqu	ymmword ptr [rsp + 0x380], ymm6 # 14002929c
    vpand	ymm2, ymm8, ymm2 # 1400292a5
    vpbroadcastd	ymm6, dword ptr [rax + rsi - 0x30] # 1400292a9
    vpmaddwd	ymm6, ymm2, ymm6 # 1400292b0
    vmovdqu	ymmword ptr [rsp + 0x250], ymm6 # 1400292b4
    vpbroadcastd	ymm6, dword ptr [rax + rsi - 0x2c] # 1400292bd
    vpbroadcastd	ymm7, dword ptr [rax + rdi - 0x34] # 1400292c4
    vpand	ymm4, ymm8, ymm4 # 1400292cb
    vpmaddwd	ymm3, ymm3, ymm7 # 1400292cf
    vmovdqu	ymmword ptr [rsp + 0x190], ymm3 # 1400292d3
    vpbroadcastd	ymm3, dword ptr [rax + rdi - 0x30] # 1400292dc
    vpmaddwd	ymm6, ymm4, ymm6 # 1400292e3
    vmovdqu	ymmword ptr [rsp + 0x360], ymm6 # 1400292e7
    vpmaddwd	ymm2, ymm2, ymm3 # 1400292f0
    vmovdqu	ymmword ptr [rsp + 0x440], ymm2 # 1400292f4
    vpbroadcastd	ymm2, dword ptr [rax + rdi - 0x2c] # 1400292fd
    vpmaddwd	ymm2, ymm4, ymm2 # 140029304
    vmovdqu	ymmword ptr [rsp + 0x420], ymm2 # 140029308
    vpbroadcastd	ymm2, dword ptr [rax + rsi - 0x28] # 140029311
    vpmaddwd	ymm2, ymm5, ymm2 # 140029318
    vmovdqu	ymmword ptr [rsp + 0x3e0], ymm2 # 14002931c
    vpbroadcastd	ymm2, dword ptr [rax + rdi - 0x28] # 140029325
    vpmaddwd	ymm2, ymm5, ymm2 # 14002932c
    vmovdqu	ymmword ptr [rsp + 0x400], ymm2 # 140029330
    vmovdqu	ymm2, ymmword ptr [r9 - 0x40] # 140029339
    vpand	ymm3, ymm8, ymm2 # 14002933f
    vpbroadcastd	ymm4, dword ptr [rax + rsi - 0x24] # 140029343
    vpmaddwd	ymm4, ymm3, ymm4 # 14002934a
    vmovdqu	ymmword ptr [rsp + 0x320], ymm4 # 14002934e
    vpbroadcastd	ymm4, dword ptr [rax + rdi - 0x24] # 140029357
    vpmaddwd	ymm3, ymm3, ymm4 # 14002935e
    vmovdqu	ymmword ptr [rsp + 0x340], ymm3 # 140029362
    vpsrlw	ymm3, ymm2, 0x4 # 14002936b
    vpand	ymm3, ymm8, ymm3 # 140029370
    vpbroadcastd	ymm4, dword ptr [rax + rsi - 0x20] # 140029374
    vpmaddwd	ymm4, ymm3, ymm4 # 14002937b
    vmovdqu	ymmword ptr [rsp + 0x2e0], ymm4 # 14002937f
    vpbroadcastd	ymm4, dword ptr [rax + rdi - 0x20] # 140029388
    vpmaddwd	ymm3, ymm3, ymm4 # 14002938f
    vmovdqu	ymmword ptr [rsp + 0x3c0], ymm3 # 140029393
    vpsrlw	ymm3, ymm2, 0x8 # 14002939c
    vpand	ymm3, ymm8, ymm3 # 1400293a1
    vpbroadcastd	ymm4, dword ptr [rax + rsi - 0x1c] # 1400293a5
    vpmaddwd	ymm10, ymm3, ymm4 # 1400293ac
    vpbroadcastd	ymm4, dword ptr [rax + rdi - 0x1c] # 1400293b0
    vpmaddwd	ymm3, ymm3, ymm4 # 1400293b7
    vmovdqu	ymmword ptr [rsp + 0x3a0], ymm3 # 1400293bb
    vpsrlw	ymm2, ymm2, 0xc # 1400293c4
    vpbroadcastd	ymm3, dword ptr [rax + rsi - 0x18] # 1400293c9
    vpbroadcastd	ymm4, dword ptr [rax + rdi - 0x18] # 1400293d0
    vpmaddwd	ymm12, ymm2, ymm3 # 1400293d7
    vpmaddwd	ymm2, ymm2, ymm4 # 1400293db
    vmovdqu	ymmword ptr [rsp + 0x300], ymm2 # 1400293df
    vmovdqu	ymm3, ymmword ptr [r9 - 0x20] # 1400293e8
    vpand	ymm4, ymm8, ymm3 # 1400293ee
    vpbroadcastd	ymm2, dword ptr [rax + rsi - 0x14] # 1400293f2
    vpbroadcastd	ymm5, dword ptr [rax + rdi - 0x14] # 1400293f9
    vpmaddwd	ymm2, ymm4, ymm2 # 140029400
    vpmaddwd	ymm11, ymm4, ymm5 # 140029404
    vpsrlw	ymm4, ymm3, 0x4 # 140029408
    vpand	ymm5, ymm8, ymm4 # 14002940d
    vpbroadcastd	ymm4, dword ptr [rax + rsi - 0x10] # 140029411
    vpbroadcastd	ymm6, dword ptr [rax + rdi - 0x10] # 140029418
    vpmaddwd	ymm4, ymm5, ymm4 # 14002941f
    vpmaddwd	ymm13, ymm5, ymm6 # 140029423
    vpsrlw	ymm5, ymm3, 0x8 # 140029427
    vpand	ymm6, ymm8, ymm5 # 14002942c
    vpbroadcastd	ymm5, dword ptr [rax + rsi - 0xc] # 140029430
    vpbroadcastd	ymm7, dword ptr [rax + rdi - 0xc] # 140029437
    vpmaddwd	ymm5, ymm6, ymm5 # 14002943e
    vpmaddwd	ymm14, ymm6, ymm7 # 140029442
    vpbroadcastd	ymm6, dword ptr [rax + rsi - 0x8] # 140029446
    vpsrlw	ymm3, ymm3, 0xc # 14002944d
    vpmaddwd	ymm6, ymm3, ymm6 # 140029452
    vpbroadcastd	ymm7, dword ptr [rax + rdi - 0x8] # 140029456
    vpmaddwd	ymm15, ymm3, ymm7 # 14002945d
    xor	ecx, ecx # 140029461
    sub	ecx, dword ptr [rax + rsi - 0x4] # 140029463
    xor	r14d, r14d # 140029467
    sub	r14d, dword ptr [rax + rdi - 0x4] # 14002946a
    vmovd	xmm3, ecx # 14002946f
    vpbroadcastd	ymm8, xmm3 # 140029473
    vmovd	xmm3, r14d # 140029478
    vpbroadcastd	ymm7, xmm3 # 14002947d
    cmp	r10, 0x50 # 140029482
    jne .Lstock2 # 140029486
    vmovdqu	ymm3, ymmword ptr [r9] # 14002948c
    jmp .Lstock2 # 140029491
# LLVM-MCA-END stock2
# LLVM-MCA-BEGIN stock4
.Lstock4:
    lea	rcx, [r11 + r13] # 140028330
    cmp	rcx, rdx # 140028334
    jae .Lstock4 # 140028337
    lea	rcx, [r9 + r11] # 14002833d
    cmp	rcx, rdx # 140028341
    jae .Lstock4 # 140028344
    lea	rcx, [2*r13] # 14002834a
    add	rcx, r13 # 140028352
    add	rcx, r11 # 140028355
    cmp	rcx, rdx # 140028358
    jae .Lstock4 # 14002835b
    cmp	r10, 0x50 # 140028361
    vmovups	ymmword ptr [rsp + 0x1d0], ymm1 # 140028365
    vmovups	ymmword ptr [rsp + 0x150], ymm2 # 14002836e
    vmovups	ymmword ptr [rsp + 0x170], ymm3 # 140028377
    vmovups	ymmword ptr [rsp + 0x1b0], ymm6 # 140028380
    jne .Lstock4 # 140028389
    vmovdqu	ymm4, ymmword ptr [rdi] # 14002838b
    jmp .Lstock4 # 14002838f
    xor	ecx, ecx # 1400283aa
    sub	ecx, dword ptr [rax + r12 - 0x4] # 1400283ac
    vmovd	xmm0, ecx # 1400283b1
    vpbroadcastd	ymm1, xmm0 # 1400283b5
    xor	ecx, ecx # 1400283ba
    sub	ecx, dword ptr [rax + rbp - 0x4] # 1400283bc
    vmovd	xmm0, ecx # 1400283c0
    vpbroadcastd	ymm0, xmm0 # 1400283c4
    xor	ecx, ecx # 1400283c9
    sub	ecx, dword ptr [rax + rsi - 0x4] # 1400283cb
    xor	r14d, r14d # 1400283cf
    sub	r14d, dword ptr [rax + r8 - 0x4] # 1400283d2
    vmovd	xmm2, ecx # 1400283d7
    vpbroadcastd	ymm12, xmm2 # 1400283db
    vmovd	xmm2, r14d # 1400283e0
    vpbroadcastd	ymm10, xmm2 # 1400283e5
    vmovdqu	ymm2, ymmword ptr [rdi - 0x80] # 1400283ea
    vmovdqu	ymm6, ymmword ptr [rdi - 0x60] # 1400283ef
    vmovdqu	ymm5, ymmword ptr [rdi - 0x40] # 1400283f4
    vpsrlw	ymm8, ymm2, 0xc # 1400283f9
    vpsrlw	ymm7, ymm2, 0x8 # 1400283fe
    vpsrlw	ymm9, ymm2, 0x4 # 140028403
    vpbroadcastd	ymm13, dword ptr [rax + r12 - 0x44] # 140028408
    vpbroadcastw	ymm3, word ptr [rip + 0x402c0] # 14002840f
    vpand	ymm11, ymm2, ymm3 # 140028418
    vpmaddwd	ymm2, ymm11, ymm13 # 14002841c
    vpaddd	ymm1, ymm2, ymm1 # 140028421
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x40] # 140028425
    vpand	ymm14, ymm9, ymm3 # 14002842c
    vpmaddwd	ymm2, ymm14, ymm2 # 140028430
    vpbroadcastd	ymm9, dword ptr [rax + r12 - 0x3c] # 140028434
    vpaddd	ymm1, ymm1, ymm2 # 14002843b
    vpand	ymm15, ymm7, ymm3 # 14002843f
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x38] # 140028443
    vpmaddwd	ymm7, ymm15, ymm9 # 14002844a
    vpmaddwd	ymm2, ymm8, ymm2 # 14002844f
    vpaddd	ymm2, ymm7, ymm2 # 140028453
    vpaddd	ymm9, ymm1, ymm2 # 140028457
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x44] # 14002845b
    vpmaddwd	ymm1, ymm11, ymm1 # 140028462
    vpaddd	ymm0, ymm1, ymm0 # 140028466
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x40] # 14002846a
    vpmaddwd	ymm1, ymm14, ymm1 # 140028471
    vpaddd	ymm0, ymm0, ymm1 # 140028475
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x3c] # 140028479
    vpbroadcastd	ymm2, dword ptr [rax + rbp - 0x38] # 140028480
    vpmaddwd	ymm1, ymm15, ymm1 # 140028487
    vpmaddwd	ymm2, ymm8, ymm2 # 14002848b
    vpaddd	ymm1, ymm1, ymm2 # 14002848f
    vpaddd	ymm7, ymm0, ymm1 # 140028493
    vpbroadcastd	ymm0, dword ptr [rax + rsi - 0x44] # 140028497
    vpmaddwd	ymm0, ymm11, ymm0 # 14002849e
    vpaddd	ymm0, ymm12, ymm0 # 1400284a2
    vpbroadcastd	ymm1, dword ptr [rax + rsi - 0x40] # 1400284a6
    vpmaddwd	ymm1, ymm14, ymm1 # 1400284ad
    vpaddd	ymm0, ymm0, ymm1 # 1400284b1
    vpbroadcastd	ymm1, dword ptr [rax + rsi - 0x3c] # 1400284b5
    vpbroadcastd	ymm2, dword ptr [rax + rsi - 0x38] # 1400284bc
    vpmaddwd	ymm1, ymm15, ymm1 # 1400284c3
    vpmaddwd	ymm2, ymm8, ymm2 # 1400284c7
    vpaddd	ymm1, ymm1, ymm2 # 1400284cb
    vpaddd	ymm13, ymm0, ymm1 # 1400284cf
    vpbroadcastd	ymm0, dword ptr [rax + r8 - 0x44] # 1400284d3
    vpmaddwd	ymm0, ymm11, ymm0 # 1400284da
    vpaddd	ymm0, ymm10, ymm0 # 1400284de
    vpbroadcastd	ymm1, dword ptr [rax + r8 - 0x40] # 1400284e2
    vpmaddwd	ymm1, ymm14, ymm1 # 1400284e9
    vpaddd	ymm0, ymm0, ymm1 # 1400284ed
    vpbroadcastd	ymm1, dword ptr [rax + r8 - 0x3c] # 1400284f1
    vpbroadcastd	ymm2, dword ptr [rax + r8 - 0x38] # 1400284f8
    vpmaddwd	ymm1, ymm15, ymm1 # 1400284ff
    vpmaddwd	ymm2, ymm8, ymm2 # 140028503
    vpaddd	ymm1, ymm1, ymm2 # 140028507
    vpaddd	ymm11, ymm0, ymm1 # 14002850b
    vpsrlw	ymm12, ymm6, 0xc # 14002850f
    vpsrlw	ymm0, ymm6, 0x8 # 140028514
    vpbroadcastd	ymm1, dword ptr [rax + r12 - 0x34] # 140028519
    vpsrlw	ymm2, ymm6, 0x4 # 140028520
    vpand	ymm15, ymm6, ymm3 # 140028525
    vpbroadcastd	ymm6, dword ptr [rax + r12 - 0x30] # 140028529
    vpmaddwd	ymm8, ymm15, ymm1 # 140028530
    vpand	ymm1, ymm2, ymm3 # 140028534
    vpmaddwd	ymm2, ymm1, ymm6 # 140028538
    vpaddd	ymm6, ymm8, ymm2 # 14002853c
    vpbroadcastd	ymm8, dword ptr [rax + r12 - 0x2c] # 140028540
    vpand	ymm2, ymm0, ymm3 # 140028547
    vpmaddwd	ymm0, ymm8, ymm2 # 14002854b
    vpaddd	ymm0, ymm6, ymm0 # 14002854f
    vpaddd	ymm8, ymm9, ymm0 # 140028553
    vpbroadcastd	ymm0, dword ptr [rax + r12 - 0x28] # 140028557
    vpmaddwd	ymm14, ymm12, ymm0 # 14002855e
    vpbroadcastd	ymm0, dword ptr [rax + rbp - 0x34] # 140028562
    vpmaddwd	ymm0, ymm15, ymm0 # 140028569
    vpbroadcastd	ymm6, dword ptr [rax + rbp - 0x30] # 14002856d
    vpmaddwd	ymm6, ymm1, ymm6 # 140028574
    vpaddd	ymm0, ymm0, ymm6 # 140028578
    vpbroadcastd	ymm6, dword ptr [rax + rbp - 0x2c] # 14002857c
    vpmaddwd	ymm6, ymm2, ymm6 # 140028583
    vpaddd	ymm0, ymm0, ymm6 # 140028587
    vpbroadcastd	ymm6, dword ptr [rax + rbp - 0x28] # 14002858b
    vpbroadcastd	ymm9, dword ptr [rax + rsi - 0x34] # 140028592
    vpaddd	ymm10, ymm7, ymm0 # 140028599
    vpmaddwd	ymm0, ymm15, ymm9 # 14002859d
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x30] # 1400285a2
    vpmaddwd	ymm7, ymm1, ymm7 # 1400285a9
    vpaddd	ymm7, ymm0, ymm7 # 1400285ad
    vpbroadcastd	ymm9, dword ptr [rax + rsi - 0x2c] # 1400285b1
    vpmaddwd	ymm0, ymm12, ymm6 # 1400285b8
    vpmaddwd	ymm6, ymm9, ymm2 # 1400285bc
    vpaddd	ymm6, ymm7, ymm6 # 1400285c0
    vpaddd	ymm6, ymm13, ymm6 # 1400285c4
    vpbroadcastd	ymm7, dword ptr [rax + rsi - 0x28] # 1400285c8
    vpbroadcastd	ymm9, dword ptr [rax + r8 - 0x34] # 1400285cf
    vpmaddwd	ymm13, ymm12, ymm7 # 1400285d6
    vpmaddwd	ymm7, ymm15, ymm9 # 1400285da
    vpbroadcastd	ymm9, dword ptr [rax + r8 - 0x30] # 1400285df
    vpmaddwd	ymm1, ymm9, ymm1 # 1400285e6
    vpaddd	ymm1, ymm7, ymm1 # 1400285ea
    vpbroadcastd	ymm7, dword ptr [rax + r8 - 0x2c] # 1400285ee
    vpmaddwd	ymm2, ymm2, ymm7 # 1400285f5
    vpaddd	ymm1, ymm1, ymm2 # 1400285f9
    vpbroadcastd	ymm2, dword ptr [rax + r8 - 0x28] # 1400285fd
    vpaddd	ymm7, ymm11, ymm1 # 140028604
    vpmaddwd	ymm11, ymm12, ymm2 # 140028608
    vpsrlw	ymm9, ymm5, 0xc # 14002860c
    vpsrlw	ymm1, ymm5, 0x4 # 140028611
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x24] # 140028616
    vpand	ymm12, ymm5, ymm3 # 14002861d
    vpmaddwd	ymm2, ymm12, ymm2 # 140028621
    vpaddd	ymm2, ymm14, ymm2 # 140028625
    vpbroadcastd	ymm15, dword ptr [rax + r12 - 0x20] # 140028629
    vpand	ymm14, ymm1, ymm3 # 140028630
    vpmaddwd	ymm1, ymm14, ymm15 # 140028634
    vpaddd	ymm1, ymm2, ymm1 # 140028639
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x1c] # 14002863d
    vpsrlw	ymm5, ymm5, 0x8 # 140028644
    vpand	ymm15, ymm5, ymm3 # 140028649
    vpmaddwd	ymm2, ymm15, ymm2 # 14002864d
    vpaddd	ymm1, ymm1, ymm2 # 140028651
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x18] # 140028655
    vpmaddwd	ymm2, ymm9, ymm2 # 14002865c
    vpaddd	ymm1, ymm1, ymm2 # 140028660
    vpaddd	ymm5, ymm8, ymm1 # 140028664
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x24] # 140028668
    vpmaddwd	ymm1, ymm12, ymm1 # 14002866f
    vpaddd	ymm0, ymm0, ymm1 # 140028673
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x20] # 140028677
    vpmaddwd	ymm1, ymm14, ymm1 # 14002867e
    vpaddd	ymm0, ymm0, ymm1 # 140028682
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x1c] # 140028686
    vpmaddwd	ymm1, ymm15, ymm1 # 14002868d
    vpaddd	ymm0, ymm0, ymm1 # 140028691
    vpbroadcastd	ymm1, dword ptr [rax + rbp - 0x18] # 140028695
    vpmaddwd	ymm1, ymm9, ymm1 # 14002869c
    vpaddd	ymm0, ymm0, ymm1 # 1400286a0
    vpaddd	ymm8, ymm10, ymm0 # 1400286a4
    vpbroadcastd	ymm0, dword ptr [rax + rsi - 0x24] # 1400286a8
    vpmaddwd	ymm0, ymm12, ymm0 # 1400286af
    vpaddd	ymm0, ymm13, ymm0 # 1400286b3
    vpbroadcastd	ymm1, dword ptr [rax + rsi - 0x20] # 1400286b7
    vpmaddwd	ymm1, ymm14, ymm1 # 1400286be
    vpaddd	ymm0, ymm0, ymm1 # 1400286c2
    vpbroadcastd	ymm1, dword ptr [rax + rsi - 0x1c] # 1400286c6
    vpmaddwd	ymm1, ymm15, ymm1 # 1400286cd
    vpaddd	ymm0, ymm0, ymm1 # 1400286d1
    vpbroadcastd	ymm1, dword ptr [rax + rsi - 0x18] # 1400286d5
    vpmaddwd	ymm1, ymm9, ymm1 # 1400286dc
    vpaddd	ymm0, ymm0, ymm1 # 1400286e0
    vpbroadcastd	ymm1, dword ptr [rax + r8 - 0x24] # 1400286e4
    vpaddd	ymm6, ymm6, ymm0 # 1400286eb
    vpmaddwd	ymm0, ymm12, ymm1 # 1400286ef
    vmovdqu	ymm1, ymmword ptr [rdi - 0x20] # 1400286f3
    vpaddd	ymm0, ymm11, ymm0 # 1400286f8
    vpbroadcastd	ymm2, dword ptr [rax + r8 - 0x20] # 1400286fc
    vpmaddwd	ymm2, ymm14, ymm2 # 140028703
    vpaddd	ymm0, ymm0, ymm2 # 140028707
    vpbroadcastd	ymm2, dword ptr [rax + r8 - 0x1c] # 14002870b
    vpmaddwd	ymm2, ymm15, ymm2 # 140028712
    vpaddd	ymm0, ymm0, ymm2 # 140028716
    vpbroadcastd	ymm2, dword ptr [rax + r8 - 0x18] # 14002871a
    vpmaddwd	ymm2, ymm9, ymm2 # 140028721
    vpaddd	ymm0, ymm0, ymm2 # 140028725
    vpaddd	ymm7, ymm7, ymm0 # 140028729
    vpsrlw	ymm9, ymm1, 0xc # 14002872d
    vpsrlw	ymm2, ymm1, 0x8 # 140028732
    vpsrlw	ymm0, ymm1, 0x4 # 140028737
    vpbroadcastd	ymm11, dword ptr [rax + r12 - 0x14] # 14002873c
    vpand	ymm10, ymm1, ymm3 # 140028743
    vpmaddwd	ymm1, ymm10, ymm11 # 140028747
    vpbroadcastd	ymm11, dword ptr [rax + r12 - 0x10] # 14002874c
    vpand	ymm0, ymm0, ymm3 # 140028753
    vpmaddwd	ymm11, ymm11, ymm0 # 140028757
    vpaddd	ymm1, ymm11, ymm1 # 14002875b
    vpbroadcastd	ymm12, dword ptr [rax + r12 - 0xc] # 14002875f
    vpand	ymm11, ymm2, ymm3 # 140028766
    vpmaddwd	ymm2, ymm11, ymm12 # 14002876a
    vpaddd	ymm1, ymm1, ymm2 # 14002876f
    vpbroadcastd	ymm2, dword ptr [rax + r12 - 0x8] # 140028773
    vpmaddwd	ymm2, ymm9, ymm2 # 14002877a
    vpaddd	ymm1, ymm1, ymm2 # 14002877e
    vpbroadcastd	ymm2, dword ptr [rax + rbp - 0x14] # 140028782
    vpaddd	ymm5, ymm5, ymm1 # 140028789
    vpmaddwd	ymm1, ymm10, ymm2 # 14002878d
    vpbroadcastd	ymm2, dword ptr [rax + rbp - 0x10] # 140028791
    vpmaddwd	ymm2, ymm0, ymm2 # 140028798
    vpaddd	ymm1, ymm1, ymm2 # 14002879c
    vpbroadcastd	ymm2, dword ptr [rax + rbp - 0xc] # 1400287a0
    vpmaddwd	ymm2, ymm11, ymm2 # 1400287a7
    vpaddd	ymm1, ymm1, ymm2 # 1400287ab
    vpbroadcastd	ymm2, dword ptr [rax + rbp - 0x8] # 1400287af
    vpmaddwd	ymm2, ymm9, ymm2 # 1400287b6
    vpaddd	ymm1, ymm1, ymm2 # 1400287ba
    vpbroadcastd	ymm2, dword ptr [rax + rsi - 0x14] # 1400287be
    vpaddd	ymm1, ymm8, ymm1 # 1400287c5
    vpmaddwd	ymm2, ymm10, ymm2 # 1400287c9
    vpbroadcastd	ymm8, dword ptr [rax + rsi - 0x10] # 1400287cd
    vpmaddwd	ymm8, ymm8, ymm0 # 1400287d4
    vpaddd	ymm2, ymm8, ymm2 # 1400287d8
    vpbroadcastd	ymm8, dword ptr [rax + rsi - 0xc] # 1400287dc
    vpmaddwd	ymm8, ymm11, ymm8 # 1400287e3
    vpaddd	ymm2, ymm8, ymm2 # 1400287e8
    vpbroadcastd	ymm8, dword ptr [rax + rsi - 0x8] # 1400287ec
    vpmaddwd	ymm8, ymm9, ymm8 # 1400287f3
    vpaddd	ymm2, ymm8, ymm2 # 1400287f8
    vpbroadcastd	ymm8, dword ptr [rax + r8 - 0x14] # 1400287fc
    vpaddd	ymm2, ymm6, ymm2 # 140028803
    vpmaddwd	ymm6, ymm10, ymm8 # 140028807
    vpbroadcastd	ymm8, dword ptr [rax + r8 - 0x10] # 14002880c
    vpmaddwd	ymm0, ymm8, ymm0 # 140028813
    vpaddd	ymm0, ymm6, ymm0 # 140028817
    vpbroadcastd	ymm6, dword ptr [rax + r8 - 0xc] # 14002881b
    vpmaddwd	ymm6, ymm11, ymm6 # 140028822
    vpaddd	ymm0, ymm0, ymm6 # 140028826
    vpbroadcastd	ymm6, dword ptr [rax + r8 - 0x8] # 14002882a
    vpmaddwd	ymm6, ymm9, ymm6 # 140028831
    vpaddd	ymm0, ymm0, ymm6 # 140028835
    vbroadcastss	ymm6, dword ptr [rax + r12] # 140028839
    vpaddd	ymm0, ymm7, ymm0 # 14002883f
    vcvtdq2ps	ymm5, ymm5 # 140028843
    vmulps	ymm5, ymm6, ymm5 # 140028847
    vmulps	ymm5, ymm5, ymm4 # 14002884b
    vmovups	ymm6, ymmword ptr [rsp + 0x1b0] # 14002884f
    vaddps	ymm6, ymm6, ymm5 # 140028858
    vbroadcastss	ymm5, dword ptr [rax + rbp] # 14002885c
    vcvtdq2ps	ymm1, ymm1 # 140028862
    vmulps	ymm1, ymm5, ymm1 # 140028866
    vmulps	ymm1, ymm1, ymm4 # 14002886a
    vbroadcastss	ymm5, dword ptr [rax + rsi] # 14002886e
    vmovups	ymm3, ymmword ptr [rsp + 0x170] # 140028874
    vaddps	ymm3, ymm3, ymm1 # 14002887d
    vcvtdq2ps	ymm1, ymm2 # 140028881
    vmulps	ymm1, ymm5, ymm1 # 140028885
    vmulps	ymm1, ymm1, ymm4 # 140028889
    vmovups	ymm2, ymmword ptr [rsp + 0x150] # 14002888d
    vaddps	ymm2, ymm2, ymm1 # 140028896
    vbroadcastss	ymm1, dword ptr [rax + r8] # 14002889a
    vcvtdq2ps	ymm0, ymm0 # 1400288a0
    vmulps	ymm0, ymm1, ymm0 # 1400288a4
    vmulps	ymm0, ymm0, ymm4 # 1400288a8
    vmovups	ymm1, ymmword ptr [rsp + 0x1d0] # 1400288ac
    vaddps	ymm1, ymm1, ymm0 # 1400288b5
    cmp	rbx, r11 # 1400288b9
    je .Lstock4 # 1400288bc
    inc	r11 # 1400288be
    add	rdi, r10 # 1400288c1
    add	rdi, r10 # 1400288c4
    add	rax, 0x48 # 1400288c7
    cmp	rdx, r11 # 1400288cb
    jne .Lstock4 # 1400288ce
# LLVM-MCA-END stock4
# LLVM-MCA-BEGIN gpr1
.Lgpr1:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002ae60
    vpand	ymm13, ymm11, ymm8 # 14002ae64
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002ae69
    vpmaddwd	ymm1, ymm13, ymm14 # 14002ae6e
    vpsrlw	ymm13, ymm11, 0x4 # 14002ae73
    vpand	ymm13, ymm13, ymm8 # 14002ae79
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002ae7e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ae84
    vpaddd	ymm1, ymm15, ymm1 # 14002ae89
    vpsrlw	ymm13, ymm11, 0x8 # 14002ae8d
    vpand	ymm13, ymm13, ymm8 # 14002ae93
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002ae98
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ae9e
    vpaddd	ymm1, ymm15, ymm1 # 14002aea3
    vpsrlw	ymm13, ymm11, 0xc # 14002aea7
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002aead
    vpmaddwd	ymm15, ymm13, ymm14 # 14002aeb3
    vpaddd	ymm1, ymm15, ymm1 # 14002aeb8
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002aebc
    vpand	ymm13, ymm12, ymm8 # 14002aec1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002aec6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002aecc
    vpaddd	ymm1, ymm15, ymm1 # 14002aed1
    vpsrlw	ymm13, ymm12, 0x4 # 14002aed5
    vpand	ymm13, ymm13, ymm8 # 14002aedb
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002aee0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002aee6
    vpaddd	ymm1, ymm15, ymm1 # 14002aeeb
    vpsrlw	ymm13, ymm12, 0x8 # 14002aeef
    vpand	ymm13, ymm13, ymm8 # 14002aef5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002aefa
    vpmaddwd	ymm15, ymm13, ymm14 # 14002af00
    vpaddd	ymm1, ymm15, ymm1 # 14002af05
    vpsrlw	ymm13, ymm12, 0xc # 14002af09
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002af0f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002af15
    vpaddd	ymm1, ymm15, ymm1 # 14002af1a
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002af1e
    vpand	ymm13, ymm11, ymm8 # 14002af23
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002af28
    vpmaddwd	ymm15, ymm13, ymm14 # 14002af2e
    vpaddd	ymm1, ymm15, ymm1 # 14002af33
    vpsrlw	ymm13, ymm11, 0x4 # 14002af37
    vpand	ymm13, ymm13, ymm8 # 14002af3d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002af42
    vpmaddwd	ymm15, ymm13, ymm14 # 14002af48
    vpaddd	ymm1, ymm15, ymm1 # 14002af4d
    vpsrlw	ymm13, ymm11, 0x8 # 14002af51
    vpand	ymm13, ymm13, ymm8 # 14002af57
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002af5c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002af62
    vpaddd	ymm1, ymm15, ymm1 # 14002af67
    vpsrlw	ymm13, ymm11, 0xc # 14002af6b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002af71
    vpmaddwd	ymm15, ymm13, ymm14 # 14002af77
    vpaddd	ymm1, ymm15, ymm1 # 14002af7c
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002af80
    vpand	ymm13, ymm12, ymm8 # 14002af85
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002af8a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002af90
    vpaddd	ymm1, ymm15, ymm1 # 14002af95
    vpsrlw	ymm13, ymm12, 0x4 # 14002af99
    vpand	ymm13, ymm13, ymm8 # 14002af9f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002afa4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002afaa
    vpaddd	ymm1, ymm15, ymm1 # 14002afaf
    vpsrlw	ymm13, ymm12, 0x8 # 14002afb3
    vpand	ymm13, ymm13, ymm8 # 14002afb9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002afbe
    vpmaddwd	ymm15, ymm13, ymm14 # 14002afc4
    vpaddd	ymm1, ymm15, ymm1 # 14002afc9
    vpsrlw	ymm13, ymm12, 0xc # 14002afcd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002afd3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002afd9
    vpaddd	ymm1, ymm15, ymm1 # 14002afde
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002afe2
    mov	eax, dword ptr [rdx + 0x40] # 14002afea
    neg	eax # 14002afed
    vmovd	xmm14, eax # 14002afef
    vpbroadcastd	ymm14, xmm14 # 14002aff3
    vpaddd	ymm1, ymm14, ymm1 # 14002aff8
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002affc
    vcvtdq2ps	ymm1, ymm1 # 14002b002
    vmulps	ymm1, ymm14, ymm1 # 14002b006
    vmulps	ymm1, ymm11, ymm1 # 14002b00a
    vaddps	ymm0, ymm0, ymm1 # 14002b00e
    add	rdx, 0x48 # 14002b012
    add	rcx, 0xa0 # 14002b016
    dec	r8 # 14002b01d
    jne .Lgpr1 # 14002b020
# LLVM-MCA-END gpr1
# LLVM-MCA-BEGIN gpr2
.Lgpr2:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002b100
    vpand	ymm13, ymm11, ymm8 # 14002b104
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002b109
    vpmaddwd	ymm2, ymm13, ymm14 # 14002b10e
    vpbroadcastd	ymm14, dword ptr [rax] # 14002b113
    vpmaddwd	ymm3, ymm13, ymm14 # 14002b118
    vpsrlw	ymm13, ymm11, 0x4 # 14002b11d
    vpand	ymm13, ymm13, ymm8 # 14002b123
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002b128
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b12e
    vpaddd	ymm2, ymm15, ymm2 # 14002b133
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002b137
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b13d
    vpaddd	ymm3, ymm15, ymm3 # 14002b142
    vpsrlw	ymm13, ymm11, 0x8 # 14002b146
    vpand	ymm13, ymm13, ymm8 # 14002b14c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002b151
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b157
    vpaddd	ymm2, ymm15, ymm2 # 14002b15c
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002b160
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b166
    vpaddd	ymm3, ymm15, ymm3 # 14002b16b
    vpsrlw	ymm13, ymm11, 0xc # 14002b16f
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002b175
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b17b
    vpaddd	ymm2, ymm15, ymm2 # 14002b180
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002b184
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b18a
    vpaddd	ymm3, ymm15, ymm3 # 14002b18f
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002b193
    vpand	ymm13, ymm12, ymm8 # 14002b198
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002b19d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b1a3
    vpaddd	ymm2, ymm15, ymm2 # 14002b1a8
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002b1ac
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b1b2
    vpaddd	ymm3, ymm15, ymm3 # 14002b1b7
    vpsrlw	ymm13, ymm12, 0x4 # 14002b1bb
    vpand	ymm13, ymm13, ymm8 # 14002b1c1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002b1c6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b1cc
    vpaddd	ymm2, ymm15, ymm2 # 14002b1d1
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002b1d5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b1db
    vpaddd	ymm3, ymm15, ymm3 # 14002b1e0
    vpsrlw	ymm13, ymm12, 0x8 # 14002b1e4
    vpand	ymm13, ymm13, ymm8 # 14002b1ea
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002b1ef
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b1f5
    vpaddd	ymm2, ymm15, ymm2 # 14002b1fa
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002b1fe
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b204
    vpaddd	ymm3, ymm15, ymm3 # 14002b209
    vpsrlw	ymm13, ymm12, 0xc # 14002b20d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002b213
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b219
    vpaddd	ymm2, ymm15, ymm2 # 14002b21e
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002b222
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b228
    vpaddd	ymm3, ymm15, ymm3 # 14002b22d
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002b231
    vpand	ymm13, ymm11, ymm8 # 14002b236
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002b23b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b241
    vpaddd	ymm2, ymm15, ymm2 # 14002b246
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002b24a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b250
    vpaddd	ymm3, ymm15, ymm3 # 14002b255
    vpsrlw	ymm13, ymm11, 0x4 # 14002b259
    vpand	ymm13, ymm13, ymm8 # 14002b25f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002b264
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b26a
    vpaddd	ymm2, ymm15, ymm2 # 14002b26f
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002b273
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b279
    vpaddd	ymm3, ymm15, ymm3 # 14002b27e
    vpsrlw	ymm13, ymm11, 0x8 # 14002b282
    vpand	ymm13, ymm13, ymm8 # 14002b288
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002b28d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b293
    vpaddd	ymm2, ymm15, ymm2 # 14002b298
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002b29c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b2a2
    vpaddd	ymm3, ymm15, ymm3 # 14002b2a7
    vpsrlw	ymm13, ymm11, 0xc # 14002b2ab
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002b2b1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b2b7
    vpaddd	ymm2, ymm15, ymm2 # 14002b2bc
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002b2c0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b2c6
    vpaddd	ymm3, ymm15, ymm3 # 14002b2cb
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002b2cf
    vpand	ymm13, ymm12, ymm8 # 14002b2d4
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002b2d9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b2df
    vpaddd	ymm2, ymm15, ymm2 # 14002b2e4
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002b2e8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b2ee
    vpaddd	ymm3, ymm15, ymm3 # 14002b2f3
    vpsrlw	ymm13, ymm12, 0x4 # 14002b2f7
    vpand	ymm13, ymm13, ymm8 # 14002b2fd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002b302
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b308
    vpaddd	ymm2, ymm15, ymm2 # 14002b30d
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002b311
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b317
    vpaddd	ymm3, ymm15, ymm3 # 14002b31c
    vpsrlw	ymm13, ymm12, 0x8 # 14002b320
    vpand	ymm13, ymm13, ymm8 # 14002b326
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002b32b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b331
    vpaddd	ymm2, ymm15, ymm2 # 14002b336
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002b33a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b340
    vpaddd	ymm3, ymm15, ymm3 # 14002b345
    vpsrlw	ymm13, ymm12, 0xc # 14002b349
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002b34f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b355
    vpaddd	ymm2, ymm15, ymm2 # 14002b35a
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002b35e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b364
    vpaddd	ymm3, ymm15, ymm3 # 14002b369
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002b36d
    mov	r10d, dword ptr [rdx + 0x40] # 14002b375
    neg	r10d # 14002b379
    vmovd	xmm14, r10d # 14002b37c
    vpbroadcastd	ymm14, xmm14 # 14002b381
    vpaddd	ymm2, ymm14, ymm2 # 14002b386
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002b38a
    vcvtdq2ps	ymm2, ymm2 # 14002b390
    vmulps	ymm2, ymm14, ymm2 # 14002b394
    vmulps	ymm2, ymm11, ymm2 # 14002b398
    vaddps	ymm0, ymm0, ymm2 # 14002b39c
    add	rdx, 0x48 # 14002b3a0
    mov	r10d, dword ptr [rax + 0x40] # 14002b3a4
    neg	r10d # 14002b3a8
    vmovd	xmm14, r10d # 14002b3ab
    vpbroadcastd	ymm14, xmm14 # 14002b3b0
    vpaddd	ymm3, ymm14, ymm3 # 14002b3b5
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002b3b9
    vcvtdq2ps	ymm3, ymm3 # 14002b3bf
    vmulps	ymm3, ymm14, ymm3 # 14002b3c3
    vmulps	ymm3, ymm11, ymm3 # 14002b3c7
    vaddps	ymm1, ymm1, ymm3 # 14002b3cb
    add	rax, 0x48 # 14002b3cf
    add	rcx, 0xa0 # 14002b3d3
    dec	r8 # 14002b3da
    jne .Lgpr2 # 14002b3dd
# LLVM-MCA-END gpr2
# LLVM-MCA-BEGIN gpr4
.Lgpr4:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002b4c0
    vpand	ymm13, ymm11, ymm8 # 14002b4c4
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002b4c9
    vpmaddwd	ymm4, ymm13, ymm14 # 14002b4ce
    vpbroadcastd	ymm14, dword ptr [r10] # 14002b4d3
    vpmaddwd	ymm5, ymm13, ymm14 # 14002b4d8
    vpbroadcastd	ymm14, dword ptr [rax] # 14002b4dd
    vpmaddwd	ymm6, ymm13, ymm14 # 14002b4e2
    vpbroadcastd	ymm14, dword ptr [r11] # 14002b4e7
    vpmaddwd	ymm7, ymm13, ymm14 # 14002b4ec
    vpsrlw	ymm13, ymm11, 0x4 # 14002b4f1
    vpand	ymm13, ymm13, ymm8 # 14002b4f7
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002b4fc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b502
    vpaddd	ymm4, ymm15, ymm4 # 14002b507
    vpbroadcastd	ymm14, dword ptr [r10 + 0x4] # 14002b50b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b511
    vpaddd	ymm5, ymm15, ymm5 # 14002b516
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002b51a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b520
    vpaddd	ymm6, ymm15, ymm6 # 14002b525
    vpbroadcastd	ymm14, dword ptr [r11 + 0x4] # 14002b529
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b52f
    vpaddd	ymm7, ymm15, ymm7 # 14002b534
    vpsrlw	ymm13, ymm11, 0x8 # 14002b538
    vpand	ymm13, ymm13, ymm8 # 14002b53e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002b543
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b549
    vpaddd	ymm4, ymm15, ymm4 # 14002b54e
    vpbroadcastd	ymm14, dword ptr [r10 + 0x8] # 14002b552
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b558
    vpaddd	ymm5, ymm15, ymm5 # 14002b55d
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002b561
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b567
    vpaddd	ymm6, ymm15, ymm6 # 14002b56c
    vpbroadcastd	ymm14, dword ptr [r11 + 0x8] # 14002b570
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b576
    vpaddd	ymm7, ymm15, ymm7 # 14002b57b
    vpsrlw	ymm13, ymm11, 0xc # 14002b57f
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002b585
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b58b
    vpaddd	ymm4, ymm15, ymm4 # 14002b590
    vpbroadcastd	ymm14, dword ptr [r10 + 0xc] # 14002b594
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b59a
    vpaddd	ymm5, ymm15, ymm5 # 14002b59f
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002b5a3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b5a9
    vpaddd	ymm6, ymm15, ymm6 # 14002b5ae
    vpbroadcastd	ymm14, dword ptr [r11 + 0xc] # 14002b5b2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b5b8
    vpaddd	ymm7, ymm15, ymm7 # 14002b5bd
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002b5c1
    vpand	ymm13, ymm12, ymm8 # 14002b5c6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002b5cb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b5d1
    vpaddd	ymm4, ymm15, ymm4 # 14002b5d6
    vpbroadcastd	ymm14, dword ptr [r10 + 0x10] # 14002b5da
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b5e0
    vpaddd	ymm5, ymm15, ymm5 # 14002b5e5
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002b5e9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b5ef
    vpaddd	ymm6, ymm15, ymm6 # 14002b5f4
    vpbroadcastd	ymm14, dword ptr [r11 + 0x10] # 14002b5f8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b5fe
    vpaddd	ymm7, ymm15, ymm7 # 14002b603
    vpsrlw	ymm13, ymm12, 0x4 # 14002b607
    vpand	ymm13, ymm13, ymm8 # 14002b60d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002b612
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b618
    vpaddd	ymm4, ymm15, ymm4 # 14002b61d
    vpbroadcastd	ymm14, dword ptr [r10 + 0x14] # 14002b621
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b627
    vpaddd	ymm5, ymm15, ymm5 # 14002b62c
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002b630
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b636
    vpaddd	ymm6, ymm15, ymm6 # 14002b63b
    vpbroadcastd	ymm14, dword ptr [r11 + 0x14] # 14002b63f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b645
    vpaddd	ymm7, ymm15, ymm7 # 14002b64a
    vpsrlw	ymm13, ymm12, 0x8 # 14002b64e
    vpand	ymm13, ymm13, ymm8 # 14002b654
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002b659
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b65f
    vpaddd	ymm4, ymm15, ymm4 # 14002b664
    vpbroadcastd	ymm14, dword ptr [r10 + 0x18] # 14002b668
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b66e
    vpaddd	ymm5, ymm15, ymm5 # 14002b673
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002b677
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b67d
    vpaddd	ymm6, ymm15, ymm6 # 14002b682
    vpbroadcastd	ymm14, dword ptr [r11 + 0x18] # 14002b686
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b68c
    vpaddd	ymm7, ymm15, ymm7 # 14002b691
    vpsrlw	ymm13, ymm12, 0xc # 14002b695
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002b69b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b6a1
    vpaddd	ymm4, ymm15, ymm4 # 14002b6a6
    vpbroadcastd	ymm14, dword ptr [r10 + 0x1c] # 14002b6aa
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b6b0
    vpaddd	ymm5, ymm15, ymm5 # 14002b6b5
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002b6b9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b6bf
    vpaddd	ymm6, ymm15, ymm6 # 14002b6c4
    vpbroadcastd	ymm14, dword ptr [r11 + 0x1c] # 14002b6c8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b6ce
    vpaddd	ymm7, ymm15, ymm7 # 14002b6d3
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002b6d7
    vpand	ymm13, ymm11, ymm8 # 14002b6dc
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002b6e1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b6e7
    vpaddd	ymm4, ymm15, ymm4 # 14002b6ec
    vpbroadcastd	ymm14, dword ptr [r10 + 0x20] # 14002b6f0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b6f6
    vpaddd	ymm5, ymm15, ymm5 # 14002b6fb
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002b6ff
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b705
    vpaddd	ymm6, ymm15, ymm6 # 14002b70a
    vpbroadcastd	ymm14, dword ptr [r11 + 0x20] # 14002b70e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b714
    vpaddd	ymm7, ymm15, ymm7 # 14002b719
    vpsrlw	ymm13, ymm11, 0x4 # 14002b71d
    vpand	ymm13, ymm13, ymm8 # 14002b723
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002b728
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b72e
    vpaddd	ymm4, ymm15, ymm4 # 14002b733
    vpbroadcastd	ymm14, dword ptr [r10 + 0x24] # 14002b737
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b73d
    vpaddd	ymm5, ymm15, ymm5 # 14002b742
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002b746
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b74c
    vpaddd	ymm6, ymm15, ymm6 # 14002b751
    vpbroadcastd	ymm14, dword ptr [r11 + 0x24] # 14002b755
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b75b
    vpaddd	ymm7, ymm15, ymm7 # 14002b760
    vpsrlw	ymm13, ymm11, 0x8 # 14002b764
    vpand	ymm13, ymm13, ymm8 # 14002b76a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002b76f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b775
    vpaddd	ymm4, ymm15, ymm4 # 14002b77a
    vpbroadcastd	ymm14, dword ptr [r10 + 0x28] # 14002b77e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b784
    vpaddd	ymm5, ymm15, ymm5 # 14002b789
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002b78d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b793
    vpaddd	ymm6, ymm15, ymm6 # 14002b798
    vpbroadcastd	ymm14, dword ptr [r11 + 0x28] # 14002b79c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b7a2
    vpaddd	ymm7, ymm15, ymm7 # 14002b7a7
    vpsrlw	ymm13, ymm11, 0xc # 14002b7ab
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002b7b1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b7b7
    vpaddd	ymm4, ymm15, ymm4 # 14002b7bc
    vpbroadcastd	ymm14, dword ptr [r10 + 0x2c] # 14002b7c0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b7c6
    vpaddd	ymm5, ymm15, ymm5 # 14002b7cb
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002b7cf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b7d5
    vpaddd	ymm6, ymm15, ymm6 # 14002b7da
    vpbroadcastd	ymm14, dword ptr [r11 + 0x2c] # 14002b7de
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b7e4
    vpaddd	ymm7, ymm15, ymm7 # 14002b7e9
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002b7ed
    vpand	ymm13, ymm12, ymm8 # 14002b7f2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002b7f7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b7fd
    vpaddd	ymm4, ymm15, ymm4 # 14002b802
    vpbroadcastd	ymm14, dword ptr [r10 + 0x30] # 14002b806
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b80c
    vpaddd	ymm5, ymm15, ymm5 # 14002b811
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002b815
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b81b
    vpaddd	ymm6, ymm15, ymm6 # 14002b820
    vpbroadcastd	ymm14, dword ptr [r11 + 0x30] # 14002b824
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b82a
    vpaddd	ymm7, ymm15, ymm7 # 14002b82f
    vpsrlw	ymm13, ymm12, 0x4 # 14002b833
    vpand	ymm13, ymm13, ymm8 # 14002b839
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002b83e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b844
    vpaddd	ymm4, ymm15, ymm4 # 14002b849
    vpbroadcastd	ymm14, dword ptr [r10 + 0x34] # 14002b84d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b853
    vpaddd	ymm5, ymm15, ymm5 # 14002b858
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002b85c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b862
    vpaddd	ymm6, ymm15, ymm6 # 14002b867
    vpbroadcastd	ymm14, dword ptr [r11 + 0x34] # 14002b86b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b871
    vpaddd	ymm7, ymm15, ymm7 # 14002b876
    vpsrlw	ymm13, ymm12, 0x8 # 14002b87a
    vpand	ymm13, ymm13, ymm8 # 14002b880
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002b885
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b88b
    vpaddd	ymm4, ymm15, ymm4 # 14002b890
    vpbroadcastd	ymm14, dword ptr [r10 + 0x38] # 14002b894
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b89a
    vpaddd	ymm5, ymm15, ymm5 # 14002b89f
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002b8a3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b8a9
    vpaddd	ymm6, ymm15, ymm6 # 14002b8ae
    vpbroadcastd	ymm14, dword ptr [r11 + 0x38] # 14002b8b2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b8b8
    vpaddd	ymm7, ymm15, ymm7 # 14002b8bd
    vpsrlw	ymm13, ymm12, 0xc # 14002b8c1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002b8c7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b8cd
    vpaddd	ymm4, ymm15, ymm4 # 14002b8d2
    vpbroadcastd	ymm14, dword ptr [r10 + 0x3c] # 14002b8d6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b8dc
    vpaddd	ymm5, ymm15, ymm5 # 14002b8e1
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002b8e5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b8eb
    vpaddd	ymm6, ymm15, ymm6 # 14002b8f0
    vpbroadcastd	ymm14, dword ptr [r11 + 0x3c] # 14002b8f4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002b8fa
    vpaddd	ymm7, ymm15, ymm7 # 14002b8ff
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002b903
    mov	esi, dword ptr [rdx + 0x40] # 14002b90b
    neg	esi # 14002b90e
    vmovd	xmm14, esi # 14002b910
    vpbroadcastd	ymm14, xmm14 # 14002b914
    vpaddd	ymm4, ymm14, ymm4 # 14002b919
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002b91d
    vcvtdq2ps	ymm4, ymm4 # 14002b923
    vmulps	ymm4, ymm14, ymm4 # 14002b927
    vmulps	ymm4, ymm11, ymm4 # 14002b92b
    vaddps	ymm0, ymm0, ymm4 # 14002b92f
    add	rdx, 0x48 # 14002b933
    mov	esi, dword ptr [r10 + 0x40] # 14002b937
    neg	esi # 14002b93b
    vmovd	xmm14, esi # 14002b93d
    vpbroadcastd	ymm14, xmm14 # 14002b941
    vpaddd	ymm5, ymm14, ymm5 # 14002b946
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 14002b94a
    vcvtdq2ps	ymm5, ymm5 # 14002b950
    vmulps	ymm5, ymm14, ymm5 # 14002b954
    vmulps	ymm5, ymm11, ymm5 # 14002b958
    vaddps	ymm1, ymm1, ymm5 # 14002b95c
    add	r10, 0x48 # 14002b960
    mov	esi, dword ptr [rax + 0x40] # 14002b964
    neg	esi # 14002b967
    vmovd	xmm14, esi # 14002b969
    vpbroadcastd	ymm14, xmm14 # 14002b96d
    vpaddd	ymm6, ymm14, ymm6 # 14002b972
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002b976
    vcvtdq2ps	ymm6, ymm6 # 14002b97c
    vmulps	ymm6, ymm14, ymm6 # 14002b980
    vmulps	ymm6, ymm11, ymm6 # 14002b984
    vaddps	ymm2, ymm2, ymm6 # 14002b988
    add	rax, 0x48 # 14002b98c
    mov	esi, dword ptr [r11 + 0x40] # 14002b990
    neg	esi # 14002b994
    vmovd	xmm14, esi # 14002b996
    vpbroadcastd	ymm14, xmm14 # 14002b99a
    vpaddd	ymm7, ymm14, ymm7 # 14002b99f
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 14002b9a3
    vcvtdq2ps	ymm7, ymm7 # 14002b9a9
    vmulps	ymm7, ymm14, ymm7 # 14002b9ad
    vmulps	ymm7, ymm11, ymm7 # 14002b9b1
    vaddps	ymm3, ymm3, ymm7 # 14002b9b5
    add	r11, 0x48 # 14002b9b9
    add	rcx, 0xa0 # 14002b9bd
    dec	r8 # 14002b9c4
    jne .Lgpr4 # 14002b9c7
# LLVM-MCA-END gpr4
# LLVM-MCA-BEGIN direct1
.Ldirect1:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002d8c0
    vpand	ymm13, ymm11, ymm8 # 14002d8c4
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002d8c9
    vpmaddwd	ymm1, ymm13, ymm14 # 14002d8ce
    vpsrlw	ymm13, ymm11, 0x4 # 14002d8d3
    vpand	ymm13, ymm13, ymm8 # 14002d8d9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002d8de
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d8e4
    vpaddd	ymm1, ymm15, ymm1 # 14002d8e9
    vpsrlw	ymm13, ymm11, 0x8 # 14002d8ed
    vpand	ymm13, ymm13, ymm8 # 14002d8f3
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002d8f8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d8fe
    vpaddd	ymm1, ymm15, ymm1 # 14002d903
    vpsrlw	ymm13, ymm11, 0xc # 14002d907
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002d90d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d913
    vpaddd	ymm1, ymm15, ymm1 # 14002d918
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002d91c
    vpand	ymm13, ymm12, ymm8 # 14002d921
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002d926
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d92c
    vpaddd	ymm1, ymm15, ymm1 # 14002d931
    vpsrlw	ymm13, ymm12, 0x4 # 14002d935
    vpand	ymm13, ymm13, ymm8 # 14002d93b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002d940
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d946
    vpaddd	ymm1, ymm15, ymm1 # 14002d94b
    vpsrlw	ymm13, ymm12, 0x8 # 14002d94f
    vpand	ymm13, ymm13, ymm8 # 14002d955
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002d95a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d960
    vpaddd	ymm1, ymm15, ymm1 # 14002d965
    vpsrlw	ymm13, ymm12, 0xc # 14002d969
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002d96f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d975
    vpaddd	ymm1, ymm15, ymm1 # 14002d97a
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002d97e
    vpand	ymm13, ymm11, ymm8 # 14002d983
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002d988
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d98e
    vpaddd	ymm1, ymm15, ymm1 # 14002d993
    vpsrlw	ymm13, ymm11, 0x4 # 14002d997
    vpand	ymm13, ymm13, ymm8 # 14002d99d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002d9a2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d9a8
    vpaddd	ymm1, ymm15, ymm1 # 14002d9ad
    vpsrlw	ymm13, ymm11, 0x8 # 14002d9b1
    vpand	ymm13, ymm13, ymm8 # 14002d9b7
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002d9bc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d9c2
    vpaddd	ymm1, ymm15, ymm1 # 14002d9c7
    vpsrlw	ymm13, ymm11, 0xc # 14002d9cb
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002d9d1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d9d7
    vpaddd	ymm1, ymm15, ymm1 # 14002d9dc
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002d9e0
    vpand	ymm13, ymm12, ymm8 # 14002d9e5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002d9ea
    vpmaddwd	ymm15, ymm13, ymm14 # 14002d9f0
    vpaddd	ymm1, ymm15, ymm1 # 14002d9f5
    vpsrlw	ymm13, ymm12, 0x4 # 14002d9f9
    vpand	ymm13, ymm13, ymm8 # 14002d9ff
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002da04
    vpmaddwd	ymm15, ymm13, ymm14 # 14002da0a
    vpaddd	ymm1, ymm15, ymm1 # 14002da0f
    vpsrlw	ymm13, ymm12, 0x8 # 14002da13
    vpand	ymm13, ymm13, ymm8 # 14002da19
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002da1e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002da24
    vpaddd	ymm1, ymm15, ymm1 # 14002da29
    vpsrlw	ymm13, ymm12, 0xc # 14002da2d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002da33
    vpmaddwd	ymm15, ymm13, ymm14 # 14002da39
    vpaddd	ymm1, ymm15, ymm1 # 14002da3e
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002da42
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002da4a
    vpsubd	ymm1, ymm1, ymm14 # 14002da50
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002da55
    vcvtdq2ps	ymm1, ymm1 # 14002da5b
    vmulps	ymm1, ymm14, ymm1 # 14002da5f
    vmulps	ymm1, ymm11, ymm1 # 14002da63
    vaddps	ymm0, ymm0, ymm1 # 14002da67
    add	rdx, 0x48 # 14002da6b
    add	rcx, 0xa0 # 14002da6f
    dec	r8 # 14002da76
    jne .Ldirect1 # 14002da79
# LLVM-MCA-END direct1
# LLVM-MCA-BEGIN direct2
.Ldirect2:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002db60
    vpand	ymm13, ymm11, ymm8 # 14002db64
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002db69
    vpmaddwd	ymm2, ymm13, ymm14 # 14002db6e
    vpbroadcastd	ymm14, dword ptr [rax] # 14002db73
    vpmaddwd	ymm3, ymm13, ymm14 # 14002db78
    vpsrlw	ymm13, ymm11, 0x4 # 14002db7d
    vpand	ymm13, ymm13, ymm8 # 14002db83
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002db88
    vpmaddwd	ymm15, ymm13, ymm14 # 14002db8e
    vpaddd	ymm2, ymm15, ymm2 # 14002db93
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002db97
    vpmaddwd	ymm15, ymm13, ymm14 # 14002db9d
    vpaddd	ymm3, ymm15, ymm3 # 14002dba2
    vpsrlw	ymm13, ymm11, 0x8 # 14002dba6
    vpand	ymm13, ymm13, ymm8 # 14002dbac
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002dbb1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dbb7
    vpaddd	ymm2, ymm15, ymm2 # 14002dbbc
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002dbc0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dbc6
    vpaddd	ymm3, ymm15, ymm3 # 14002dbcb
    vpsrlw	ymm13, ymm11, 0xc # 14002dbcf
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002dbd5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dbdb
    vpaddd	ymm2, ymm15, ymm2 # 14002dbe0
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002dbe4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dbea
    vpaddd	ymm3, ymm15, ymm3 # 14002dbef
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002dbf3
    vpand	ymm13, ymm12, ymm8 # 14002dbf8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002dbfd
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc03
    vpaddd	ymm2, ymm15, ymm2 # 14002dc08
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002dc0c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc12
    vpaddd	ymm3, ymm15, ymm3 # 14002dc17
    vpsrlw	ymm13, ymm12, 0x4 # 14002dc1b
    vpand	ymm13, ymm13, ymm8 # 14002dc21
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002dc26
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc2c
    vpaddd	ymm2, ymm15, ymm2 # 14002dc31
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002dc35
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc3b
    vpaddd	ymm3, ymm15, ymm3 # 14002dc40
    vpsrlw	ymm13, ymm12, 0x8 # 14002dc44
    vpand	ymm13, ymm13, ymm8 # 14002dc4a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002dc4f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc55
    vpaddd	ymm2, ymm15, ymm2 # 14002dc5a
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002dc5e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc64
    vpaddd	ymm3, ymm15, ymm3 # 14002dc69
    vpsrlw	ymm13, ymm12, 0xc # 14002dc6d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002dc73
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc79
    vpaddd	ymm2, ymm15, ymm2 # 14002dc7e
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002dc82
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dc88
    vpaddd	ymm3, ymm15, ymm3 # 14002dc8d
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002dc91
    vpand	ymm13, ymm11, ymm8 # 14002dc96
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002dc9b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dca1
    vpaddd	ymm2, ymm15, ymm2 # 14002dca6
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002dcaa
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dcb0
    vpaddd	ymm3, ymm15, ymm3 # 14002dcb5
    vpsrlw	ymm13, ymm11, 0x4 # 14002dcb9
    vpand	ymm13, ymm13, ymm8 # 14002dcbf
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002dcc4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dcca
    vpaddd	ymm2, ymm15, ymm2 # 14002dccf
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002dcd3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dcd9
    vpaddd	ymm3, ymm15, ymm3 # 14002dcde
    vpsrlw	ymm13, ymm11, 0x8 # 14002dce2
    vpand	ymm13, ymm13, ymm8 # 14002dce8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002dced
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dcf3
    vpaddd	ymm2, ymm15, ymm2 # 14002dcf8
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002dcfc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dd02
    vpaddd	ymm3, ymm15, ymm3 # 14002dd07
    vpsrlw	ymm13, ymm11, 0xc # 14002dd0b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002dd11
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dd17
    vpaddd	ymm2, ymm15, ymm2 # 14002dd1c
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002dd20
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dd26
    vpaddd	ymm3, ymm15, ymm3 # 14002dd2b
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002dd2f
    vpand	ymm13, ymm12, ymm8 # 14002dd34
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002dd39
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dd3f
    vpaddd	ymm2, ymm15, ymm2 # 14002dd44
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002dd48
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dd4e
    vpaddd	ymm3, ymm15, ymm3 # 14002dd53
    vpsrlw	ymm13, ymm12, 0x4 # 14002dd57
    vpand	ymm13, ymm13, ymm8 # 14002dd5d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002dd62
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dd68
    vpaddd	ymm2, ymm15, ymm2 # 14002dd6d
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002dd71
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dd77
    vpaddd	ymm3, ymm15, ymm3 # 14002dd7c
    vpsrlw	ymm13, ymm12, 0x8 # 14002dd80
    vpand	ymm13, ymm13, ymm8 # 14002dd86
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002dd8b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dd91
    vpaddd	ymm2, ymm15, ymm2 # 14002dd96
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002dd9a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dda0
    vpaddd	ymm3, ymm15, ymm3 # 14002dda5
    vpsrlw	ymm13, ymm12, 0xc # 14002dda9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002ddaf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ddb5
    vpaddd	ymm2, ymm15, ymm2 # 14002ddba
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002ddbe
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ddc4
    vpaddd	ymm3, ymm15, ymm3 # 14002ddc9
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002ddcd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002ddd5
    vpsubd	ymm2, ymm2, ymm14 # 14002dddb
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002dde0
    vcvtdq2ps	ymm2, ymm2 # 14002dde6
    vmulps	ymm2, ymm14, ymm2 # 14002ddea
    vmulps	ymm2, ymm11, ymm2 # 14002ddee
    vaddps	ymm0, ymm0, ymm2 # 14002ddf2
    add	rdx, 0x48 # 14002ddf6
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002ddfa
    vpsubd	ymm3, ymm3, ymm14 # 14002de00
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002de05
    vcvtdq2ps	ymm3, ymm3 # 14002de0b
    vmulps	ymm3, ymm14, ymm3 # 14002de0f
    vmulps	ymm3, ymm11, ymm3 # 14002de13
    vaddps	ymm1, ymm1, ymm3 # 14002de17
    add	rax, 0x48 # 14002de1b
    add	rcx, 0xa0 # 14002de1f
    dec	r8 # 14002de26
    jne .Ldirect2 # 14002de29
# LLVM-MCA-END direct2
# LLVM-MCA-BEGIN direct4
.Ldirect4:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002df20
    vpand	ymm13, ymm11, ymm8 # 14002df24
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002df29
    vpmaddwd	ymm4, ymm13, ymm14 # 14002df2e
    vpbroadcastd	ymm14, dword ptr [r10] # 14002df33
    vpmaddwd	ymm5, ymm13, ymm14 # 14002df38
    vpbroadcastd	ymm14, dword ptr [rax] # 14002df3d
    vpmaddwd	ymm6, ymm13, ymm14 # 14002df42
    vpbroadcastd	ymm14, dword ptr [r11] # 14002df47
    vpmaddwd	ymm7, ymm13, ymm14 # 14002df4c
    vpsrlw	ymm13, ymm11, 0x4 # 14002df51
    vpand	ymm13, ymm13, ymm8 # 14002df57
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002df5c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df62
    vpaddd	ymm4, ymm15, ymm4 # 14002df67
    vpbroadcastd	ymm14, dword ptr [r10 + 0x4] # 14002df6b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df71
    vpaddd	ymm5, ymm15, ymm5 # 14002df76
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002df7a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df80
    vpaddd	ymm6, ymm15, ymm6 # 14002df85
    vpbroadcastd	ymm14, dword ptr [r11 + 0x4] # 14002df89
    vpmaddwd	ymm15, ymm13, ymm14 # 14002df8f
    vpaddd	ymm7, ymm15, ymm7 # 14002df94
    vpsrlw	ymm13, ymm11, 0x8 # 14002df98
    vpand	ymm13, ymm13, ymm8 # 14002df9e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002dfa3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dfa9
    vpaddd	ymm4, ymm15, ymm4 # 14002dfae
    vpbroadcastd	ymm14, dword ptr [r10 + 0x8] # 14002dfb2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dfb8
    vpaddd	ymm5, ymm15, ymm5 # 14002dfbd
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002dfc1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dfc7
    vpaddd	ymm6, ymm15, ymm6 # 14002dfcc
    vpbroadcastd	ymm14, dword ptr [r11 + 0x8] # 14002dfd0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dfd6
    vpaddd	ymm7, ymm15, ymm7 # 14002dfdb
    vpsrlw	ymm13, ymm11, 0xc # 14002dfdf
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002dfe5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dfeb
    vpaddd	ymm4, ymm15, ymm4 # 14002dff0
    vpbroadcastd	ymm14, dword ptr [r10 + 0xc] # 14002dff4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002dffa
    vpaddd	ymm5, ymm15, ymm5 # 14002dfff
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002e003
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e009
    vpaddd	ymm6, ymm15, ymm6 # 14002e00e
    vpbroadcastd	ymm14, dword ptr [r11 + 0xc] # 14002e012
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e018
    vpaddd	ymm7, ymm15, ymm7 # 14002e01d
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002e021
    vpand	ymm13, ymm12, ymm8 # 14002e026
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002e02b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e031
    vpaddd	ymm4, ymm15, ymm4 # 14002e036
    vpbroadcastd	ymm14, dword ptr [r10 + 0x10] # 14002e03a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e040
    vpaddd	ymm5, ymm15, ymm5 # 14002e045
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002e049
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e04f
    vpaddd	ymm6, ymm15, ymm6 # 14002e054
    vpbroadcastd	ymm14, dword ptr [r11 + 0x10] # 14002e058
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e05e
    vpaddd	ymm7, ymm15, ymm7 # 14002e063
    vpsrlw	ymm13, ymm12, 0x4 # 14002e067
    vpand	ymm13, ymm13, ymm8 # 14002e06d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002e072
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e078
    vpaddd	ymm4, ymm15, ymm4 # 14002e07d
    vpbroadcastd	ymm14, dword ptr [r10 + 0x14] # 14002e081
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e087
    vpaddd	ymm5, ymm15, ymm5 # 14002e08c
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002e090
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e096
    vpaddd	ymm6, ymm15, ymm6 # 14002e09b
    vpbroadcastd	ymm14, dword ptr [r11 + 0x14] # 14002e09f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e0a5
    vpaddd	ymm7, ymm15, ymm7 # 14002e0aa
    vpsrlw	ymm13, ymm12, 0x8 # 14002e0ae
    vpand	ymm13, ymm13, ymm8 # 14002e0b4
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002e0b9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e0bf
    vpaddd	ymm4, ymm15, ymm4 # 14002e0c4
    vpbroadcastd	ymm14, dword ptr [r10 + 0x18] # 14002e0c8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e0ce
    vpaddd	ymm5, ymm15, ymm5 # 14002e0d3
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002e0d7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e0dd
    vpaddd	ymm6, ymm15, ymm6 # 14002e0e2
    vpbroadcastd	ymm14, dword ptr [r11 + 0x18] # 14002e0e6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e0ec
    vpaddd	ymm7, ymm15, ymm7 # 14002e0f1
    vpsrlw	ymm13, ymm12, 0xc # 14002e0f5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002e0fb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e101
    vpaddd	ymm4, ymm15, ymm4 # 14002e106
    vpbroadcastd	ymm14, dword ptr [r10 + 0x1c] # 14002e10a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e110
    vpaddd	ymm5, ymm15, ymm5 # 14002e115
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002e119
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e11f
    vpaddd	ymm6, ymm15, ymm6 # 14002e124
    vpbroadcastd	ymm14, dword ptr [r11 + 0x1c] # 14002e128
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e12e
    vpaddd	ymm7, ymm15, ymm7 # 14002e133
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002e137
    vpand	ymm13, ymm11, ymm8 # 14002e13c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002e141
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e147
    vpaddd	ymm4, ymm15, ymm4 # 14002e14c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x20] # 14002e150
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e156
    vpaddd	ymm5, ymm15, ymm5 # 14002e15b
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002e15f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e165
    vpaddd	ymm6, ymm15, ymm6 # 14002e16a
    vpbroadcastd	ymm14, dword ptr [r11 + 0x20] # 14002e16e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e174
    vpaddd	ymm7, ymm15, ymm7 # 14002e179
    vpsrlw	ymm13, ymm11, 0x4 # 14002e17d
    vpand	ymm13, ymm13, ymm8 # 14002e183
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002e188
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e18e
    vpaddd	ymm4, ymm15, ymm4 # 14002e193
    vpbroadcastd	ymm14, dword ptr [r10 + 0x24] # 14002e197
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e19d
    vpaddd	ymm5, ymm15, ymm5 # 14002e1a2
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002e1a6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e1ac
    vpaddd	ymm6, ymm15, ymm6 # 14002e1b1
    vpbroadcastd	ymm14, dword ptr [r11 + 0x24] # 14002e1b5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e1bb
    vpaddd	ymm7, ymm15, ymm7 # 14002e1c0
    vpsrlw	ymm13, ymm11, 0x8 # 14002e1c4
    vpand	ymm13, ymm13, ymm8 # 14002e1ca
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002e1cf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e1d5
    vpaddd	ymm4, ymm15, ymm4 # 14002e1da
    vpbroadcastd	ymm14, dword ptr [r10 + 0x28] # 14002e1de
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e1e4
    vpaddd	ymm5, ymm15, ymm5 # 14002e1e9
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002e1ed
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e1f3
    vpaddd	ymm6, ymm15, ymm6 # 14002e1f8
    vpbroadcastd	ymm14, dword ptr [r11 + 0x28] # 14002e1fc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e202
    vpaddd	ymm7, ymm15, ymm7 # 14002e207
    vpsrlw	ymm13, ymm11, 0xc # 14002e20b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002e211
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e217
    vpaddd	ymm4, ymm15, ymm4 # 14002e21c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x2c] # 14002e220
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e226
    vpaddd	ymm5, ymm15, ymm5 # 14002e22b
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002e22f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e235
    vpaddd	ymm6, ymm15, ymm6 # 14002e23a
    vpbroadcastd	ymm14, dword ptr [r11 + 0x2c] # 14002e23e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e244
    vpaddd	ymm7, ymm15, ymm7 # 14002e249
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002e24d
    vpand	ymm13, ymm12, ymm8 # 14002e252
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002e257
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e25d
    vpaddd	ymm4, ymm15, ymm4 # 14002e262
    vpbroadcastd	ymm14, dword ptr [r10 + 0x30] # 14002e266
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e26c
    vpaddd	ymm5, ymm15, ymm5 # 14002e271
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002e275
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e27b
    vpaddd	ymm6, ymm15, ymm6 # 14002e280
    vpbroadcastd	ymm14, dword ptr [r11 + 0x30] # 14002e284
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e28a
    vpaddd	ymm7, ymm15, ymm7 # 14002e28f
    vpsrlw	ymm13, ymm12, 0x4 # 14002e293
    vpand	ymm13, ymm13, ymm8 # 14002e299
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002e29e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2a4
    vpaddd	ymm4, ymm15, ymm4 # 14002e2a9
    vpbroadcastd	ymm14, dword ptr [r10 + 0x34] # 14002e2ad
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2b3
    vpaddd	ymm5, ymm15, ymm5 # 14002e2b8
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002e2bc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2c2
    vpaddd	ymm6, ymm15, ymm6 # 14002e2c7
    vpbroadcastd	ymm14, dword ptr [r11 + 0x34] # 14002e2cb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2d1
    vpaddd	ymm7, ymm15, ymm7 # 14002e2d6
    vpsrlw	ymm13, ymm12, 0x8 # 14002e2da
    vpand	ymm13, ymm13, ymm8 # 14002e2e0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002e2e5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2eb
    vpaddd	ymm4, ymm15, ymm4 # 14002e2f0
    vpbroadcastd	ymm14, dword ptr [r10 + 0x38] # 14002e2f4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e2fa
    vpaddd	ymm5, ymm15, ymm5 # 14002e2ff
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002e303
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e309
    vpaddd	ymm6, ymm15, ymm6 # 14002e30e
    vpbroadcastd	ymm14, dword ptr [r11 + 0x38] # 14002e312
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e318
    vpaddd	ymm7, ymm15, ymm7 # 14002e31d
    vpsrlw	ymm13, ymm12, 0xc # 14002e321
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002e327
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e32d
    vpaddd	ymm4, ymm15, ymm4 # 14002e332
    vpbroadcastd	ymm14, dword ptr [r10 + 0x3c] # 14002e336
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e33c
    vpaddd	ymm5, ymm15, ymm5 # 14002e341
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002e345
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e34b
    vpaddd	ymm6, ymm15, ymm6 # 14002e350
    vpbroadcastd	ymm14, dword ptr [r11 + 0x3c] # 14002e354
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e35a
    vpaddd	ymm7, ymm15, ymm7 # 14002e35f
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002e363
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002e36b
    vpsubd	ymm4, ymm4, ymm14 # 14002e371
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002e376
    vcvtdq2ps	ymm4, ymm4 # 14002e37c
    vmulps	ymm4, ymm14, ymm4 # 14002e380
    vmulps	ymm4, ymm11, ymm4 # 14002e384
    vaddps	ymm0, ymm0, ymm4 # 14002e388
    add	rdx, 0x48 # 14002e38c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x40] # 14002e390
    vpsubd	ymm5, ymm5, ymm14 # 14002e396
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 14002e39b
    vcvtdq2ps	ymm5, ymm5 # 14002e3a1
    vmulps	ymm5, ymm14, ymm5 # 14002e3a5
    vmulps	ymm5, ymm11, ymm5 # 14002e3a9
    vaddps	ymm1, ymm1, ymm5 # 14002e3ad
    add	r10, 0x48 # 14002e3b1
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002e3b5
    vpsubd	ymm6, ymm6, ymm14 # 14002e3bb
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002e3c0
    vcvtdq2ps	ymm6, ymm6 # 14002e3c6
    vmulps	ymm6, ymm14, ymm6 # 14002e3ca
    vmulps	ymm6, ymm11, ymm6 # 14002e3ce
    vaddps	ymm2, ymm2, ymm6 # 14002e3d2
    add	rax, 0x48 # 14002e3d6
    vpbroadcastd	ymm14, dword ptr [r11 + 0x40] # 14002e3da
    vpsubd	ymm7, ymm7, ymm14 # 14002e3e0
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 14002e3e5
    vcvtdq2ps	ymm7, ymm7 # 14002e3eb
    vmulps	ymm7, ymm14, ymm7 # 14002e3ef
    vmulps	ymm7, ymm11, ymm7 # 14002e3f3
    vaddps	ymm3, ymm3, ymm7 # 14002e3f7
    add	r11, 0x48 # 14002e3fb
    add	rcx, 0xa0 # 14002e3ff
    dec	r8 # 14002e406
    jne .Ldirect4 # 14002e409
# LLVM-MCA-END direct4
# LLVM-MCA-BEGIN pipe1
.Lpipe1:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002c0c0
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002c0c4
    vpand	ymm13, ymm11, ymm8 # 14002c0c9
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002c0ce
    vpmaddwd	ymm1, ymm13, ymm14 # 14002c0d3
    vpsrlw	ymm13, ymm11, 0x4 # 14002c0d8
    vpand	ymm13, ymm13, ymm8 # 14002c0de
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002c0e3
    vpmaddwd	ymm2, ymm13, ymm14 # 14002c0e9
    vpsrlw	ymm13, ymm11, 0x8 # 14002c0ee
    vpand	ymm13, ymm13, ymm8 # 14002c0f4
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002c0f9
    vpmaddwd	ymm3, ymm13, ymm14 # 14002c0ff
    vpsrlw	ymm13, ymm11, 0xc # 14002c104
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002c10a
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002c10f
    vpmaddwd	ymm4, ymm13, ymm14 # 14002c115
    vpand	ymm13, ymm12, ymm8 # 14002c11a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002c11f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c125
    vpsrlw	ymm13, ymm12, 0x4 # 14002c12a
    vpand	ymm13, ymm13, ymm8 # 14002c130
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002c135
    vpaddd	ymm1, ymm15, ymm1 # 14002c13b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c13f
    vpsrlw	ymm13, ymm12, 0x8 # 14002c144
    vpand	ymm13, ymm13, ymm8 # 14002c14a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002c14f
    vpaddd	ymm2, ymm15, ymm2 # 14002c155
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c159
    vpsrlw	ymm13, ymm12, 0xc # 14002c15e
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002c164
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002c169
    vpaddd	ymm3, ymm15, ymm3 # 14002c16f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c173
    vpand	ymm13, ymm11, ymm8 # 14002c178
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002c17d
    vpaddd	ymm4, ymm15, ymm4 # 14002c183
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c187
    vpsrlw	ymm13, ymm11, 0x4 # 14002c18c
    vpand	ymm13, ymm13, ymm8 # 14002c192
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002c197
    vpaddd	ymm1, ymm15, ymm1 # 14002c19d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c1a1
    vpsrlw	ymm13, ymm11, 0x8 # 14002c1a6
    vpand	ymm13, ymm13, ymm8 # 14002c1ac
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002c1b1
    vpaddd	ymm2, ymm15, ymm2 # 14002c1b7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c1bb
    vpsrlw	ymm13, ymm11, 0xc # 14002c1c0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002c1c6
    vpaddd	ymm3, ymm15, ymm3 # 14002c1cc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c1d0
    vpand	ymm13, ymm12, ymm8 # 14002c1d5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002c1da
    vpaddd	ymm4, ymm15, ymm4 # 14002c1e0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c1e4
    vpsrlw	ymm13, ymm12, 0x4 # 14002c1e9
    vpand	ymm13, ymm13, ymm8 # 14002c1ef
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002c1f4
    vpaddd	ymm1, ymm15, ymm1 # 14002c1fa
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c1fe
    vpsrlw	ymm13, ymm12, 0x8 # 14002c203
    vpand	ymm13, ymm13, ymm8 # 14002c209
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002c20e
    vpaddd	ymm2, ymm15, ymm2 # 14002c214
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c218
    vpsrlw	ymm13, ymm12, 0xc # 14002c21d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002c223
    vpaddd	ymm3, ymm15, ymm3 # 14002c229
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c22d
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002c232
    vpaddd	ymm4, ymm15, ymm4 # 14002c23a
    vpaddd	ymm1, ymm1, ymm2 # 14002c23e
    vpaddd	ymm1, ymm1, ymm3 # 14002c242
    vpaddd	ymm1, ymm1, ymm4 # 14002c246
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002c24a
    vpsubd	ymm1, ymm1, ymm14 # 14002c250
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002c255
    vcvtdq2ps	ymm1, ymm1 # 14002c25b
    vmulps	ymm1, ymm14, ymm1 # 14002c25f
    vmulps	ymm1, ymm11, ymm1 # 14002c263
    vaddps	ymm0, ymm0, ymm1 # 14002c267
    add	rdx, 0x48 # 14002c26b
    add	rcx, 0xa0 # 14002c26f
    dec	r8 # 14002c276
    jne .Lpipe1 # 14002c279
# LLVM-MCA-END pipe1
# LLVM-MCA-BEGIN pipe2
.Lpipe2:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002c360
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002c364
    vpand	ymm13, ymm11, ymm8 # 14002c369
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002c36e
    vpmaddwd	ymm2, ymm13, ymm14 # 14002c373
    vpbroadcastd	ymm14, dword ptr [rax] # 14002c378
    vpmaddwd	ymm4, ymm13, ymm14 # 14002c37d
    vpsrlw	ymm13, ymm11, 0x4 # 14002c382
    vpand	ymm13, ymm13, ymm8 # 14002c388
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002c38d
    vpmaddwd	ymm3, ymm13, ymm14 # 14002c393
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002c398
    vpmaddwd	ymm5, ymm13, ymm14 # 14002c39e
    vpsrlw	ymm13, ymm11, 0x8 # 14002c3a3
    vpand	ymm13, ymm13, ymm8 # 14002c3a9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002c3ae
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c3b4
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002c3b9
    vpaddd	ymm2, ymm15, ymm2 # 14002c3bf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c3c3
    vpsrlw	ymm13, ymm11, 0xc # 14002c3c8
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002c3ce
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002c3d3
    vpaddd	ymm4, ymm15, ymm4 # 14002c3d9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c3dd
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002c3e2
    vpaddd	ymm3, ymm15, ymm3 # 14002c3e8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c3ec
    vpand	ymm13, ymm12, ymm8 # 14002c3f1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002c3f6
    vpaddd	ymm5, ymm15, ymm5 # 14002c3fc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c400
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002c405
    vpaddd	ymm2, ymm15, ymm2 # 14002c40b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c40f
    vpsrlw	ymm13, ymm12, 0x4 # 14002c414
    vpand	ymm13, ymm13, ymm8 # 14002c41a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002c41f
    vpaddd	ymm4, ymm15, ymm4 # 14002c425
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c429
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002c42e
    vpaddd	ymm3, ymm15, ymm3 # 14002c434
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c438
    vpsrlw	ymm13, ymm12, 0x8 # 14002c43d
    vpand	ymm13, ymm13, ymm8 # 14002c443
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002c448
    vpaddd	ymm5, ymm15, ymm5 # 14002c44e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c452
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002c457
    vpaddd	ymm2, ymm15, ymm2 # 14002c45d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c461
    vpsrlw	ymm13, ymm12, 0xc # 14002c466
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002c46c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002c471
    vpaddd	ymm4, ymm15, ymm4 # 14002c477
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c47b
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002c480
    vpaddd	ymm3, ymm15, ymm3 # 14002c486
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c48a
    vpand	ymm13, ymm11, ymm8 # 14002c48f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002c494
    vpaddd	ymm5, ymm15, ymm5 # 14002c49a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c49e
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002c4a3
    vpaddd	ymm2, ymm15, ymm2 # 14002c4a9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c4ad
    vpsrlw	ymm13, ymm11, 0x4 # 14002c4b2
    vpand	ymm13, ymm13, ymm8 # 14002c4b8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002c4bd
    vpaddd	ymm4, ymm15, ymm4 # 14002c4c3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c4c7
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002c4cc
    vpaddd	ymm3, ymm15, ymm3 # 14002c4d2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c4d6
    vpsrlw	ymm13, ymm11, 0x8 # 14002c4db
    vpand	ymm13, ymm13, ymm8 # 14002c4e1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002c4e6
    vpaddd	ymm5, ymm15, ymm5 # 14002c4ec
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c4f0
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002c4f5
    vpaddd	ymm2, ymm15, ymm2 # 14002c4fb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c4ff
    vpsrlw	ymm13, ymm11, 0xc # 14002c504
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002c50a
    vpaddd	ymm4, ymm15, ymm4 # 14002c510
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c514
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002c519
    vpaddd	ymm3, ymm15, ymm3 # 14002c51f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c523
    vpand	ymm13, ymm12, ymm8 # 14002c528
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002c52d
    vpaddd	ymm5, ymm15, ymm5 # 14002c533
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c537
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002c53c
    vpaddd	ymm2, ymm15, ymm2 # 14002c542
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c546
    vpsrlw	ymm13, ymm12, 0x4 # 14002c54b
    vpand	ymm13, ymm13, ymm8 # 14002c551
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002c556
    vpaddd	ymm4, ymm15, ymm4 # 14002c55c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c560
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002c565
    vpaddd	ymm3, ymm15, ymm3 # 14002c56b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c56f
    vpsrlw	ymm13, ymm12, 0x8 # 14002c574
    vpand	ymm13, ymm13, ymm8 # 14002c57a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002c57f
    vpaddd	ymm5, ymm15, ymm5 # 14002c585
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c589
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002c58e
    vpaddd	ymm2, ymm15, ymm2 # 14002c594
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c598
    vpsrlw	ymm13, ymm12, 0xc # 14002c59d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002c5a3
    vpaddd	ymm4, ymm15, ymm4 # 14002c5a9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c5ad
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002c5b2
    vpaddd	ymm3, ymm15, ymm3 # 14002c5b8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c5bc
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002c5c1
    vpaddd	ymm5, ymm15, ymm5 # 14002c5c9
    vpaddd	ymm2, ymm2, ymm3 # 14002c5cd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002c5d1
    vpsubd	ymm2, ymm2, ymm14 # 14002c5d7
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002c5dc
    vcvtdq2ps	ymm2, ymm2 # 14002c5e2
    vmulps	ymm2, ymm14, ymm2 # 14002c5e6
    vmulps	ymm2, ymm11, ymm2 # 14002c5ea
    vaddps	ymm0, ymm0, ymm2 # 14002c5ee
    add	rdx, 0x48 # 14002c5f2
    vpaddd	ymm4, ymm4, ymm5 # 14002c5f6
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002c5fa
    vpsubd	ymm4, ymm4, ymm14 # 14002c600
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002c605
    vcvtdq2ps	ymm4, ymm4 # 14002c60b
    vmulps	ymm4, ymm14, ymm4 # 14002c60f
    vmulps	ymm4, ymm11, ymm4 # 14002c613
    vaddps	ymm1, ymm1, ymm4 # 14002c617
    add	rax, 0x48 # 14002c61b
    add	rcx, 0xa0 # 14002c61f
    dec	r8 # 14002c626
    jne .Lpipe2 # 14002c629
# LLVM-MCA-END pipe2
# LLVM-MCA-BEGIN pipe4
.Lpipe4:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002c720
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002c724
    vpand	ymm13, ymm11, ymm8 # 14002c729
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002c72e
    vpmaddwd	ymm4, ymm13, ymm14 # 14002c733
    vpbroadcastd	ymm14, dword ptr [r10] # 14002c738
    vpmaddwd	ymm5, ymm13, ymm14 # 14002c73d
    vpbroadcastd	ymm14, dword ptr [rax] # 14002c742
    vpmaddwd	ymm6, ymm13, ymm14 # 14002c747
    vpbroadcastd	ymm14, dword ptr [r11] # 14002c74c
    vpmaddwd	ymm7, ymm13, ymm14 # 14002c751
    vpsrlw	ymm13, ymm11, 0x4 # 14002c756
    vpand	ymm13, ymm13, ymm8 # 14002c75c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002c761
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c767
    vpbroadcastd	ymm14, dword ptr [r10 + 0x4] # 14002c76c
    vpaddd	ymm4, ymm15, ymm4 # 14002c772
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c776
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002c77b
    vpaddd	ymm5, ymm15, ymm5 # 14002c781
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c785
    vpbroadcastd	ymm14, dword ptr [r11 + 0x4] # 14002c78a
    vpaddd	ymm6, ymm15, ymm6 # 14002c790
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c794
    vpsrlw	ymm13, ymm11, 0x8 # 14002c799
    vpand	ymm13, ymm13, ymm8 # 14002c79f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002c7a4
    vpaddd	ymm7, ymm15, ymm7 # 14002c7aa
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c7ae
    vpbroadcastd	ymm14, dword ptr [r10 + 0x8] # 14002c7b3
    vpaddd	ymm4, ymm15, ymm4 # 14002c7b9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c7bd
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002c7c2
    vpaddd	ymm5, ymm15, ymm5 # 14002c7c8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c7cc
    vpbroadcastd	ymm14, dword ptr [r11 + 0x8] # 14002c7d1
    vpaddd	ymm6, ymm15, ymm6 # 14002c7d7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c7db
    vpsrlw	ymm13, ymm11, 0xc # 14002c7e0
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002c7e6
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002c7eb
    vpaddd	ymm7, ymm15, ymm7 # 14002c7f1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c7f5
    vpbroadcastd	ymm14, dword ptr [r10 + 0xc] # 14002c7fa
    vpaddd	ymm4, ymm15, ymm4 # 14002c800
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c804
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002c809
    vpaddd	ymm5, ymm15, ymm5 # 14002c80f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c813
    vpbroadcastd	ymm14, dword ptr [r11 + 0xc] # 14002c818
    vpaddd	ymm6, ymm15, ymm6 # 14002c81e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c822
    vpand	ymm13, ymm12, ymm8 # 14002c827
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002c82c
    vpaddd	ymm7, ymm15, ymm7 # 14002c832
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c836
    vpbroadcastd	ymm14, dword ptr [r10 + 0x10] # 14002c83b
    vpaddd	ymm4, ymm15, ymm4 # 14002c841
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c845
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002c84a
    vpaddd	ymm5, ymm15, ymm5 # 14002c850
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c854
    vpbroadcastd	ymm14, dword ptr [r11 + 0x10] # 14002c859
    vpaddd	ymm6, ymm15, ymm6 # 14002c85f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c863
    vpsrlw	ymm13, ymm12, 0x4 # 14002c868
    vpand	ymm13, ymm13, ymm8 # 14002c86e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002c873
    vpaddd	ymm7, ymm15, ymm7 # 14002c879
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c87d
    vpbroadcastd	ymm14, dword ptr [r10 + 0x14] # 14002c882
    vpaddd	ymm4, ymm15, ymm4 # 14002c888
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c88c
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002c891
    vpaddd	ymm5, ymm15, ymm5 # 14002c897
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c89b
    vpbroadcastd	ymm14, dword ptr [r11 + 0x14] # 14002c8a0
    vpaddd	ymm6, ymm15, ymm6 # 14002c8a6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c8aa
    vpsrlw	ymm13, ymm12, 0x8 # 14002c8af
    vpand	ymm13, ymm13, ymm8 # 14002c8b5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002c8ba
    vpaddd	ymm7, ymm15, ymm7 # 14002c8c0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c8c4
    vpbroadcastd	ymm14, dword ptr [r10 + 0x18] # 14002c8c9
    vpaddd	ymm4, ymm15, ymm4 # 14002c8cf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c8d3
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002c8d8
    vpaddd	ymm5, ymm15, ymm5 # 14002c8de
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c8e2
    vpbroadcastd	ymm14, dword ptr [r11 + 0x18] # 14002c8e7
    vpaddd	ymm6, ymm15, ymm6 # 14002c8ed
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c8f1
    vpsrlw	ymm13, ymm12, 0xc # 14002c8f6
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002c8fc
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002c901
    vpaddd	ymm7, ymm15, ymm7 # 14002c907
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c90b
    vpbroadcastd	ymm14, dword ptr [r10 + 0x1c] # 14002c910
    vpaddd	ymm4, ymm15, ymm4 # 14002c916
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c91a
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002c91f
    vpaddd	ymm5, ymm15, ymm5 # 14002c925
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c929
    vpbroadcastd	ymm14, dword ptr [r11 + 0x1c] # 14002c92e
    vpaddd	ymm6, ymm15, ymm6 # 14002c934
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c938
    vpand	ymm13, ymm11, ymm8 # 14002c93d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002c942
    vpaddd	ymm7, ymm15, ymm7 # 14002c948
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c94c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x20] # 14002c951
    vpaddd	ymm4, ymm15, ymm4 # 14002c957
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c95b
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002c960
    vpaddd	ymm5, ymm15, ymm5 # 14002c966
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c96a
    vpbroadcastd	ymm14, dword ptr [r11 + 0x20] # 14002c96f
    vpaddd	ymm6, ymm15, ymm6 # 14002c975
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c979
    vpsrlw	ymm13, ymm11, 0x4 # 14002c97e
    vpand	ymm13, ymm13, ymm8 # 14002c984
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002c989
    vpaddd	ymm7, ymm15, ymm7 # 14002c98f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c993
    vpbroadcastd	ymm14, dword ptr [r10 + 0x24] # 14002c998
    vpaddd	ymm4, ymm15, ymm4 # 14002c99e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c9a2
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002c9a7
    vpaddd	ymm5, ymm15, ymm5 # 14002c9ad
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c9b1
    vpbroadcastd	ymm14, dword ptr [r11 + 0x24] # 14002c9b6
    vpaddd	ymm6, ymm15, ymm6 # 14002c9bc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c9c0
    vpsrlw	ymm13, ymm11, 0x8 # 14002c9c5
    vpand	ymm13, ymm13, ymm8 # 14002c9cb
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002c9d0
    vpaddd	ymm7, ymm15, ymm7 # 14002c9d6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c9da
    vpbroadcastd	ymm14, dword ptr [r10 + 0x28] # 14002c9df
    vpaddd	ymm4, ymm15, ymm4 # 14002c9e5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c9e9
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002c9ee
    vpaddd	ymm5, ymm15, ymm5 # 14002c9f4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002c9f8
    vpbroadcastd	ymm14, dword ptr [r11 + 0x28] # 14002c9fd
    vpaddd	ymm6, ymm15, ymm6 # 14002ca03
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca07
    vpsrlw	ymm13, ymm11, 0xc # 14002ca0c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002ca12
    vpaddd	ymm7, ymm15, ymm7 # 14002ca18
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca1c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x2c] # 14002ca21
    vpaddd	ymm4, ymm15, ymm4 # 14002ca27
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca2b
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002ca30
    vpaddd	ymm5, ymm15, ymm5 # 14002ca36
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca3a
    vpbroadcastd	ymm14, dword ptr [r11 + 0x2c] # 14002ca3f
    vpaddd	ymm6, ymm15, ymm6 # 14002ca45
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca49
    vpand	ymm13, ymm12, ymm8 # 14002ca4e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002ca53
    vpaddd	ymm7, ymm15, ymm7 # 14002ca59
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca5d
    vpbroadcastd	ymm14, dword ptr [r10 + 0x30] # 14002ca62
    vpaddd	ymm4, ymm15, ymm4 # 14002ca68
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca6c
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002ca71
    vpaddd	ymm5, ymm15, ymm5 # 14002ca77
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca7b
    vpbroadcastd	ymm14, dword ptr [r11 + 0x30] # 14002ca80
    vpaddd	ymm6, ymm15, ymm6 # 14002ca86
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ca8a
    vpsrlw	ymm13, ymm12, 0x4 # 14002ca8f
    vpand	ymm13, ymm13, ymm8 # 14002ca95
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002ca9a
    vpaddd	ymm7, ymm15, ymm7 # 14002caa0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002caa4
    vpbroadcastd	ymm14, dword ptr [r10 + 0x34] # 14002caa9
    vpaddd	ymm4, ymm15, ymm4 # 14002caaf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cab3
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002cab8
    vpaddd	ymm5, ymm15, ymm5 # 14002cabe
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cac2
    vpbroadcastd	ymm14, dword ptr [r11 + 0x34] # 14002cac7
    vpaddd	ymm6, ymm15, ymm6 # 14002cacd
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cad1
    vpsrlw	ymm13, ymm12, 0x8 # 14002cad6
    vpand	ymm13, ymm13, ymm8 # 14002cadc
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002cae1
    vpaddd	ymm7, ymm15, ymm7 # 14002cae7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002caeb
    vpbroadcastd	ymm14, dword ptr [r10 + 0x38] # 14002caf0
    vpaddd	ymm4, ymm15, ymm4 # 14002caf6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cafa
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002caff
    vpaddd	ymm5, ymm15, ymm5 # 14002cb05
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cb09
    vpbroadcastd	ymm14, dword ptr [r11 + 0x38] # 14002cb0e
    vpaddd	ymm6, ymm15, ymm6 # 14002cb14
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cb18
    vpsrlw	ymm13, ymm12, 0xc # 14002cb1d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002cb23
    vpaddd	ymm7, ymm15, ymm7 # 14002cb29
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cb2d
    vpbroadcastd	ymm14, dword ptr [r10 + 0x3c] # 14002cb32
    vpaddd	ymm4, ymm15, ymm4 # 14002cb38
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cb3c
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002cb41
    vpaddd	ymm5, ymm15, ymm5 # 14002cb47
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cb4b
    vpbroadcastd	ymm14, dword ptr [r11 + 0x3c] # 14002cb50
    vpaddd	ymm6, ymm15, ymm6 # 14002cb56
    vpmaddwd	ymm15, ymm13, ymm14 # 14002cb5a
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002cb5f
    vpaddd	ymm7, ymm15, ymm7 # 14002cb67
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002cb6b
    vpsubd	ymm4, ymm4, ymm14 # 14002cb71
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002cb76
    vcvtdq2ps	ymm4, ymm4 # 14002cb7c
    vmulps	ymm4, ymm14, ymm4 # 14002cb80
    vmulps	ymm4, ymm11, ymm4 # 14002cb84
    vaddps	ymm0, ymm0, ymm4 # 14002cb88
    add	rdx, 0x48 # 14002cb8c
    vpbroadcastd	ymm14, dword ptr [r10 + 0x40] # 14002cb90
    vpsubd	ymm5, ymm5, ymm14 # 14002cb96
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 14002cb9b
    vcvtdq2ps	ymm5, ymm5 # 14002cba1
    vmulps	ymm5, ymm14, ymm5 # 14002cba5
    vmulps	ymm5, ymm11, ymm5 # 14002cba9
    vaddps	ymm1, ymm1, ymm5 # 14002cbad
    add	r10, 0x48 # 14002cbb1
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002cbb5
    vpsubd	ymm6, ymm6, ymm14 # 14002cbbb
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002cbc0
    vcvtdq2ps	ymm6, ymm6 # 14002cbc6
    vmulps	ymm6, ymm14, ymm6 # 14002cbca
    vmulps	ymm6, ymm11, ymm6 # 14002cbce
    vaddps	ymm2, ymm2, ymm6 # 14002cbd2
    add	rax, 0x48 # 14002cbd6
    vpbroadcastd	ymm14, dword ptr [r11 + 0x40] # 14002cbda
    vpsubd	ymm7, ymm7, ymm14 # 14002cbe0
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 14002cbe5
    vcvtdq2ps	ymm7, ymm7 # 14002cbeb
    vmulps	ymm7, ymm14, ymm7 # 14002cbef
    vmulps	ymm7, ymm11, ymm7 # 14002cbf3
    vaddps	ymm3, ymm3, ymm7 # 14002cbf7
    add	r11, 0x48 # 14002cbfb
    add	rcx, 0xa0 # 14002cbff
    dec	r8 # 14002cc06
    jne .Lpipe4 # 14002cc09
# LLVM-MCA-END pipe4
# LLVM-MCA-BEGIN shuffle1
.Lshuffle1:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002e500
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002e504
    vpand	ymm13, ymm11, ymm8 # 14002e509
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002e50e
    vpmaddwd	ymm1, ymm13, ymm14 # 14002e513
    vpsrlw	ymm13, ymm11, 0x4 # 14002e518
    vpand	ymm13, ymm13, ymm8 # 14002e51e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002e523
    vpmaddwd	ymm2, ymm13, ymm14 # 14002e529
    vpshufb	ymm13, ymm11, ymm9 # 14002e52e
    vpand	ymm13, ymm13, ymm8 # 14002e533
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002e538
    vpmaddwd	ymm3, ymm13, ymm14 # 14002e53e
    vpsrlw	ymm13, ymm11, 0xc # 14002e543
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002e549
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002e54e
    vpmaddwd	ymm4, ymm13, ymm14 # 14002e554
    vpand	ymm13, ymm12, ymm8 # 14002e559
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002e55e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e564
    vpsrlw	ymm13, ymm12, 0x4 # 14002e569
    vpand	ymm13, ymm13, ymm8 # 14002e56f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002e574
    vpaddd	ymm1, ymm15, ymm1 # 14002e57a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e57e
    vpshufb	ymm13, ymm12, ymm9 # 14002e583
    vpand	ymm13, ymm13, ymm8 # 14002e588
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002e58d
    vpaddd	ymm2, ymm15, ymm2 # 14002e593
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e597
    vpsrlw	ymm13, ymm12, 0xc # 14002e59c
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002e5a2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002e5a7
    vpaddd	ymm3, ymm15, ymm3 # 14002e5ad
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e5b1
    vpand	ymm13, ymm11, ymm8 # 14002e5b6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002e5bb
    vpaddd	ymm4, ymm15, ymm4 # 14002e5c1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e5c5
    vpsrlw	ymm13, ymm11, 0x4 # 14002e5ca
    vpand	ymm13, ymm13, ymm8 # 14002e5d0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002e5d5
    vpaddd	ymm1, ymm15, ymm1 # 14002e5db
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e5df
    vpshufb	ymm13, ymm11, ymm9 # 14002e5e4
    vpand	ymm13, ymm13, ymm8 # 14002e5e9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002e5ee
    vpaddd	ymm2, ymm15, ymm2 # 14002e5f4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e5f8
    vpsrlw	ymm13, ymm11, 0xc # 14002e5fd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002e603
    vpaddd	ymm3, ymm15, ymm3 # 14002e609
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e60d
    vpand	ymm13, ymm12, ymm8 # 14002e612
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002e617
    vpaddd	ymm4, ymm15, ymm4 # 14002e61d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e621
    vpsrlw	ymm13, ymm12, 0x4 # 14002e626
    vpand	ymm13, ymm13, ymm8 # 14002e62c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002e631
    vpaddd	ymm1, ymm15, ymm1 # 14002e637
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e63b
    vpshufb	ymm13, ymm12, ymm9 # 14002e640
    vpand	ymm13, ymm13, ymm8 # 14002e645
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002e64a
    vpaddd	ymm2, ymm15, ymm2 # 14002e650
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e654
    vpsrlw	ymm13, ymm12, 0xc # 14002e659
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002e65f
    vpaddd	ymm3, ymm15, ymm3 # 14002e665
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e669
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002e66e
    vpaddd	ymm4, ymm15, ymm4 # 14002e676
    vpaddd	ymm1, ymm1, ymm2 # 14002e67a
    vpaddd	ymm1, ymm1, ymm3 # 14002e67e
    vpaddd	ymm1, ymm1, ymm4 # 14002e682
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002e686
    vpsubd	ymm1, ymm1, ymm14 # 14002e68c
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002e691
    vcvtdq2ps	ymm1, ymm1 # 14002e697
    vmulps	ymm1, ymm14, ymm1 # 14002e69b
    vmulps	ymm1, ymm11, ymm1 # 14002e69f
    vaddps	ymm0, ymm0, ymm1 # 14002e6a3
    add	rdx, 0x48 # 14002e6a7
    add	rcx, 0xa0 # 14002e6ab
    dec	r8 # 14002e6b2
    jne .Lshuffle1 # 14002e6b5
# LLVM-MCA-END shuffle1
# LLVM-MCA-BEGIN shuffle2
.Lshuffle2:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002e7a0
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002e7a4
    vpand	ymm13, ymm11, ymm8 # 14002e7a9
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002e7ae
    vpmaddwd	ymm2, ymm13, ymm14 # 14002e7b3
    vpbroadcastd	ymm14, dword ptr [rax] # 14002e7b8
    vpmaddwd	ymm4, ymm13, ymm14 # 14002e7bd
    vpsrlw	ymm13, ymm11, 0x4 # 14002e7c2
    vpand	ymm13, ymm13, ymm8 # 14002e7c8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002e7cd
    vpmaddwd	ymm3, ymm13, ymm14 # 14002e7d3
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002e7d8
    vpmaddwd	ymm5, ymm13, ymm14 # 14002e7de
    vpshufb	ymm13, ymm11, ymm9 # 14002e7e3
    vpand	ymm13, ymm13, ymm8 # 14002e7e8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002e7ed
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e7f3
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002e7f8
    vpaddd	ymm2, ymm15, ymm2 # 14002e7fe
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e802
    vpsrlw	ymm13, ymm11, 0xc # 14002e807
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002e80d
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002e812
    vpaddd	ymm4, ymm15, ymm4 # 14002e818
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e81c
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002e821
    vpaddd	ymm3, ymm15, ymm3 # 14002e827
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e82b
    vpand	ymm13, ymm12, ymm8 # 14002e830
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002e835
    vpaddd	ymm5, ymm15, ymm5 # 14002e83b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e83f
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002e844
    vpaddd	ymm2, ymm15, ymm2 # 14002e84a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e84e
    vpsrlw	ymm13, ymm12, 0x4 # 14002e853
    vpand	ymm13, ymm13, ymm8 # 14002e859
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002e85e
    vpaddd	ymm4, ymm15, ymm4 # 14002e864
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e868
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002e86d
    vpaddd	ymm3, ymm15, ymm3 # 14002e873
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e877
    vpshufb	ymm13, ymm12, ymm9 # 14002e87c
    vpand	ymm13, ymm13, ymm8 # 14002e881
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002e886
    vpaddd	ymm5, ymm15, ymm5 # 14002e88c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e890
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002e895
    vpaddd	ymm2, ymm15, ymm2 # 14002e89b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e89f
    vpsrlw	ymm13, ymm12, 0xc # 14002e8a4
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002e8aa
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002e8af
    vpaddd	ymm4, ymm15, ymm4 # 14002e8b5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e8b9
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002e8be
    vpaddd	ymm3, ymm15, ymm3 # 14002e8c4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e8c8
    vpand	ymm13, ymm11, ymm8 # 14002e8cd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002e8d2
    vpaddd	ymm5, ymm15, ymm5 # 14002e8d8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e8dc
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002e8e1
    vpaddd	ymm2, ymm15, ymm2 # 14002e8e7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e8eb
    vpsrlw	ymm13, ymm11, 0x4 # 14002e8f0
    vpand	ymm13, ymm13, ymm8 # 14002e8f6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002e8fb
    vpaddd	ymm4, ymm15, ymm4 # 14002e901
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e905
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002e90a
    vpaddd	ymm3, ymm15, ymm3 # 14002e910
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e914
    vpshufb	ymm13, ymm11, ymm9 # 14002e919
    vpand	ymm13, ymm13, ymm8 # 14002e91e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002e923
    vpaddd	ymm5, ymm15, ymm5 # 14002e929
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e92d
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002e932
    vpaddd	ymm2, ymm15, ymm2 # 14002e938
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e93c
    vpsrlw	ymm13, ymm11, 0xc # 14002e941
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002e947
    vpaddd	ymm4, ymm15, ymm4 # 14002e94d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e951
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002e956
    vpaddd	ymm3, ymm15, ymm3 # 14002e95c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e960
    vpand	ymm13, ymm12, ymm8 # 14002e965
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002e96a
    vpaddd	ymm5, ymm15, ymm5 # 14002e970
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e974
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002e979
    vpaddd	ymm2, ymm15, ymm2 # 14002e97f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e983
    vpsrlw	ymm13, ymm12, 0x4 # 14002e988
    vpand	ymm13, ymm13, ymm8 # 14002e98e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002e993
    vpaddd	ymm4, ymm15, ymm4 # 14002e999
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e99d
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002e9a2
    vpaddd	ymm3, ymm15, ymm3 # 14002e9a8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e9ac
    vpshufb	ymm13, ymm12, ymm9 # 14002e9b1
    vpand	ymm13, ymm13, ymm8 # 14002e9b6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002e9bb
    vpaddd	ymm5, ymm15, ymm5 # 14002e9c1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e9c5
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002e9ca
    vpaddd	ymm2, ymm15, ymm2 # 14002e9d0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e9d4
    vpsrlw	ymm13, ymm12, 0xc # 14002e9d9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002e9df
    vpaddd	ymm4, ymm15, ymm4 # 14002e9e5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e9e9
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002e9ee
    vpaddd	ymm3, ymm15, ymm3 # 14002e9f4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002e9f8
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002e9fd
    vpaddd	ymm5, ymm15, ymm5 # 14002ea05
    vpaddd	ymm2, ymm2, ymm3 # 14002ea09
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002ea0d
    vpsubd	ymm2, ymm2, ymm14 # 14002ea13
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002ea18
    vcvtdq2ps	ymm2, ymm2 # 14002ea1e
    vmulps	ymm2, ymm14, ymm2 # 14002ea22
    vmulps	ymm2, ymm11, ymm2 # 14002ea26
    vaddps	ymm0, ymm0, ymm2 # 14002ea2a
    add	rdx, 0x48 # 14002ea2e
    vpaddd	ymm4, ymm4, ymm5 # 14002ea32
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002ea36
    vpsubd	ymm4, ymm4, ymm14 # 14002ea3c
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002ea41
    vcvtdq2ps	ymm4, ymm4 # 14002ea47
    vmulps	ymm4, ymm14, ymm4 # 14002ea4b
    vmulps	ymm4, ymm11, ymm4 # 14002ea4f
    vaddps	ymm1, ymm1, ymm4 # 14002ea53
    add	rax, 0x48 # 14002ea57
    add	rcx, 0xa0 # 14002ea5b
    dec	r8 # 14002ea62
    jne .Lshuffle2 # 14002ea65
# LLVM-MCA-END shuffle2
# LLVM-MCA-BEGIN shuffle4
.Lshuffle4:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002eb60
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002eb64
    vpand	ymm13, ymm11, ymm8 # 14002eb69
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002eb6e
    vpmaddwd	ymm4, ymm13, ymm14 # 14002eb73
    vpbroadcastd	ymm14, dword ptr [r10] # 14002eb78
    vpmaddwd	ymm5, ymm13, ymm14 # 14002eb7d
    vpbroadcastd	ymm14, dword ptr [rax] # 14002eb82
    vpmaddwd	ymm6, ymm13, ymm14 # 14002eb87
    vpbroadcastd	ymm14, dword ptr [r11] # 14002eb8c
    vpmaddwd	ymm7, ymm13, ymm14 # 14002eb91
    vpsrlw	ymm13, ymm11, 0x4 # 14002eb96
    vpand	ymm13, ymm13, ymm8 # 14002eb9c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002eba1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002eba7
    vpbroadcastd	ymm14, dword ptr [r10 + 0x4] # 14002ebac
    vpaddd	ymm4, ymm15, ymm4 # 14002ebb2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ebb6
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002ebbb
    vpaddd	ymm5, ymm15, ymm5 # 14002ebc1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ebc5
    vpbroadcastd	ymm14, dword ptr [r11 + 0x4] # 14002ebca
    vpaddd	ymm6, ymm15, ymm6 # 14002ebd0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ebd4
    vpshufb	ymm13, ymm11, ymm9 # 14002ebd9
    vpand	ymm13, ymm13, ymm8 # 14002ebde
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002ebe3
    vpaddd	ymm7, ymm15, ymm7 # 14002ebe9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ebed
    vpbroadcastd	ymm14, dword ptr [r10 + 0x8] # 14002ebf2
    vpaddd	ymm4, ymm15, ymm4 # 14002ebf8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ebfc
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002ec01
    vpaddd	ymm5, ymm15, ymm5 # 14002ec07
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ec0b
    vpbroadcastd	ymm14, dword ptr [r11 + 0x8] # 14002ec10
    vpaddd	ymm6, ymm15, ymm6 # 14002ec16
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ec1a
    vpsrlw	ymm13, ymm11, 0xc # 14002ec1f
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002ec25
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002ec2a
    vpaddd	ymm7, ymm15, ymm7 # 14002ec30
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ec34
    vpbroadcastd	ymm14, dword ptr [r10 + 0xc] # 14002ec39
    vpaddd	ymm4, ymm15, ymm4 # 14002ec3f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ec43
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002ec48
    vpaddd	ymm5, ymm15, ymm5 # 14002ec4e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ec52
    vpbroadcastd	ymm14, dword ptr [r11 + 0xc] # 14002ec57
    vpaddd	ymm6, ymm15, ymm6 # 14002ec5d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ec61
    vpand	ymm13, ymm12, ymm8 # 14002ec66
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002ec6b
    vpaddd	ymm7, ymm15, ymm7 # 14002ec71
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ec75
    vpbroadcastd	ymm14, dword ptr [r10 + 0x10] # 14002ec7a
    vpaddd	ymm4, ymm15, ymm4 # 14002ec80
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ec84
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002ec89
    vpaddd	ymm5, ymm15, ymm5 # 14002ec8f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ec93
    vpbroadcastd	ymm14, dword ptr [r11 + 0x10] # 14002ec98
    vpaddd	ymm6, ymm15, ymm6 # 14002ec9e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002eca2
    vpsrlw	ymm13, ymm12, 0x4 # 14002eca7
    vpand	ymm13, ymm13, ymm8 # 14002ecad
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002ecb2
    vpaddd	ymm7, ymm15, ymm7 # 14002ecb8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ecbc
    vpbroadcastd	ymm14, dword ptr [r10 + 0x14] # 14002ecc1
    vpaddd	ymm4, ymm15, ymm4 # 14002ecc7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002eccb
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002ecd0
    vpaddd	ymm5, ymm15, ymm5 # 14002ecd6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ecda
    vpbroadcastd	ymm14, dword ptr [r11 + 0x14] # 14002ecdf
    vpaddd	ymm6, ymm15, ymm6 # 14002ece5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ece9
    vpshufb	ymm13, ymm12, ymm9 # 14002ecee
    vpand	ymm13, ymm13, ymm8 # 14002ecf3
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002ecf8
    vpaddd	ymm7, ymm15, ymm7 # 14002ecfe
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ed02
    vpbroadcastd	ymm14, dword ptr [r10 + 0x18] # 14002ed07
    vpaddd	ymm4, ymm15, ymm4 # 14002ed0d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ed11
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002ed16
    vpaddd	ymm5, ymm15, ymm5 # 14002ed1c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ed20
    vpbroadcastd	ymm14, dword ptr [r11 + 0x18] # 14002ed25
    vpaddd	ymm6, ymm15, ymm6 # 14002ed2b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ed2f
    vpsrlw	ymm13, ymm12, 0xc # 14002ed34
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002ed3a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002ed3f
    vpaddd	ymm7, ymm15, ymm7 # 14002ed45
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ed49
    vpbroadcastd	ymm14, dword ptr [r10 + 0x1c] # 14002ed4e
    vpaddd	ymm4, ymm15, ymm4 # 14002ed54
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ed58
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002ed5d
    vpaddd	ymm5, ymm15, ymm5 # 14002ed63
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ed67
    vpbroadcastd	ymm14, dword ptr [r11 + 0x1c] # 14002ed6c
    vpaddd	ymm6, ymm15, ymm6 # 14002ed72
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ed76
    vpand	ymm13, ymm11, ymm8 # 14002ed7b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002ed80
    vpaddd	ymm7, ymm15, ymm7 # 14002ed86
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ed8a
    vpbroadcastd	ymm14, dword ptr [r10 + 0x20] # 14002ed8f
    vpaddd	ymm4, ymm15, ymm4 # 14002ed95
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ed99
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002ed9e
    vpaddd	ymm5, ymm15, ymm5 # 14002eda4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002eda8
    vpbroadcastd	ymm14, dword ptr [r11 + 0x20] # 14002edad
    vpaddd	ymm6, ymm15, ymm6 # 14002edb3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002edb7
    vpsrlw	ymm13, ymm11, 0x4 # 14002edbc
    vpand	ymm13, ymm13, ymm8 # 14002edc2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002edc7
    vpaddd	ymm7, ymm15, ymm7 # 14002edcd
    vpmaddwd	ymm15, ymm13, ymm14 # 14002edd1
    vpbroadcastd	ymm14, dword ptr [r10 + 0x24] # 14002edd6
    vpaddd	ymm4, ymm15, ymm4 # 14002eddc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ede0
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002ede5
    vpaddd	ymm5, ymm15, ymm5 # 14002edeb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002edef
    vpbroadcastd	ymm14, dword ptr [r11 + 0x24] # 14002edf4
    vpaddd	ymm6, ymm15, ymm6 # 14002edfa
    vpmaddwd	ymm15, ymm13, ymm14 # 14002edfe
    vpshufb	ymm13, ymm11, ymm9 # 14002ee03
    vpand	ymm13, ymm13, ymm8 # 14002ee08
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002ee0d
    vpaddd	ymm7, ymm15, ymm7 # 14002ee13
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ee17
    vpbroadcastd	ymm14, dword ptr [r10 + 0x28] # 14002ee1c
    vpaddd	ymm4, ymm15, ymm4 # 14002ee22
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ee26
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002ee2b
    vpaddd	ymm5, ymm15, ymm5 # 14002ee31
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ee35
    vpbroadcastd	ymm14, dword ptr [r11 + 0x28] # 14002ee3a
    vpaddd	ymm6, ymm15, ymm6 # 14002ee40
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ee44
    vpsrlw	ymm13, ymm11, 0xc # 14002ee49
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002ee4f
    vpaddd	ymm7, ymm15, ymm7 # 14002ee55
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ee59
    vpbroadcastd	ymm14, dword ptr [r10 + 0x2c] # 14002ee5e
    vpaddd	ymm4, ymm15, ymm4 # 14002ee64
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ee68
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002ee6d
    vpaddd	ymm5, ymm15, ymm5 # 14002ee73
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ee77
    vpbroadcastd	ymm14, dword ptr [r11 + 0x2c] # 14002ee7c
    vpaddd	ymm6, ymm15, ymm6 # 14002ee82
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ee86
    vpand	ymm13, ymm12, ymm8 # 14002ee8b
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002ee90
    vpaddd	ymm7, ymm15, ymm7 # 14002ee96
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ee9a
    vpbroadcastd	ymm14, dword ptr [r10 + 0x30] # 14002ee9f
    vpaddd	ymm4, ymm15, ymm4 # 14002eea5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002eea9
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002eeae
    vpaddd	ymm5, ymm15, ymm5 # 14002eeb4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002eeb8
    vpbroadcastd	ymm14, dword ptr [r11 + 0x30] # 14002eebd
    vpaddd	ymm6, ymm15, ymm6 # 14002eec3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002eec7
    vpsrlw	ymm13, ymm12, 0x4 # 14002eecc
    vpand	ymm13, ymm13, ymm8 # 14002eed2
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002eed7
    vpaddd	ymm7, ymm15, ymm7 # 14002eedd
    vpmaddwd	ymm15, ymm13, ymm14 # 14002eee1
    vpbroadcastd	ymm14, dword ptr [r10 + 0x34] # 14002eee6
    vpaddd	ymm4, ymm15, ymm4 # 14002eeec
    vpmaddwd	ymm15, ymm13, ymm14 # 14002eef0
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002eef5
    vpaddd	ymm5, ymm15, ymm5 # 14002eefb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002eeff
    vpbroadcastd	ymm14, dword ptr [r11 + 0x34] # 14002ef04
    vpaddd	ymm6, ymm15, ymm6 # 14002ef0a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ef0e
    vpshufb	ymm13, ymm12, ymm9 # 14002ef13
    vpand	ymm13, ymm13, ymm8 # 14002ef18
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002ef1d
    vpaddd	ymm7, ymm15, ymm7 # 14002ef23
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ef27
    vpbroadcastd	ymm14, dword ptr [r10 + 0x38] # 14002ef2c
    vpaddd	ymm4, ymm15, ymm4 # 14002ef32
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ef36
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002ef3b
    vpaddd	ymm5, ymm15, ymm5 # 14002ef41
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ef45
    vpbroadcastd	ymm14, dword ptr [r11 + 0x38] # 14002ef4a
    vpaddd	ymm6, ymm15, ymm6 # 14002ef50
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ef54
    vpsrlw	ymm13, ymm12, 0xc # 14002ef59
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002ef5f
    vpaddd	ymm7, ymm15, ymm7 # 14002ef65
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ef69
    vpbroadcastd	ymm14, dword ptr [r10 + 0x3c] # 14002ef6e
    vpaddd	ymm4, ymm15, ymm4 # 14002ef74
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ef78
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002ef7d
    vpaddd	ymm5, ymm15, ymm5 # 14002ef83
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ef87
    vpbroadcastd	ymm14, dword ptr [r11 + 0x3c] # 14002ef8c
    vpaddd	ymm6, ymm15, ymm6 # 14002ef92
    vpmaddwd	ymm15, ymm13, ymm14 # 14002ef96
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002ef9b
    vpaddd	ymm7, ymm15, ymm7 # 14002efa3
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002efa7
    vpsubd	ymm4, ymm4, ymm14 # 14002efad
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002efb2
    vcvtdq2ps	ymm4, ymm4 # 14002efb8
    vmulps	ymm4, ymm14, ymm4 # 14002efbc
    vmulps	ymm4, ymm11, ymm4 # 14002efc0
    vaddps	ymm0, ymm0, ymm4 # 14002efc4
    add	rdx, 0x48 # 14002efc8
    vpbroadcastd	ymm14, dword ptr [r10 + 0x40] # 14002efcc
    vpsubd	ymm5, ymm5, ymm14 # 14002efd2
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 14002efd7
    vcvtdq2ps	ymm5, ymm5 # 14002efdd
    vmulps	ymm5, ymm14, ymm5 # 14002efe1
    vmulps	ymm5, ymm11, ymm5 # 14002efe5
    vaddps	ymm1, ymm1, ymm5 # 14002efe9
    add	r10, 0x48 # 14002efed
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002eff1
    vpsubd	ymm6, ymm6, ymm14 # 14002eff7
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002effc
    vcvtdq2ps	ymm6, ymm6 # 14002f002
    vmulps	ymm6, ymm14, ymm6 # 14002f006
    vmulps	ymm6, ymm11, ymm6 # 14002f00a
    vaddps	ymm2, ymm2, ymm6 # 14002f00e
    add	rax, 0x48 # 14002f012
    vpbroadcastd	ymm14, dword ptr [r11 + 0x40] # 14002f016
    vpsubd	ymm7, ymm7, ymm14 # 14002f01c
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 14002f021
    vcvtdq2ps	ymm7, ymm7 # 14002f027
    vmulps	ymm7, ymm14, ymm7 # 14002f02b
    vmulps	ymm7, ymm11, ymm7 # 14002f02f
    vaddps	ymm3, ymm3, ymm7 # 14002f033
    add	r11, 0x48 # 14002f037
    add	rcx, 0xa0 # 14002f03b
    dec	r8 # 14002f042
    jne .Lshuffle4 # 14002f045
# LLVM-MCA-END shuffle4
# LLVM-MCA-BEGIN fold1
.Lfold1:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002bac0
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002bac4
    vpand	ymm13, ymm11, ymm8 # 14002bac9
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002bace
    vpmaddwd	ymm1, ymm13, ymm14 # 14002bad3
    vpand	ymm13, ymm11, ymm9 # 14002bad8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002badd
    vpmaddwd	ymm2, ymm13, ymm14 # 14002bae3
    vpand	ymm13, ymm11, ymm10 # 14002bae8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002baed
    vpmaddwd	ymm3, ymm13, ymm14 # 14002baf3
    vpsrlw	ymm13, ymm11, 0xc # 14002baf8
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002bafe
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002bb03
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bb09
    vpand	ymm13, ymm12, ymm8 # 14002bb0e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002bb13
    vpaddd	ymm1, ymm15, ymm1 # 14002bb19
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bb1d
    vpand	ymm13, ymm12, ymm9 # 14002bb22
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002bb27
    vpaddd	ymm1, ymm15, ymm1 # 14002bb2d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bb31
    vpand	ymm13, ymm12, ymm10 # 14002bb36
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002bb3b
    vpaddd	ymm2, ymm15, ymm2 # 14002bb41
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bb45
    vpsrlw	ymm13, ymm12, 0xc # 14002bb4a
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002bb50
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002bb55
    vpaddd	ymm3, ymm15, ymm3 # 14002bb5b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bb5f
    vpand	ymm13, ymm11, ymm8 # 14002bb64
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002bb69
    vpaddd	ymm1, ymm15, ymm1 # 14002bb6f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bb73
    vpand	ymm13, ymm11, ymm9 # 14002bb78
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002bb7d
    vpaddd	ymm1, ymm15, ymm1 # 14002bb83
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bb87
    vpand	ymm13, ymm11, ymm10 # 14002bb8c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002bb91
    vpaddd	ymm2, ymm15, ymm2 # 14002bb97
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bb9b
    vpsrlw	ymm13, ymm11, 0xc # 14002bba0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002bba6
    vpaddd	ymm3, ymm15, ymm3 # 14002bbac
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bbb0
    vpand	ymm13, ymm12, ymm8 # 14002bbb5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002bbba
    vpaddd	ymm1, ymm15, ymm1 # 14002bbc0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bbc4
    vpand	ymm13, ymm12, ymm9 # 14002bbc9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002bbce
    vpaddd	ymm1, ymm15, ymm1 # 14002bbd4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bbd8
    vpand	ymm13, ymm12, ymm10 # 14002bbdd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002bbe2
    vpaddd	ymm2, ymm15, ymm2 # 14002bbe8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bbec
    vpsrlw	ymm13, ymm12, 0xc # 14002bbf1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002bbf7
    vpaddd	ymm3, ymm15, ymm3 # 14002bbfd
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bc01
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002bc06
    vpaddd	ymm1, ymm15, ymm1 # 14002bc0e
    vpsrad	ymm2, ymm2, 0x4 # 14002bc12
    vpaddd	ymm1, ymm1, ymm2 # 14002bc17
    vpsrad	ymm3, ymm3, 0x8 # 14002bc1b
    vpaddd	ymm1, ymm1, ymm3 # 14002bc20
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002bc24
    vpsubd	ymm1, ymm1, ymm14 # 14002bc2a
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002bc2f
    vcvtdq2ps	ymm1, ymm1 # 14002bc35
    vmulps	ymm1, ymm14, ymm1 # 14002bc39
    vmulps	ymm1, ymm11, ymm1 # 14002bc3d
    vaddps	ymm0, ymm0, ymm1 # 14002bc41
    add	rdx, 0x48 # 14002bc45
    add	rcx, 0xa0 # 14002bc49
    dec	r8 # 14002bc50
    jne .Lfold1 # 14002bc53
# LLVM-MCA-END fold1
# LLVM-MCA-BEGIN fold2
.Lfold2:
    vmovdqu	ymm11, ymmword ptr [rcx] # 14002bd40
    vmovdqu	ymm12, ymmword ptr [rcx + 0x20] # 14002bd44
    vpand	ymm13, ymm11, ymm8 # 14002bd49
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002bd4e
    vpmaddwd	ymm2, ymm13, ymm14 # 14002bd53
    vpbroadcastd	ymm14, dword ptr [rax] # 14002bd58
    vpmaddwd	ymm5, ymm13, ymm14 # 14002bd5d
    vpand	ymm13, ymm11, ymm9 # 14002bd62
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002bd67
    vpmaddwd	ymm3, ymm13, ymm14 # 14002bd6d
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002bd72
    vpmaddwd	ymm6, ymm13, ymm14 # 14002bd78
    vpand	ymm13, ymm11, ymm10 # 14002bd7d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002bd82
    vpmaddwd	ymm4, ymm13, ymm14 # 14002bd88
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002bd8d
    vpmaddwd	ymm7, ymm13, ymm14 # 14002bd93
    vpsrlw	ymm13, ymm11, 0xc # 14002bd98
    vmovdqu	ymm11, ymmword ptr [rcx + 0x40] # 14002bd9e
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002bda3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bda9
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002bdae
    vpaddd	ymm2, ymm15, ymm2 # 14002bdb4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bdb8
    vpand	ymm13, ymm12, ymm8 # 14002bdbd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002bdc2
    vpaddd	ymm5, ymm15, ymm5 # 14002bdc8
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bdcc
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002bdd1
    vpaddd	ymm2, ymm15, ymm2 # 14002bdd7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bddb
    vpand	ymm13, ymm12, ymm9 # 14002bde0
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002bde5
    vpaddd	ymm5, ymm15, ymm5 # 14002bdeb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bdef
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002bdf4
    vpaddd	ymm3, ymm15, ymm3 # 14002bdfa
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bdfe
    vpand	ymm13, ymm12, ymm10 # 14002be03
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002be08
    vpaddd	ymm6, ymm15, ymm6 # 14002be0e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002be12
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002be17
    vpaddd	ymm4, ymm15, ymm4 # 14002be1d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002be21
    vpsrlw	ymm13, ymm12, 0xc # 14002be26
    vmovdqu	ymm12, ymmword ptr [rcx + 0x60] # 14002be2c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002be31
    vpaddd	ymm7, ymm15, ymm7 # 14002be37
    vpmaddwd	ymm15, ymm13, ymm14 # 14002be3b
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002be40
    vpaddd	ymm2, ymm15, ymm2 # 14002be46
    vpmaddwd	ymm15, ymm13, ymm14 # 14002be4a
    vpand	ymm13, ymm11, ymm8 # 14002be4f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002be54
    vpaddd	ymm5, ymm15, ymm5 # 14002be5a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002be5e
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002be63
    vpaddd	ymm2, ymm15, ymm2 # 14002be69
    vpmaddwd	ymm15, ymm13, ymm14 # 14002be6d
    vpand	ymm13, ymm11, ymm9 # 14002be72
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002be77
    vpaddd	ymm5, ymm15, ymm5 # 14002be7d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002be81
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002be86
    vpaddd	ymm3, ymm15, ymm3 # 14002be8c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002be90
    vpand	ymm13, ymm11, ymm10 # 14002be95
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002be9a
    vpaddd	ymm6, ymm15, ymm6 # 14002bea0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bea4
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002bea9
    vpaddd	ymm4, ymm15, ymm4 # 14002beaf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002beb3
    vpsrlw	ymm13, ymm11, 0xc # 14002beb8
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002bebe
    vpaddd	ymm7, ymm15, ymm7 # 14002bec4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bec8
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002becd
    vpaddd	ymm2, ymm15, ymm2 # 14002bed3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bed7
    vpand	ymm13, ymm12, ymm8 # 14002bedc
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002bee1
    vpaddd	ymm5, ymm15, ymm5 # 14002bee7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002beeb
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002bef0
    vpaddd	ymm2, ymm15, ymm2 # 14002bef6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002befa
    vpand	ymm13, ymm12, ymm9 # 14002beff
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002bf04
    vpaddd	ymm5, ymm15, ymm5 # 14002bf0a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bf0e
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002bf13
    vpaddd	ymm3, ymm15, ymm3 # 14002bf19
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bf1d
    vpand	ymm13, ymm12, ymm10 # 14002bf22
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002bf27
    vpaddd	ymm6, ymm15, ymm6 # 14002bf2d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bf31
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002bf36
    vpaddd	ymm4, ymm15, ymm4 # 14002bf3c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bf40
    vpsrlw	ymm13, ymm12, 0xc # 14002bf45
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002bf4b
    vpaddd	ymm7, ymm15, ymm7 # 14002bf51
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bf55
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002bf5a
    vpaddd	ymm2, ymm15, ymm2 # 14002bf60
    vpmaddwd	ymm15, ymm13, ymm14 # 14002bf64
    vmovups	ymm11, ymmword ptr [rcx + 0x80] # 14002bf69
    vpaddd	ymm5, ymm15, ymm5 # 14002bf71
    vpsrad	ymm3, ymm3, 0x4 # 14002bf75
    vpaddd	ymm2, ymm2, ymm3 # 14002bf7a
    vpsrad	ymm4, ymm4, 0x8 # 14002bf7e
    vpaddd	ymm2, ymm2, ymm4 # 14002bf83
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002bf87
    vpsubd	ymm2, ymm2, ymm14 # 14002bf8d
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002bf92
    vcvtdq2ps	ymm2, ymm2 # 14002bf98
    vmulps	ymm2, ymm14, ymm2 # 14002bf9c
    vmulps	ymm2, ymm11, ymm2 # 14002bfa0
    vaddps	ymm0, ymm0, ymm2 # 14002bfa4
    add	rdx, 0x48 # 14002bfa8
    vpsrad	ymm6, ymm6, 0x4 # 14002bfac
    vpaddd	ymm5, ymm5, ymm6 # 14002bfb1
    vpsrad	ymm7, ymm7, 0x8 # 14002bfb5
    vpaddd	ymm5, ymm5, ymm7 # 14002bfba
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002bfbe
    vpsubd	ymm5, ymm5, ymm14 # 14002bfc4
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002bfc9
    vcvtdq2ps	ymm5, ymm5 # 14002bfcf
    vmulps	ymm5, ymm14, ymm5 # 14002bfd3
    vmulps	ymm5, ymm11, ymm5 # 14002bfd7
    vaddps	ymm1, ymm1, ymm5 # 14002bfdb
    add	rax, 0x48 # 14002bfdf
    add	rcx, 0xa0 # 14002bfe3
    dec	r8 # 14002bfea
    jne .Lfold2 # 14002bfed
# LLVM-MCA-END fold2
# LLVM-MCA-BEGIN split1
.Lsplit1:
    vmovdqu	ymm13, ymmword ptr [rcx] # 14002cd00
    vpand	ymm14, ymm13, ymm12 # 14002cd04
    vpbroadcastd	ymm15, dword ptr [rdx] # 14002cd09
    vpmaddubsw	ymm1, ymm15, ymm14 # 14002cd0e
    vpbroadcastd	ymm15, dword ptr [rdx + 0x4] # 14002cd13
    vpmaddubsw	ymm2, ymm14, ymm15 # 14002cd19
    vpsrlw	ymm13, ymm13, 0x4 # 14002cd1e
    vpand	ymm14, ymm13, ymm12 # 14002cd24
    vpbroadcastd	ymm15, dword ptr [rdx + 0x8] # 14002cd29
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002cd2f
    vpaddw	ymm1, ymm15, ymm1 # 14002cd34
    vpbroadcastd	ymm15, dword ptr [rdx + 0xc] # 14002cd38
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002cd3e
    vpaddw	ymm2, ymm15, ymm2 # 14002cd43
    vmovdqu	ymm13, ymmword ptr [rcx + 0x20] # 14002cd47
    vpand	ymm14, ymm13, ymm12 # 14002cd4c
    vpbroadcastd	ymm15, dword ptr [rdx + 0x10] # 14002cd51
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002cd57
    vpaddw	ymm1, ymm15, ymm1 # 14002cd5c
    vpbroadcastd	ymm15, dword ptr [rdx + 0x14] # 14002cd60
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002cd66
    vpaddw	ymm2, ymm15, ymm2 # 14002cd6b
    vpsrlw	ymm13, ymm13, 0x4 # 14002cd6f
    vpand	ymm14, ymm13, ymm12 # 14002cd75
    vpbroadcastd	ymm15, dword ptr [rdx + 0x18] # 14002cd7a
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002cd80
    vpaddw	ymm1, ymm15, ymm1 # 14002cd85
    vpbroadcastd	ymm15, dword ptr [rdx + 0x1c] # 14002cd89
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002cd8f
    vpaddw	ymm2, ymm15, ymm2 # 14002cd94
    vmovdqu	ymm13, ymmword ptr [rcx + 0x40] # 14002cd98
    vpand	ymm14, ymm13, ymm12 # 14002cd9d
    vpbroadcastd	ymm15, dword ptr [rdx + 0x20] # 14002cda2
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002cda8
    vpaddw	ymm1, ymm15, ymm1 # 14002cdad
    vpbroadcastd	ymm15, dword ptr [rdx + 0x24] # 14002cdb1
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002cdb7
    vpaddw	ymm2, ymm15, ymm2 # 14002cdbc
    vpsrlw	ymm13, ymm13, 0x4 # 14002cdc0
    vpand	ymm14, ymm13, ymm12 # 14002cdc6
    vpbroadcastd	ymm15, dword ptr [rdx + 0x28] # 14002cdcb
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002cdd1
    vpaddw	ymm1, ymm15, ymm1 # 14002cdd6
    vpbroadcastd	ymm15, dword ptr [rdx + 0x2c] # 14002cdda
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002cde0
    vpaddw	ymm2, ymm15, ymm2 # 14002cde5
    vmovdqu	ymm13, ymmword ptr [rcx + 0x60] # 14002cde9
    vpand	ymm14, ymm13, ymm12 # 14002cdee
    vpbroadcastd	ymm15, dword ptr [rdx + 0x30] # 14002cdf3
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002cdf9
    vpaddw	ymm1, ymm15, ymm1 # 14002cdfe
    vpbroadcastd	ymm15, dword ptr [rdx + 0x34] # 14002ce02
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ce08
    vpaddw	ymm2, ymm15, ymm2 # 14002ce0d
    vpsrlw	ymm13, ymm13, 0x4 # 14002ce11
    vpand	ymm14, ymm13, ymm12 # 14002ce17
    vpbroadcastd	ymm15, dword ptr [rdx + 0x38] # 14002ce1c
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002ce22
    vpaddw	ymm1, ymm15, ymm1 # 14002ce27
    vpbroadcastd	ymm15, dword ptr [rdx + 0x3c] # 14002ce2b
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002ce31
    vpaddw	ymm2, ymm15, ymm2 # 14002ce36
    vpxor	ymm1, ymm8, ymm1 # 14002ce3a
    vpmaddwd	ymm1, ymm9, ymm1 # 14002ce3e
    vpmaddwd	ymm2, ymm10, ymm2 # 14002ce42
    vpaddd	ymm1, ymm1, ymm2 # 14002ce46
    vmovups	ymm13, ymmword ptr [rcx + 0x80] # 14002ce4a
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002ce52
    vpaddd	ymm1, ymm14, ymm1 # 14002ce58
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002ce5c
    vcvtdq2ps	ymm1, ymm1 # 14002ce62
    vmulps	ymm1, ymm14, ymm1 # 14002ce66
    vmulps	ymm1, ymm13, ymm1 # 14002ce6a
    vaddps	ymm0, ymm0, ymm1 # 14002ce6e
    add	rdx, 0x48 # 14002ce72
    add	rcx, 0xa0 # 14002ce76
    dec	r8 # 14002ce7d
    jne .Lsplit1 # 14002ce80
# LLVM-MCA-END split1
# LLVM-MCA-BEGIN split2
.Lsplit2:
    vmovdqu	ymm13, ymmword ptr [rcx] # 14002cf60
    vpand	ymm14, ymm13, ymm12 # 14002cf64
    vpbroadcastd	ymm15, dword ptr [rdx] # 14002cf69
    vpmaddubsw	ymm2, ymm15, ymm14 # 14002cf6e
    vpbroadcastd	ymm15, dword ptr [rdx + 0x4] # 14002cf73
    vpmaddubsw	ymm3, ymm14, ymm15 # 14002cf79
    vpbroadcastd	ymm15, dword ptr [rax] # 14002cf7e
    vpmaddubsw	ymm4, ymm15, ymm14 # 14002cf83
    vpbroadcastd	ymm15, dword ptr [rax + 0x4] # 14002cf88
    vpmaddubsw	ymm5, ymm14, ymm15 # 14002cf8e
    vpsrlw	ymm13, ymm13, 0x4 # 14002cf93
    vpand	ymm14, ymm13, ymm12 # 14002cf99
    vpbroadcastd	ymm15, dword ptr [rdx + 0x8] # 14002cf9e
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002cfa4
    vpaddw	ymm2, ymm15, ymm2 # 14002cfa9
    vpbroadcastd	ymm15, dword ptr [rdx + 0xc] # 14002cfad
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002cfb3
    vpaddw	ymm3, ymm15, ymm3 # 14002cfb8
    vpbroadcastd	ymm15, dword ptr [rax + 0x8] # 14002cfbc
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002cfc2
    vpaddw	ymm4, ymm15, ymm4 # 14002cfc7
    vpbroadcastd	ymm15, dword ptr [rax + 0xc] # 14002cfcb
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002cfd1
    vpaddw	ymm5, ymm15, ymm5 # 14002cfd6
    vmovdqu	ymm13, ymmword ptr [rcx + 0x20] # 14002cfda
    vpand	ymm14, ymm13, ymm12 # 14002cfdf
    vpbroadcastd	ymm15, dword ptr [rdx + 0x10] # 14002cfe4
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002cfea
    vpaddw	ymm2, ymm15, ymm2 # 14002cfef
    vpbroadcastd	ymm15, dword ptr [rdx + 0x14] # 14002cff3
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002cff9
    vpaddw	ymm3, ymm15, ymm3 # 14002cffe
    vpbroadcastd	ymm15, dword ptr [rax + 0x10] # 14002d002
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d008
    vpaddw	ymm4, ymm15, ymm4 # 14002d00d
    vpbroadcastd	ymm15, dword ptr [rax + 0x14] # 14002d011
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d017
    vpaddw	ymm5, ymm15, ymm5 # 14002d01c
    vpsrlw	ymm13, ymm13, 0x4 # 14002d020
    vpand	ymm14, ymm13, ymm12 # 14002d026
    vpbroadcastd	ymm15, dword ptr [rdx + 0x18] # 14002d02b
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d031
    vpaddw	ymm2, ymm15, ymm2 # 14002d036
    vpbroadcastd	ymm15, dword ptr [rdx + 0x1c] # 14002d03a
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d040
    vpaddw	ymm3, ymm15, ymm3 # 14002d045
    vpbroadcastd	ymm15, dword ptr [rax + 0x18] # 14002d049
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d04f
    vpaddw	ymm4, ymm15, ymm4 # 14002d054
    vpbroadcastd	ymm15, dword ptr [rax + 0x1c] # 14002d058
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d05e
    vpaddw	ymm5, ymm15, ymm5 # 14002d063
    vmovdqu	ymm13, ymmword ptr [rcx + 0x40] # 14002d067
    vpand	ymm14, ymm13, ymm12 # 14002d06c
    vpbroadcastd	ymm15, dword ptr [rdx + 0x20] # 14002d071
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d077
    vpaddw	ymm2, ymm15, ymm2 # 14002d07c
    vpbroadcastd	ymm15, dword ptr [rdx + 0x24] # 14002d080
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d086
    vpaddw	ymm3, ymm15, ymm3 # 14002d08b
    vpbroadcastd	ymm15, dword ptr [rax + 0x20] # 14002d08f
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d095
    vpaddw	ymm4, ymm15, ymm4 # 14002d09a
    vpbroadcastd	ymm15, dword ptr [rax + 0x24] # 14002d09e
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d0a4
    vpaddw	ymm5, ymm15, ymm5 # 14002d0a9
    vpsrlw	ymm13, ymm13, 0x4 # 14002d0ad
    vpand	ymm14, ymm13, ymm12 # 14002d0b3
    vpbroadcastd	ymm15, dword ptr [rdx + 0x28] # 14002d0b8
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d0be
    vpaddw	ymm2, ymm15, ymm2 # 14002d0c3
    vpbroadcastd	ymm15, dword ptr [rdx + 0x2c] # 14002d0c7
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d0cd
    vpaddw	ymm3, ymm15, ymm3 # 14002d0d2
    vpbroadcastd	ymm15, dword ptr [rax + 0x28] # 14002d0d6
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d0dc
    vpaddw	ymm4, ymm15, ymm4 # 14002d0e1
    vpbroadcastd	ymm15, dword ptr [rax + 0x2c] # 14002d0e5
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d0eb
    vpaddw	ymm5, ymm15, ymm5 # 14002d0f0
    vmovdqu	ymm13, ymmword ptr [rcx + 0x60] # 14002d0f4
    vpand	ymm14, ymm13, ymm12 # 14002d0f9
    vpbroadcastd	ymm15, dword ptr [rdx + 0x30] # 14002d0fe
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d104
    vpaddw	ymm2, ymm15, ymm2 # 14002d109
    vpbroadcastd	ymm15, dword ptr [rdx + 0x34] # 14002d10d
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d113
    vpaddw	ymm3, ymm15, ymm3 # 14002d118
    vpbroadcastd	ymm15, dword ptr [rax + 0x30] # 14002d11c
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d122
    vpaddw	ymm4, ymm15, ymm4 # 14002d127
    vpbroadcastd	ymm15, dword ptr [rax + 0x34] # 14002d12b
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d131
    vpaddw	ymm5, ymm15, ymm5 # 14002d136
    vpsrlw	ymm13, ymm13, 0x4 # 14002d13a
    vpand	ymm14, ymm13, ymm12 # 14002d140
    vpbroadcastd	ymm15, dword ptr [rdx + 0x38] # 14002d145
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d14b
    vpaddw	ymm2, ymm15, ymm2 # 14002d150
    vpbroadcastd	ymm15, dword ptr [rdx + 0x3c] # 14002d154
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d15a
    vpaddw	ymm3, ymm15, ymm3 # 14002d15f
    vpbroadcastd	ymm15, dword ptr [rax + 0x38] # 14002d163
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d169
    vpaddw	ymm4, ymm15, ymm4 # 14002d16e
    vpbroadcastd	ymm15, dword ptr [rax + 0x3c] # 14002d172
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d178
    vpaddw	ymm5, ymm15, ymm5 # 14002d17d
    vpxor	ymm2, ymm8, ymm2 # 14002d181
    vpmaddwd	ymm2, ymm9, ymm2 # 14002d185
    vpmaddwd	ymm3, ymm10, ymm3 # 14002d189
    vpaddd	ymm2, ymm2, ymm3 # 14002d18d
    vpxor	ymm4, ymm8, ymm4 # 14002d191
    vpmaddwd	ymm4, ymm9, ymm4 # 14002d195
    vpmaddwd	ymm5, ymm10, ymm5 # 14002d199
    vpaddd	ymm4, ymm4, ymm5 # 14002d19d
    vmovups	ymm13, ymmword ptr [rcx + 0x80] # 14002d1a1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002d1a9
    vpaddd	ymm2, ymm14, ymm2 # 14002d1af
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002d1b3
    vcvtdq2ps	ymm2, ymm2 # 14002d1b9
    vmulps	ymm2, ymm14, ymm2 # 14002d1bd
    vmulps	ymm2, ymm13, ymm2 # 14002d1c1
    vaddps	ymm0, ymm0, ymm2 # 14002d1c5
    add	rdx, 0x48 # 14002d1c9
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002d1cd
    vpaddd	ymm4, ymm14, ymm4 # 14002d1d3
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002d1d7
    vcvtdq2ps	ymm4, ymm4 # 14002d1dd
    vmulps	ymm4, ymm14, ymm4 # 14002d1e1
    vmulps	ymm4, ymm13, ymm4 # 14002d1e5
    vaddps	ymm1, ymm1, ymm4 # 14002d1e9
    add	rax, 0x48 # 14002d1ed
    add	rcx, 0xa0 # 14002d1f1
    dec	r8 # 14002d1f8
    jne .Lsplit2 # 14002d1fb
# LLVM-MCA-END split2
# LLVM-MCA-BEGIN split4
.Lsplit4:
    vmovdqu	ymm13, ymmword ptr [rcx] # 14002d2e0
    vpand	ymm14, ymm13, ymm12 # 14002d2e4
    vpbroadcastd	ymm15, dword ptr [rdx] # 14002d2e9
    vpmaddubsw	ymm4, ymm15, ymm14 # 14002d2ee
    vpbroadcastd	ymm15, dword ptr [rdx + 0x4] # 14002d2f3
    vpmaddubsw	ymm5, ymm14, ymm15 # 14002d2f9
    vpbroadcastd	ymm15, dword ptr [r10] # 14002d2fe
    vpmaddubsw	ymm6, ymm15, ymm14 # 14002d303
    vpbroadcastd	ymm15, dword ptr [r10 + 0x4] # 14002d308
    vpmaddubsw	ymm7, ymm14, ymm15 # 14002d30e
    vpbroadcastd	ymm15, dword ptr [rax] # 14002d313
    vpmaddubsw	ymm8, ymm15, ymm14 # 14002d318
    vpbroadcastd	ymm15, dword ptr [rax + 0x4] # 14002d31d
    vpmaddubsw	ymm9, ymm14, ymm15 # 14002d323
    vpbroadcastd	ymm15, dword ptr [r11] # 14002d328
    vpmaddubsw	ymm10, ymm15, ymm14 # 14002d32d
    vpbroadcastd	ymm15, dword ptr [r11 + 0x4] # 14002d332
    vpmaddubsw	ymm11, ymm14, ymm15 # 14002d338
    vpsrlw	ymm13, ymm13, 0x4 # 14002d33d
    vpand	ymm14, ymm13, ymm12 # 14002d343
    vpbroadcastd	ymm15, dword ptr [rdx + 0x8] # 14002d348
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d34e
    vpaddw	ymm4, ymm15, ymm4 # 14002d353
    vpbroadcastd	ymm15, dword ptr [rdx + 0xc] # 14002d357
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d35d
    vpaddw	ymm5, ymm15, ymm5 # 14002d362
    vpbroadcastd	ymm15, dword ptr [r10 + 0x8] # 14002d366
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d36c
    vpaddw	ymm6, ymm15, ymm6 # 14002d371
    vpbroadcastd	ymm15, dword ptr [r10 + 0xc] # 14002d375
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d37b
    vpaddw	ymm7, ymm15, ymm7 # 14002d380
    vpbroadcastd	ymm15, dword ptr [rax + 0x8] # 14002d384
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d38a
    vpaddw	ymm8, ymm8, ymm15 # 14002d38f
    vpbroadcastd	ymm15, dword ptr [rax + 0xc] # 14002d394
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d39a
    vpaddw	ymm9, ymm9, ymm15 # 14002d39f
    vpbroadcastd	ymm15, dword ptr [r11 + 0x8] # 14002d3a4
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d3aa
    vpaddw	ymm10, ymm10, ymm15 # 14002d3af
    vpbroadcastd	ymm15, dword ptr [r11 + 0xc] # 14002d3b4
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d3ba
    vpaddw	ymm11, ymm11, ymm15 # 14002d3bf
    vmovdqu	ymm13, ymmword ptr [rcx + 0x20] # 14002d3c4
    vpand	ymm14, ymm13, ymm12 # 14002d3c9
    vpbroadcastd	ymm15, dword ptr [rdx + 0x10] # 14002d3ce
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d3d4
    vpaddw	ymm4, ymm15, ymm4 # 14002d3d9
    vpbroadcastd	ymm15, dword ptr [rdx + 0x14] # 14002d3dd
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d3e3
    vpaddw	ymm5, ymm15, ymm5 # 14002d3e8
    vpbroadcastd	ymm15, dword ptr [r10 + 0x10] # 14002d3ec
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d3f2
    vpaddw	ymm6, ymm15, ymm6 # 14002d3f7
    vpbroadcastd	ymm15, dword ptr [r10 + 0x14] # 14002d3fb
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d401
    vpaddw	ymm7, ymm15, ymm7 # 14002d406
    vpbroadcastd	ymm15, dword ptr [rax + 0x10] # 14002d40a
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d410
    vpaddw	ymm8, ymm8, ymm15 # 14002d415
    vpbroadcastd	ymm15, dword ptr [rax + 0x14] # 14002d41a
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d420
    vpaddw	ymm9, ymm9, ymm15 # 14002d425
    vpbroadcastd	ymm15, dword ptr [r11 + 0x10] # 14002d42a
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d430
    vpaddw	ymm10, ymm10, ymm15 # 14002d435
    vpbroadcastd	ymm15, dword ptr [r11 + 0x14] # 14002d43a
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d440
    vpaddw	ymm11, ymm11, ymm15 # 14002d445
    vpsrlw	ymm13, ymm13, 0x4 # 14002d44a
    vpand	ymm14, ymm13, ymm12 # 14002d450
    vpbroadcastd	ymm15, dword ptr [rdx + 0x18] # 14002d455
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d45b
    vpaddw	ymm4, ymm15, ymm4 # 14002d460
    vpbroadcastd	ymm15, dword ptr [rdx + 0x1c] # 14002d464
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d46a
    vpaddw	ymm5, ymm15, ymm5 # 14002d46f
    vpbroadcastd	ymm15, dword ptr [r10 + 0x18] # 14002d473
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d479
    vpaddw	ymm6, ymm15, ymm6 # 14002d47e
    vpbroadcastd	ymm15, dword ptr [r10 + 0x1c] # 14002d482
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d488
    vpaddw	ymm7, ymm15, ymm7 # 14002d48d
    vpbroadcastd	ymm15, dword ptr [rax + 0x18] # 14002d491
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d497
    vpaddw	ymm8, ymm8, ymm15 # 14002d49c
    vpbroadcastd	ymm15, dword ptr [rax + 0x1c] # 14002d4a1
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d4a7
    vpaddw	ymm9, ymm9, ymm15 # 14002d4ac
    vpbroadcastd	ymm15, dword ptr [r11 + 0x18] # 14002d4b1
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d4b7
    vpaddw	ymm10, ymm10, ymm15 # 14002d4bc
    vpbroadcastd	ymm15, dword ptr [r11 + 0x1c] # 14002d4c1
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d4c7
    vpaddw	ymm11, ymm11, ymm15 # 14002d4cc
    vmovdqu	ymm13, ymmword ptr [rcx + 0x40] # 14002d4d1
    vpand	ymm14, ymm13, ymm12 # 14002d4d6
    vpbroadcastd	ymm15, dword ptr [rdx + 0x20] # 14002d4db
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d4e1
    vpaddw	ymm4, ymm15, ymm4 # 14002d4e6
    vpbroadcastd	ymm15, dword ptr [rdx + 0x24] # 14002d4ea
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d4f0
    vpaddw	ymm5, ymm15, ymm5 # 14002d4f5
    vpbroadcastd	ymm15, dword ptr [r10 + 0x20] # 14002d4f9
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d4ff
    vpaddw	ymm6, ymm15, ymm6 # 14002d504
    vpbroadcastd	ymm15, dword ptr [r10 + 0x24] # 14002d508
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d50e
    vpaddw	ymm7, ymm15, ymm7 # 14002d513
    vpbroadcastd	ymm15, dword ptr [rax + 0x20] # 14002d517
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d51d
    vpaddw	ymm8, ymm8, ymm15 # 14002d522
    vpbroadcastd	ymm15, dword ptr [rax + 0x24] # 14002d527
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d52d
    vpaddw	ymm9, ymm9, ymm15 # 14002d532
    vpbroadcastd	ymm15, dword ptr [r11 + 0x20] # 14002d537
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d53d
    vpaddw	ymm10, ymm10, ymm15 # 14002d542
    vpbroadcastd	ymm15, dword ptr [r11 + 0x24] # 14002d547
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d54d
    vpaddw	ymm11, ymm11, ymm15 # 14002d552
    vpsrlw	ymm13, ymm13, 0x4 # 14002d557
    vpand	ymm14, ymm13, ymm12 # 14002d55d
    vpbroadcastd	ymm15, dword ptr [rdx + 0x28] # 14002d562
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d568
    vpaddw	ymm4, ymm15, ymm4 # 14002d56d
    vpbroadcastd	ymm15, dword ptr [rdx + 0x2c] # 14002d571
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d577
    vpaddw	ymm5, ymm15, ymm5 # 14002d57c
    vpbroadcastd	ymm15, dword ptr [r10 + 0x28] # 14002d580
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d586
    vpaddw	ymm6, ymm15, ymm6 # 14002d58b
    vpbroadcastd	ymm15, dword ptr [r10 + 0x2c] # 14002d58f
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d595
    vpaddw	ymm7, ymm15, ymm7 # 14002d59a
    vpbroadcastd	ymm15, dword ptr [rax + 0x28] # 14002d59e
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d5a4
    vpaddw	ymm8, ymm8, ymm15 # 14002d5a9
    vpbroadcastd	ymm15, dword ptr [rax + 0x2c] # 14002d5ae
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d5b4
    vpaddw	ymm9, ymm9, ymm15 # 14002d5b9
    vpbroadcastd	ymm15, dword ptr [r11 + 0x28] # 14002d5be
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d5c4
    vpaddw	ymm10, ymm10, ymm15 # 14002d5c9
    vpbroadcastd	ymm15, dword ptr [r11 + 0x2c] # 14002d5ce
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d5d4
    vpaddw	ymm11, ymm11, ymm15 # 14002d5d9
    vmovdqu	ymm13, ymmword ptr [rcx + 0x60] # 14002d5de
    vpand	ymm14, ymm13, ymm12 # 14002d5e3
    vpbroadcastd	ymm15, dword ptr [rdx + 0x30] # 14002d5e8
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d5ee
    vpaddw	ymm4, ymm15, ymm4 # 14002d5f3
    vpbroadcastd	ymm15, dword ptr [rdx + 0x34] # 14002d5f7
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d5fd
    vpaddw	ymm5, ymm15, ymm5 # 14002d602
    vpbroadcastd	ymm15, dword ptr [r10 + 0x30] # 14002d606
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d60c
    vpaddw	ymm6, ymm15, ymm6 # 14002d611
    vpbroadcastd	ymm15, dword ptr [r10 + 0x34] # 14002d615
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d61b
    vpaddw	ymm7, ymm15, ymm7 # 14002d620
    vpbroadcastd	ymm15, dword ptr [rax + 0x30] # 14002d624
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d62a
    vpaddw	ymm8, ymm8, ymm15 # 14002d62f
    vpbroadcastd	ymm15, dword ptr [rax + 0x34] # 14002d634
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d63a
    vpaddw	ymm9, ymm9, ymm15 # 14002d63f
    vpbroadcastd	ymm15, dword ptr [r11 + 0x30] # 14002d644
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d64a
    vpaddw	ymm10, ymm10, ymm15 # 14002d64f
    vpbroadcastd	ymm15, dword ptr [r11 + 0x34] # 14002d654
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d65a
    vpaddw	ymm11, ymm11, ymm15 # 14002d65f
    vpsrlw	ymm13, ymm13, 0x4 # 14002d664
    vpand	ymm14, ymm13, ymm12 # 14002d66a
    vpbroadcastd	ymm15, dword ptr [rdx + 0x38] # 14002d66f
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d675
    vpaddw	ymm4, ymm15, ymm4 # 14002d67a
    vpbroadcastd	ymm15, dword ptr [rdx + 0x3c] # 14002d67e
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d684
    vpaddw	ymm5, ymm15, ymm5 # 14002d689
    vpbroadcastd	ymm15, dword ptr [r10 + 0x38] # 14002d68d
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d693
    vpaddw	ymm6, ymm15, ymm6 # 14002d698
    vpbroadcastd	ymm15, dword ptr [r10 + 0x3c] # 14002d69c
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d6a2
    vpaddw	ymm7, ymm15, ymm7 # 14002d6a7
    vpbroadcastd	ymm15, dword ptr [rax + 0x38] # 14002d6ab
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d6b1
    vpaddw	ymm8, ymm8, ymm15 # 14002d6b6
    vpbroadcastd	ymm15, dword ptr [rax + 0x3c] # 14002d6bb
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d6c1
    vpaddw	ymm9, ymm9, ymm15 # 14002d6c6
    vpbroadcastd	ymm15, dword ptr [r11 + 0x38] # 14002d6cb
    vpmaddubsw	ymm15, ymm15, ymm14 # 14002d6d1
    vpaddw	ymm10, ymm10, ymm15 # 14002d6d6
    vpbroadcastd	ymm15, dword ptr [r11 + 0x3c] # 14002d6db
    vpmaddubsw	ymm15, ymm14, ymm15 # 14002d6e1
    vpaddw	ymm11, ymm11, ymm15 # 14002d6e6
    vpbroadcastd	ymm13, dword ptr [rsi + 0x4] # 14002d6eb
    vpbroadcastd	ymm14, dword ptr [rsi + 0x8] # 14002d6f1
    vpbroadcastd	ymm15, dword ptr [rsi + 0xc] # 14002d6f7
    vpxor	ymm4, ymm13, ymm4 # 14002d6fd
    vpmaddwd	ymm4, ymm14, ymm4 # 14002d701
    vpmaddwd	ymm5, ymm15, ymm5 # 14002d705
    vpaddd	ymm4, ymm4, ymm5 # 14002d709
    vpxor	ymm6, ymm13, ymm6 # 14002d70d
    vpmaddwd	ymm6, ymm14, ymm6 # 14002d711
    vpmaddwd	ymm7, ymm15, ymm7 # 14002d715
    vpaddd	ymm6, ymm6, ymm7 # 14002d719
    vpxor	ymm8, ymm8, ymm13 # 14002d71d
    vpmaddwd	ymm8, ymm8, ymm14 # 14002d722
    vpmaddwd	ymm9, ymm9, ymm15 # 14002d727
    vpaddd	ymm8, ymm8, ymm9 # 14002d72c
    vpxor	ymm10, ymm10, ymm13 # 14002d731
    vpmaddwd	ymm10, ymm10, ymm14 # 14002d736
    vpmaddwd	ymm11, ymm11, ymm15 # 14002d73b
    vpaddd	ymm10, ymm10, ymm11 # 14002d740
    vmovups	ymm13, ymmword ptr [rcx + 0x80] # 14002d745
    vpbroadcastd	ymm14, dword ptr [rdx + 0x40] # 14002d74d
    vpaddd	ymm4, ymm14, ymm4 # 14002d753
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002d757
    vcvtdq2ps	ymm4, ymm4 # 14002d75d
    vmulps	ymm4, ymm14, ymm4 # 14002d761
    vmulps	ymm4, ymm13, ymm4 # 14002d765
    vaddps	ymm0, ymm0, ymm4 # 14002d769
    add	rdx, 0x48 # 14002d76d
    vpbroadcastd	ymm14, dword ptr [r10 + 0x40] # 14002d771
    vpaddd	ymm6, ymm14, ymm6 # 14002d777
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 14002d77b
    vcvtdq2ps	ymm6, ymm6 # 14002d781
    vmulps	ymm6, ymm14, ymm6 # 14002d785
    vmulps	ymm6, ymm13, ymm6 # 14002d789
    vaddps	ymm1, ymm1, ymm6 # 14002d78d
    add	r10, 0x48 # 14002d791
    vpbroadcastd	ymm14, dword ptr [rax + 0x40] # 14002d795
    vpaddd	ymm8, ymm8, ymm14 # 14002d79b
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002d7a0
    vcvtdq2ps	ymm8, ymm8 # 14002d7a6
    vmulps	ymm8, ymm8, ymm14 # 14002d7ab
    vmulps	ymm8, ymm8, ymm13 # 14002d7b0
    vaddps	ymm2, ymm8, ymm2 # 14002d7b5
    add	rax, 0x48 # 14002d7b9
    vpbroadcastd	ymm14, dword ptr [r11 + 0x40] # 14002d7bd
    vpaddd	ymm10, ymm10, ymm14 # 14002d7c3
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 14002d7c8
    vcvtdq2ps	ymm10, ymm10 # 14002d7ce
    vmulps	ymm10, ymm10, ymm14 # 14002d7d3
    vmulps	ymm10, ymm10, ymm13 # 14002d7d8
    vaddps	ymm3, ymm10, ymm3 # 14002d7dd
    add	r11, 0x48 # 14002d7e1
    add	rcx, 0xa0 # 14002d7e5
    dec	r8 # 14002d7ec
    jne .Lsplit4 # 14002d7ef
# LLVM-MCA-END split4
# LLVM-MCA-BEGIN expanded1
.Lexpanded1:
    vpmovsxbw	ymm13, xmmword ptr [rcx] # 14002f120
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002f125
    vpmaddwd	ymm1, ymm13, ymm14 # 14002f12a
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x10] # 14002f12f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002f135
    vpmaddwd	ymm2, ymm13, ymm14 # 14002f13b
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x20] # 14002f140
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002f146
    vpmaddwd	ymm3, ymm13, ymm14 # 14002f14c
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x30] # 14002f151
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002f157
    vpmaddwd	ymm4, ymm13, ymm14 # 14002f15d
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x40] # 14002f162
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002f168
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f16e
    vpaddd	ymm1, ymm15, ymm1 # 14002f173
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x50] # 14002f177
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002f17d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f183
    vpaddd	ymm2, ymm15, ymm2 # 14002f188
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x60] # 14002f18c
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002f192
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f198
    vpaddd	ymm3, ymm15, ymm3 # 14002f19d
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x70] # 14002f1a1
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002f1a7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f1ad
    vpaddd	ymm4, ymm15, ymm4 # 14002f1b2
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x80] # 14002f1b6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002f1bf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f1c5
    vpaddd	ymm1, ymm15, ymm1 # 14002f1ca
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x90] # 14002f1ce
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002f1d7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f1dd
    vpaddd	ymm2, ymm15, ymm2 # 14002f1e2
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xa0] # 14002f1e6
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002f1ef
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f1f5
    vpaddd	ymm3, ymm15, ymm3 # 14002f1fa
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xb0] # 14002f1fe
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002f207
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f20d
    vpaddd	ymm4, ymm15, ymm4 # 14002f212
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xc0] # 14002f216
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002f21f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f225
    vpaddd	ymm1, ymm15, ymm1 # 14002f22a
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xd0] # 14002f22e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002f237
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f23d
    vpaddd	ymm2, ymm15, ymm2 # 14002f242
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xe0] # 14002f246
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002f24f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f255
    vpaddd	ymm3, ymm15, ymm3 # 14002f25a
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xf0] # 14002f25e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002f267
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f26d
    vpaddd	ymm4, ymm15, ymm4 # 14002f272
    vmovups	ymm11, ymmword ptr [rcx + 0x100] # 14002f276
    vpaddd	ymm1, ymm1, ymm2 # 14002f27e
    vpaddd	ymm1, ymm1, ymm3 # 14002f282
    vpaddd	ymm1, ymm1, ymm4 # 14002f286
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002f28a
    vcvtdq2ps	ymm1, ymm1 # 14002f290
    vmulps	ymm1, ymm14, ymm1 # 14002f294
    vmulps	ymm1, ymm11, ymm1 # 14002f298
    vaddps	ymm0, ymm0, ymm1 # 14002f29c
    add	rdx, 0x48 # 14002f2a0
    add	rcx, 0x120 # 14002f2a4
    dec	r8 # 14002f2ab
    jne .Lexpanded1 # 14002f2ae
# LLVM-MCA-END expanded1
# LLVM-MCA-BEGIN expanded2
.Lexpanded2:
    vpmovsxbw	ymm13, xmmword ptr [rcx] # 14002f380
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002f385
    vpmaddwd	ymm2, ymm13, ymm14 # 14002f38a
    vpbroadcastd	ymm14, dword ptr [rax] # 14002f38f
    vpmaddwd	ymm4, ymm13, ymm14 # 14002f394
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x10] # 14002f399
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002f39f
    vpmaddwd	ymm3, ymm13, ymm14 # 14002f3a5
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002f3aa
    vpmaddwd	ymm5, ymm13, ymm14 # 14002f3b0
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x20] # 14002f3b5
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002f3bb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f3c1
    vpaddd	ymm2, ymm15, ymm2 # 14002f3c6
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002f3ca
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f3d0
    vpaddd	ymm4, ymm15, ymm4 # 14002f3d5
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x30] # 14002f3d9
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002f3df
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f3e5
    vpaddd	ymm3, ymm15, ymm3 # 14002f3ea
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002f3ee
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f3f4
    vpaddd	ymm5, ymm15, ymm5 # 14002f3f9
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x40] # 14002f3fd
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002f403
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f409
    vpaddd	ymm2, ymm15, ymm2 # 14002f40e
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002f412
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f418
    vpaddd	ymm4, ymm15, ymm4 # 14002f41d
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x50] # 14002f421
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002f427
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f42d
    vpaddd	ymm3, ymm15, ymm3 # 14002f432
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002f436
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f43c
    vpaddd	ymm5, ymm15, ymm5 # 14002f441
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x60] # 14002f445
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002f44b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f451
    vpaddd	ymm2, ymm15, ymm2 # 14002f456
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002f45a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f460
    vpaddd	ymm4, ymm15, ymm4 # 14002f465
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x70] # 14002f469
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002f46f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f475
    vpaddd	ymm3, ymm15, ymm3 # 14002f47a
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002f47e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f484
    vpaddd	ymm5, ymm15, ymm5 # 14002f489
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x80] # 14002f48d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002f496
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f49c
    vpaddd	ymm2, ymm15, ymm2 # 14002f4a1
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002f4a5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f4ab
    vpaddd	ymm4, ymm15, ymm4 # 14002f4b0
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x90] # 14002f4b4
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002f4bd
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f4c3
    vpaddd	ymm3, ymm15, ymm3 # 14002f4c8
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002f4cc
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f4d2
    vpaddd	ymm5, ymm15, ymm5 # 14002f4d7
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xa0] # 14002f4db
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002f4e4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f4ea
    vpaddd	ymm2, ymm15, ymm2 # 14002f4ef
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002f4f3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f4f9
    vpaddd	ymm4, ymm15, ymm4 # 14002f4fe
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xb0] # 14002f502
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002f50b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f511
    vpaddd	ymm3, ymm15, ymm3 # 14002f516
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002f51a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f520
    vpaddd	ymm5, ymm15, ymm5 # 14002f525
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xc0] # 14002f529
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002f532
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f538
    vpaddd	ymm2, ymm15, ymm2 # 14002f53d
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002f541
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f547
    vpaddd	ymm4, ymm15, ymm4 # 14002f54c
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xd0] # 14002f550
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002f559
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f55f
    vpaddd	ymm3, ymm15, ymm3 # 14002f564
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002f568
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f56e
    vpaddd	ymm5, ymm15, ymm5 # 14002f573
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xe0] # 14002f577
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002f580
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f586
    vpaddd	ymm2, ymm15, ymm2 # 14002f58b
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002f58f
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f595
    vpaddd	ymm4, ymm15, ymm4 # 14002f59a
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xf0] # 14002f59e
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002f5a7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f5ad
    vpaddd	ymm3, ymm15, ymm3 # 14002f5b2
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002f5b6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f5bc
    vpaddd	ymm5, ymm15, ymm5 # 14002f5c1
    vmovups	ymm11, ymmword ptr [rcx + 0x100] # 14002f5c5
    vpaddd	ymm2, ymm2, ymm3 # 14002f5cd
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002f5d1
    vcvtdq2ps	ymm2, ymm2 # 14002f5d7
    vmulps	ymm2, ymm14, ymm2 # 14002f5db
    vmulps	ymm2, ymm11, ymm2 # 14002f5df
    vaddps	ymm0, ymm0, ymm2 # 14002f5e3
    add	rdx, 0x48 # 14002f5e7
    vpaddd	ymm4, ymm4, ymm5 # 14002f5eb
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002f5ef
    vcvtdq2ps	ymm4, ymm4 # 14002f5f5
    vmulps	ymm4, ymm14, ymm4 # 14002f5f9
    vmulps	ymm4, ymm11, ymm4 # 14002f5fd
    vaddps	ymm1, ymm1, ymm4 # 14002f601
    add	rax, 0x48 # 14002f605
    add	rcx, 0x120 # 14002f609
    dec	r8 # 14002f610
    jne .Lexpanded2 # 14002f613
# LLVM-MCA-END expanded2
# LLVM-MCA-BEGIN expanded4
.Lexpanded4:
    vpmovsxbw	ymm13, xmmword ptr [rcx] # 14002f700
    vpbroadcastd	ymm14, dword ptr [rdx] # 14002f705
    vpmaddwd	ymm4, ymm13, ymm14 # 14002f70a
    vpbroadcastd	ymm14, dword ptr [r10] # 14002f70f
    vpmaddwd	ymm5, ymm13, ymm14 # 14002f714
    vpbroadcastd	ymm14, dword ptr [rax] # 14002f719
    vpmaddwd	ymm6, ymm13, ymm14 # 14002f71e
    vpbroadcastd	ymm14, dword ptr [r11] # 14002f723
    vpmaddwd	ymm7, ymm13, ymm14 # 14002f728
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x10] # 14002f72d
    vpbroadcastd	ymm14, dword ptr [rdx + 0x4] # 14002f733
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f739
    vpaddd	ymm4, ymm15, ymm4 # 14002f73e
    vpbroadcastd	ymm14, dword ptr [r10 + 0x4] # 14002f742
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f748
    vpaddd	ymm5, ymm15, ymm5 # 14002f74d
    vpbroadcastd	ymm14, dword ptr [rax + 0x4] # 14002f751
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f757
    vpaddd	ymm6, ymm15, ymm6 # 14002f75c
    vpbroadcastd	ymm14, dword ptr [r11 + 0x4] # 14002f760
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f766
    vpaddd	ymm7, ymm15, ymm7 # 14002f76b
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x20] # 14002f76f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x8] # 14002f775
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f77b
    vpaddd	ymm4, ymm15, ymm4 # 14002f780
    vpbroadcastd	ymm14, dword ptr [r10 + 0x8] # 14002f784
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f78a
    vpaddd	ymm5, ymm15, ymm5 # 14002f78f
    vpbroadcastd	ymm14, dword ptr [rax + 0x8] # 14002f793
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f799
    vpaddd	ymm6, ymm15, ymm6 # 14002f79e
    vpbroadcastd	ymm14, dword ptr [r11 + 0x8] # 14002f7a2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7a8
    vpaddd	ymm7, ymm15, ymm7 # 14002f7ad
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x30] # 14002f7b1
    vpbroadcastd	ymm14, dword ptr [rdx + 0xc] # 14002f7b7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7bd
    vpaddd	ymm4, ymm15, ymm4 # 14002f7c2
    vpbroadcastd	ymm14, dword ptr [r10 + 0xc] # 14002f7c6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7cc
    vpaddd	ymm5, ymm15, ymm5 # 14002f7d1
    vpbroadcastd	ymm14, dword ptr [rax + 0xc] # 14002f7d5
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7db
    vpaddd	ymm6, ymm15, ymm6 # 14002f7e0
    vpbroadcastd	ymm14, dword ptr [r11 + 0xc] # 14002f7e4
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7ea
    vpaddd	ymm7, ymm15, ymm7 # 14002f7ef
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x40] # 14002f7f3
    vpbroadcastd	ymm14, dword ptr [rdx + 0x10] # 14002f7f9
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f7ff
    vpaddd	ymm4, ymm15, ymm4 # 14002f804
    vpbroadcastd	ymm14, dword ptr [r10 + 0x10] # 14002f808
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f80e
    vpaddd	ymm5, ymm15, ymm5 # 14002f813
    vpbroadcastd	ymm14, dword ptr [rax + 0x10] # 14002f817
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f81d
    vpaddd	ymm6, ymm15, ymm6 # 14002f822
    vpbroadcastd	ymm14, dword ptr [r11 + 0x10] # 14002f826
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f82c
    vpaddd	ymm7, ymm15, ymm7 # 14002f831
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x50] # 14002f835
    vpbroadcastd	ymm14, dword ptr [rdx + 0x14] # 14002f83b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f841
    vpaddd	ymm4, ymm15, ymm4 # 14002f846
    vpbroadcastd	ymm14, dword ptr [r10 + 0x14] # 14002f84a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f850
    vpaddd	ymm5, ymm15, ymm5 # 14002f855
    vpbroadcastd	ymm14, dword ptr [rax + 0x14] # 14002f859
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f85f
    vpaddd	ymm6, ymm15, ymm6 # 14002f864
    vpbroadcastd	ymm14, dword ptr [r11 + 0x14] # 14002f868
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f86e
    vpaddd	ymm7, ymm15, ymm7 # 14002f873
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x60] # 14002f877
    vpbroadcastd	ymm14, dword ptr [rdx + 0x18] # 14002f87d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f883
    vpaddd	ymm4, ymm15, ymm4 # 14002f888
    vpbroadcastd	ymm14, dword ptr [r10 + 0x18] # 14002f88c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f892
    vpaddd	ymm5, ymm15, ymm5 # 14002f897
    vpbroadcastd	ymm14, dword ptr [rax + 0x18] # 14002f89b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f8a1
    vpaddd	ymm6, ymm15, ymm6 # 14002f8a6
    vpbroadcastd	ymm14, dword ptr [r11 + 0x18] # 14002f8aa
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f8b0
    vpaddd	ymm7, ymm15, ymm7 # 14002f8b5
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x70] # 14002f8b9
    vpbroadcastd	ymm14, dword ptr [rdx + 0x1c] # 14002f8bf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f8c5
    vpaddd	ymm4, ymm15, ymm4 # 14002f8ca
    vpbroadcastd	ymm14, dword ptr [r10 + 0x1c] # 14002f8ce
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f8d4
    vpaddd	ymm5, ymm15, ymm5 # 14002f8d9
    vpbroadcastd	ymm14, dword ptr [rax + 0x1c] # 14002f8dd
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f8e3
    vpaddd	ymm6, ymm15, ymm6 # 14002f8e8
    vpbroadcastd	ymm14, dword ptr [r11 + 0x1c] # 14002f8ec
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f8f2
    vpaddd	ymm7, ymm15, ymm7 # 14002f8f7
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x80] # 14002f8fb
    vpbroadcastd	ymm14, dword ptr [rdx + 0x20] # 14002f904
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f90a
    vpaddd	ymm4, ymm15, ymm4 # 14002f90f
    vpbroadcastd	ymm14, dword ptr [r10 + 0x20] # 14002f913
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f919
    vpaddd	ymm5, ymm15, ymm5 # 14002f91e
    vpbroadcastd	ymm14, dword ptr [rax + 0x20] # 14002f922
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f928
    vpaddd	ymm6, ymm15, ymm6 # 14002f92d
    vpbroadcastd	ymm14, dword ptr [r11 + 0x20] # 14002f931
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f937
    vpaddd	ymm7, ymm15, ymm7 # 14002f93c
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0x90] # 14002f940
    vpbroadcastd	ymm14, dword ptr [rdx + 0x24] # 14002f949
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f94f
    vpaddd	ymm4, ymm15, ymm4 # 14002f954
    vpbroadcastd	ymm14, dword ptr [r10 + 0x24] # 14002f958
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f95e
    vpaddd	ymm5, ymm15, ymm5 # 14002f963
    vpbroadcastd	ymm14, dword ptr [rax + 0x24] # 14002f967
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f96d
    vpaddd	ymm6, ymm15, ymm6 # 14002f972
    vpbroadcastd	ymm14, dword ptr [r11 + 0x24] # 14002f976
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f97c
    vpaddd	ymm7, ymm15, ymm7 # 14002f981
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xa0] # 14002f985
    vpbroadcastd	ymm14, dword ptr [rdx + 0x28] # 14002f98e
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f994
    vpaddd	ymm4, ymm15, ymm4 # 14002f999
    vpbroadcastd	ymm14, dword ptr [r10 + 0x28] # 14002f99d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f9a3
    vpaddd	ymm5, ymm15, ymm5 # 14002f9a8
    vpbroadcastd	ymm14, dword ptr [rax + 0x28] # 14002f9ac
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f9b2
    vpaddd	ymm6, ymm15, ymm6 # 14002f9b7
    vpbroadcastd	ymm14, dword ptr [r11 + 0x28] # 14002f9bb
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f9c1
    vpaddd	ymm7, ymm15, ymm7 # 14002f9c6
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xb0] # 14002f9ca
    vpbroadcastd	ymm14, dword ptr [rdx + 0x2c] # 14002f9d3
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f9d9
    vpaddd	ymm4, ymm15, ymm4 # 14002f9de
    vpbroadcastd	ymm14, dword ptr [r10 + 0x2c] # 14002f9e2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f9e8
    vpaddd	ymm5, ymm15, ymm5 # 14002f9ed
    vpbroadcastd	ymm14, dword ptr [rax + 0x2c] # 14002f9f1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002f9f7
    vpaddd	ymm6, ymm15, ymm6 # 14002f9fc
    vpbroadcastd	ymm14, dword ptr [r11 + 0x2c] # 14002fa00
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa06
    vpaddd	ymm7, ymm15, ymm7 # 14002fa0b
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xc0] # 14002fa0f
    vpbroadcastd	ymm14, dword ptr [rdx + 0x30] # 14002fa18
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa1e
    vpaddd	ymm4, ymm15, ymm4 # 14002fa23
    vpbroadcastd	ymm14, dword ptr [r10 + 0x30] # 14002fa27
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa2d
    vpaddd	ymm5, ymm15, ymm5 # 14002fa32
    vpbroadcastd	ymm14, dword ptr [rax + 0x30] # 14002fa36
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa3c
    vpaddd	ymm6, ymm15, ymm6 # 14002fa41
    vpbroadcastd	ymm14, dword ptr [r11 + 0x30] # 14002fa45
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa4b
    vpaddd	ymm7, ymm15, ymm7 # 14002fa50
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xd0] # 14002fa54
    vpbroadcastd	ymm14, dword ptr [rdx + 0x34] # 14002fa5d
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa63
    vpaddd	ymm4, ymm15, ymm4 # 14002fa68
    vpbroadcastd	ymm14, dword ptr [r10 + 0x34] # 14002fa6c
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa72
    vpaddd	ymm5, ymm15, ymm5 # 14002fa77
    vpbroadcastd	ymm14, dword ptr [rax + 0x34] # 14002fa7b
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa81
    vpaddd	ymm6, ymm15, ymm6 # 14002fa86
    vpbroadcastd	ymm14, dword ptr [r11 + 0x34] # 14002fa8a
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fa90
    vpaddd	ymm7, ymm15, ymm7 # 14002fa95
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xe0] # 14002fa99
    vpbroadcastd	ymm14, dword ptr [rdx + 0x38] # 14002faa2
    vpmaddwd	ymm15, ymm13, ymm14 # 14002faa8
    vpaddd	ymm4, ymm15, ymm4 # 14002faad
    vpbroadcastd	ymm14, dword ptr [r10 + 0x38] # 14002fab1
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fab7
    vpaddd	ymm5, ymm15, ymm5 # 14002fabc
    vpbroadcastd	ymm14, dword ptr [rax + 0x38] # 14002fac0
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fac6
    vpaddd	ymm6, ymm15, ymm6 # 14002facb
    vpbroadcastd	ymm14, dword ptr [r11 + 0x38] # 14002facf
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fad5
    vpaddd	ymm7, ymm15, ymm7 # 14002fada
    vpmovsxbw	ymm13, xmmword ptr [rcx + 0xf0] # 14002fade
    vpbroadcastd	ymm14, dword ptr [rdx + 0x3c] # 14002fae7
    vpmaddwd	ymm15, ymm13, ymm14 # 14002faed
    vpaddd	ymm4, ymm15, ymm4 # 14002faf2
    vpbroadcastd	ymm14, dword ptr [r10 + 0x3c] # 14002faf6
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fafc
    vpaddd	ymm5, ymm15, ymm5 # 14002fb01
    vpbroadcastd	ymm14, dword ptr [rax + 0x3c] # 14002fb05
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb0b
    vpaddd	ymm6, ymm15, ymm6 # 14002fb10
    vpbroadcastd	ymm14, dword ptr [r11 + 0x3c] # 14002fb14
    vpmaddwd	ymm15, ymm13, ymm14 # 14002fb1a
    vpaddd	ymm7, ymm15, ymm7 # 14002fb1f
    vmovups	ymm11, ymmword ptr [rcx + 0x100] # 14002fb23
    vbroadcastss	ymm14, dword ptr [rdx + 0x44] # 14002fb2b
    vcvtdq2ps	ymm4, ymm4 # 14002fb31
    vmulps	ymm4, ymm14, ymm4 # 14002fb35
    vmulps	ymm4, ymm11, ymm4 # 14002fb39
    vaddps	ymm0, ymm0, ymm4 # 14002fb3d
    add	rdx, 0x48 # 14002fb41
    vbroadcastss	ymm14, dword ptr [r10 + 0x44] # 14002fb45
    vcvtdq2ps	ymm5, ymm5 # 14002fb4b
    vmulps	ymm5, ymm14, ymm5 # 14002fb4f
    vmulps	ymm5, ymm11, ymm5 # 14002fb53
    vaddps	ymm1, ymm1, ymm5 # 14002fb57
    add	r10, 0x48 # 14002fb5b
    vbroadcastss	ymm14, dword ptr [rax + 0x44] # 14002fb5f
    vcvtdq2ps	ymm6, ymm6 # 14002fb65
    vmulps	ymm6, ymm14, ymm6 # 14002fb69
    vmulps	ymm6, ymm11, ymm6 # 14002fb6d
    vaddps	ymm2, ymm2, ymm6 # 14002fb71
    add	rax, 0x48 # 14002fb75
    vbroadcastss	ymm14, dword ptr [r11 + 0x44] # 14002fb79
    vcvtdq2ps	ymm7, ymm7 # 14002fb7f
    vmulps	ymm7, ymm14, ymm7 # 14002fb83
    vmulps	ymm7, ymm11, ymm7 # 14002fb87
    vaddps	ymm3, ymm3, ymm7 # 14002fb8b
    add	r11, 0x48 # 14002fb8f
    add	rcx, 0x120 # 14002fb93
    dec	r8 # 14002fb9a
    jne .Lexpanded4 # 14002fb9d
# LLVM-MCA-END expanded4
