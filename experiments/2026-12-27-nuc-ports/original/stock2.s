.intel_syntax noprefix
.Lloop:
    vpaddd	ymm10, ymm11, ymm10 # 14002433a
    vpaddd	ymm10, ymm10, ymmword ptr [rsp + 0x1c0] # 14002433f
    vmovdqu	ymm11, ymmword ptr [rsp + 0x180] # 140024348
    vpaddd	ymm11, ymm11, ymmword ptr [rsp + 0x1a0] # 140024351
    vpaddd	ymm10, ymm10, ymm11 # 14002435a
    vmovdqu	ymm11, ymmword ptr [rsp + 0x200] # 14002435f
    vpaddd	ymm11, ymm11, ymmword ptr [rsp + 0x300] # 140024368
    vpaddd	ymm11, ymm11, ymmword ptr [rsp + 0x360] # 140024371
    vpaddd	ymm10, ymm10, ymm11 # 14002437a
    vmovdqu	ymm11, ymmword ptr [rsp + 0x1e0] # 14002437f
    vpaddd	ymm11, ymm11, ymmword ptr [rsp + 0x320] # 140024388
    vpaddd	ymm11, ymm11, ymmword ptr [rsp + 0x280] # 140024391
    vpaddd	ymm11, ymm11, ymm12 # 14002439a
    vpaddd	ymm11, ymm11, ymm14 # 14002439f
    vpaddd	ymm10, ymm10, ymm11 # 1400243a4
    vpaddd	ymm5, ymm5, ymm7 # 1400243a9
    vpaddd	ymm5, ymm8, ymm5 # 1400243ad
    vpaddd	ymm0, ymm5, ymm0 # 1400243b1
    vpaddd	ymm0, ymm10, ymm0 # 1400243b5
    vcvtdq2ps	ymm0, ymm0 # 1400243b9
    vbroadcastss	ymm5, dword ptr [r15 + rsi] # 1400243bd
    vmulps	ymm0, ymm5, ymm0 # 1400243c3
    vmulps	ymm0, ymm0, ymm6 # 1400243c7
    vaddps	ymm2, ymm2, ymm0 # 1400243cb
    vpaddd	ymm0, ymm9, ymmword ptr [rsp + 0x110] # 1400243cf
    vpaddd	ymm0, ymm0, ymmword ptr [rsp + 0x130] # 1400243d8
    vmovdqu	ymm5, ymmword ptr [rsp + 0xf0] # 1400243e1
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0xd0] # 1400243ea
    vpaddd	ymm0, ymm0, ymm5 # 1400243f3
    vmovdqu	ymm5, ymmword ptr [rsp + 0x240] # 1400243f7
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x260] # 140024400
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0xb0] # 140024409
    vpaddd	ymm0, ymm0, ymm5 # 140024412
    vmovdqu	ymm5, ymmword ptr [rsp + 0x340] # 140024416
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x220] # 14002441f
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x2e0] # 140024428
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x2c0] # 140024431
    vpaddd	ymm5, ymm5, ymmword ptr [rsp + 0x2a0] # 14002443a
    vpaddd	ymm0, ymm0, ymm5 # 140024443
    vpaddd	ymm5, ymm13, ymm15 # 140024447
    vpaddd	ymm3, ymm5, ymm3 # 14002444c
    vpaddd	ymm3, ymm3, ymm4 # 140024450
    vpaddd	ymm0, ymm0, ymm3 # 140024454
    vbroadcastss	ymm3, dword ptr [r15 + rbx] # 140024458
    vcvtdq2ps	ymm0, ymm0 # 14002445e
    vmulps	ymm0, ymm3, ymm0 # 140024462
    vmulps	ymm0, ymm0, ymm6 # 140024466
    vaddps	ymm1, ymm1, ymm0 # 14002446a
    inc	r14 # 14002446e
    add	r15, 0x48 # 140024471
    add	r9, r10 # 140024475
    cmp	rax, r14 # 140024478
    je .Lloop # 14002447b
    cmp	rdx, r14 # 140024481
    je .Lloop # 140024484
    lea	rdi, [rax + r14] # 14002448a
    cmp	rdi, rdx # 14002448e
    jae .Lloop # 140024491
    vmovdqu	ymm0, ymmword ptr [r9 - 0x80] # 140024497
    vmovdqu	ymm3, ymmword ptr [r9 - 0x60] # 14002449d
    vpsrlw	ymm4, ymm0, 0x4 # 1400244a3
    vpsrlw	ymm5, ymm0, 0x8 # 1400244a8
    vpsrlw	ymm6, ymm0, 0xc # 1400244ad
    vpbroadcastd	ymm7, dword ptr [r15 + rsi - 0x44] # 1400244b2
    vpbroadcastw	ymm8, word ptr [rip + 0x37216] # 1400244b9
    vpand	ymm0, ymm8, ymm0 # 1400244c2
    vpmaddwd	ymm11, ymm0, ymm7 # 1400244c6
    vpbroadcastd	ymm7, dword ptr [r15 + rsi - 0x40] # 1400244ca
    vpand	ymm4, ymm8, ymm4 # 1400244d1
    vpmaddwd	ymm7, ymm4, ymm7 # 1400244d5
    vmovdqu	ymmword ptr [rsp + 0x1c0], ymm7 # 1400244d9
    vpbroadcastd	ymm7, dword ptr [r15 + rsi - 0x3c] # 1400244e2
    vpand	ymm5, ymm8, ymm5 # 1400244e9
    vpmaddwd	ymm7, ymm5, ymm7 # 1400244ed
    vmovdqu	ymmword ptr [rsp + 0x1a0], ymm7 # 1400244f1
    vpbroadcastd	ymm7, dword ptr [r15 + rsi - 0x38] # 1400244fa
    vpmaddwd	ymm7, ymm6, ymm7 # 140024501
    vmovdqu	ymmword ptr [rsp + 0x180], ymm7 # 140024505
    vpbroadcastd	ymm7, dword ptr [r15 + rbx - 0x44] # 14002450e
    vpmaddwd	ymm0, ymm0, ymm7 # 140024515
    vmovdqu	ymmword ptr [rsp + 0x110], ymm0 # 140024519
    vpbroadcastd	ymm0, dword ptr [r15 + rbx - 0x40] # 140024522
    vpbroadcastd	ymm7, dword ptr [r15 + rbx - 0x3c] # 140024529
    vpmaddwd	ymm0, ymm4, ymm0 # 140024530
    vmovdqu	ymmword ptr [rsp + 0x130], ymm0 # 140024534
    vpmaddwd	ymm0, ymm5, ymm7 # 14002453d
    vmovdqu	ymmword ptr [rsp + 0xd0], ymm0 # 140024541
    vpbroadcastd	ymm0, dword ptr [r15 + rbx - 0x38] # 14002454a
    vpmaddwd	ymm0, ymm6, ymm0 # 140024551
    vmovdqu	ymmword ptr [rsp + 0xf0], ymm0 # 140024555
    vpsrlw	ymm0, ymm3, 0x4 # 14002455e
    vpsrlw	ymm4, ymm3, 0x8 # 140024563
    vpsrlw	ymm5, ymm3, 0xc # 140024568
    vpand	ymm3, ymm8, ymm3 # 14002456d
    vpbroadcastd	ymm6, dword ptr [r15 + rsi - 0x34] # 140024571
    vpmaddwd	ymm6, ymm3, ymm6 # 140024578
    vmovdqu	ymmword ptr [rsp + 0x300], ymm6 # 14002457c
    vpand	ymm0, ymm8, ymm0 # 140024585
    vpbroadcastd	ymm6, dword ptr [r15 + rsi - 0x30] # 140024589
    vpmaddwd	ymm6, ymm0, ymm6 # 140024590
    vmovdqu	ymmword ptr [rsp + 0x200], ymm6 # 140024594
    vpbroadcastd	ymm6, dword ptr [r15 + rsi - 0x2c] # 14002459d
    vpbroadcastd	ymm7, dword ptr [r15 + rbx - 0x34] # 1400245a4
    vpand	ymm4, ymm8, ymm4 # 1400245ab
    vpmaddwd	ymm3, ymm3, ymm7 # 1400245af
    vmovdqu	ymmword ptr [rsp + 0x260], ymm3 # 1400245b3
    vpbroadcastd	ymm3, dword ptr [r15 + rbx - 0x30] # 1400245bc
    vpmaddwd	ymm6, ymm4, ymm6 # 1400245c3
    vmovdqu	ymmword ptr [rsp + 0x360], ymm6 # 1400245c7
    vpmaddwd	ymm0, ymm0, ymm3 # 1400245d0
    vmovdqu	ymmword ptr [rsp + 0x240], ymm0 # 1400245d4
    vpbroadcastd	ymm0, dword ptr [r15 + rbx - 0x2c] # 1400245dd
    vpmaddwd	ymm0, ymm4, ymm0 # 1400245e4
    vmovdqu	ymmword ptr [rsp + 0xb0], ymm0 # 1400245e8
    vpbroadcastd	ymm0, dword ptr [r15 + rsi - 0x28] # 1400245f1
    vpmaddwd	ymm0, ymm5, ymm0 # 1400245f8
    vmovdqu	ymmword ptr [rsp + 0x320], ymm0 # 1400245fc
    vpbroadcastd	ymm0, dword ptr [r15 + rbx - 0x28] # 140024605
    vpmaddwd	ymm0, ymm5, ymm0 # 14002460c
    vmovdqu	ymmword ptr [rsp + 0x220], ymm0 # 140024610
    vmovdqu	ymm0, ymmword ptr [r9 - 0x40] # 140024619
    vpand	ymm3, ymm8, ymm0 # 14002461f
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x24] # 140024623
    vpmaddwd	ymm4, ymm3, ymm4 # 14002462a
    vmovdqu	ymmword ptr [rsp + 0x1e0], ymm4 # 14002462e
    vpbroadcastd	ymm4, dword ptr [r15 + rbx - 0x24] # 140024637
    vpmaddwd	ymm3, ymm3, ymm4 # 14002463e
    vmovdqu	ymmword ptr [rsp + 0x340], ymm3 # 140024642
    vpsrlw	ymm3, ymm0, 0x4 # 14002464b
    vpand	ymm3, ymm8, ymm3 # 140024650
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x20] # 140024654
    vpmaddwd	ymm4, ymm3, ymm4 # 14002465b
    vmovdqu	ymmword ptr [rsp + 0x280], ymm4 # 14002465f
    vpbroadcastd	ymm4, dword ptr [r15 + rbx - 0x20] # 140024668
    vpmaddwd	ymm3, ymm3, ymm4 # 14002466f
    vmovdqu	ymmword ptr [rsp + 0x2e0], ymm3 # 140024673
    vpsrlw	ymm3, ymm0, 0x8 # 14002467c
    vpand	ymm3, ymm8, ymm3 # 140024681
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x1c] # 140024685
    vpmaddwd	ymm12, ymm3, ymm4 # 14002468c
    vpbroadcastd	ymm4, dword ptr [r15 + rbx - 0x1c] # 140024690
    vpmaddwd	ymm3, ymm3, ymm4 # 140024697
    vmovdqu	ymmword ptr [rsp + 0x2c0], ymm3 # 14002469b
    vpsrlw	ymm0, ymm0, 0xc # 1400246a4
    vpbroadcastd	ymm3, dword ptr [r15 + rsi - 0x18] # 1400246a9
    vpbroadcastd	ymm4, dword ptr [r15 + rbx - 0x18] # 1400246b0
    vpmaddwd	ymm14, ymm0, ymm3 # 1400246b7
    vpmaddwd	ymm0, ymm0, ymm4 # 1400246bb
    vmovdqu	ymmword ptr [rsp + 0x2a0], ymm0 # 1400246bf
    vmovdqu	ymm0, ymmword ptr [r9 - 0x20] # 1400246c8
    vpand	ymm3, ymm8, ymm0 # 1400246ce
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x14] # 1400246d2
    vpbroadcastd	ymm6, dword ptr [r15 + rbx - 0x14] # 1400246d9
    vpmaddwd	ymm5, ymm3, ymm4 # 1400246e0
    vpmaddwd	ymm13, ymm3, ymm6 # 1400246e4
    vpsrlw	ymm3, ymm0, 0x4 # 1400246e8
    vpand	ymm3, ymm8, ymm3 # 1400246ed
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x10] # 1400246f1
    vpbroadcastd	ymm6, dword ptr [r15 + rbx - 0x10] # 1400246f8
    vpmaddwd	ymm7, ymm3, ymm4 # 1400246ff
    vpmaddwd	ymm15, ymm3, ymm6 # 140024703
    vpsrlw	ymm3, ymm0, 0x8 # 140024707
    vpand	ymm3, ymm8, ymm3 # 14002470c
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0xc] # 140024710
    vpbroadcastd	ymm6, dword ptr [r15 + rbx - 0xc] # 140024717
    vpmaddwd	ymm8, ymm3, ymm4 # 14002471e
    vpmaddwd	ymm3, ymm3, ymm6 # 140024722
    vpbroadcastd	ymm4, dword ptr [r15 + rsi - 0x8] # 140024726
    vpsrlw	ymm6, ymm0, 0xc # 14002472d
    vpmaddwd	ymm0, ymm6, ymm4 # 140024732
    vpbroadcastd	ymm4, dword ptr [r15 + rbx - 0x8] # 140024736
    vpmaddwd	ymm4, ymm6, ymm4 # 14002473d
    xor	edi, edi # 140024741
    sub	edi, dword ptr [r15 + rsi - 0x4] # 140024743
    xor	ebp, ebp # 140024748
    sub	ebp, dword ptr [r15 + rbx - 0x4] # 14002474a
    vmovd	xmm6, edi # 14002474f
    vpbroadcastd	ymm10, xmm6 # 140024753
    vmovd	xmm6, ebp # 140024758
    vpbroadcastd	ymm9, xmm6 # 14002475c
    cmp	rcx, 0x50 # 140024761
    jne .Lloop # 140024765
    vmovdqu	ymm6, ymmword ptr [r9] # 14002476b
    jmp .Lloop # 140024770
