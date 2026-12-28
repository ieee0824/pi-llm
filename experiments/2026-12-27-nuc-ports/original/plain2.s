.intel_syntax noprefix
.Lloop:
    xor	edi, edi # 140025549
    sub	edi, dword ptr [r9 + rsi - 0x4] # 14002554b
    xor	ebp, ebp # 140025550
    sub	ebp, dword ptr [r9 + r15 - 0x4] # 140025552
    inc	r10 # 140025557
    vmovd	xmm4, edi # 14002555a
    vpbroadcastd	ymm7, xmm4 # 14002555e
    vmovd	xmm4, ebp # 140025563
    vpbroadcastd	ymm8, xmm4 # 140025567
    vmovdqu	xmm9, xmmword ptr [r14 - 0x40] # 14002556c
    vmovdqu	xmm6, xmmword ptr [r14 - 0x30] # 140025572
    vmovdqu	xmm5, xmmword ptr [r14 - 0x20] # 140025578
    vmovdqu	xmm4, xmmword ptr [r14 - 0x10] # 14002557e
    vinserti128	ymm9, ymm9, xmmword ptr [r14 + rbx - 0x40], 0x1 # 140025584
    vpsrlw	ymm10, ymm9, 0xc # 14002558c
    vpsrlw	ymm11, ymm9, 0x8 # 140025592
    vpsrlw	ymm12, ymm9, 0x4 # 140025598
    vpbroadcastd	ymm13, dword ptr [r9 + rsi - 0x44] # 14002559e
    vpand	ymm9, ymm9, ymm0 # 1400255a5
    vpmaddwd	ymm13, ymm9, ymm13 # 1400255a9
    vpbroadcastd	ymm14, dword ptr [r9 + rsi - 0x40] # 1400255ae
    vpaddd	ymm7, ymm13, ymm7 # 1400255b5
    vpand	ymm12, ymm12, ymm0 # 1400255b9
    vpmaddwd	ymm13, ymm12, ymm14 # 1400255bd
    vpaddd	ymm7, ymm13, ymm7 # 1400255c2
    vpbroadcastd	ymm13, dword ptr [r9 + rsi - 0x3c] # 1400255c6
    vpand	ymm11, ymm11, ymm0 # 1400255cd
    vpmaddwd	ymm13, ymm11, ymm13 # 1400255d1
    vpbroadcastd	ymm14, dword ptr [r9 + rsi - 0x38] # 1400255d6
    vpmaddwd	ymm14, ymm10, ymm14 # 1400255dd
    vpaddd	ymm13, ymm13, ymm14 # 1400255e2
    vpaddd	ymm7, ymm13, ymm7 # 1400255e7
    vpbroadcastd	ymm13, dword ptr [r9 + r15 - 0x44] # 1400255eb
    vpmaddwd	ymm9, ymm9, ymm13 # 1400255f2
    vpaddd	ymm8, ymm9, ymm8 # 1400255f7
    vpbroadcastd	ymm9, dword ptr [r9 + r15 - 0x40] # 1400255fc
    vpmaddwd	ymm9, ymm12, ymm9 # 140025603
    vpaddd	ymm8, ymm8, ymm9 # 140025608
    vpbroadcastd	ymm9, dword ptr [r9 + r15 - 0x3c] # 14002560d
    vpmaddwd	ymm9, ymm11, ymm9 # 140025614
    vpbroadcastd	ymm11, dword ptr [r9 + r15 - 0x38] # 140025619
    vpmaddwd	ymm10, ymm10, ymm11 # 140025620
    vpaddd	ymm9, ymm9, ymm10 # 140025625
    vpaddd	ymm9, ymm8, ymm9 # 14002562a
    vinserti128	ymm6, ymm6, xmmword ptr [r14 + rbx - 0x30], 0x1 # 14002562f
    vpsrlw	ymm8, ymm6, 0xc # 140025637
    vpsrlw	ymm10, ymm6, 0x8 # 14002563c
    vpsrlw	ymm11, ymm6, 0x4 # 140025641
    vpbroadcastd	ymm12, dword ptr [r9 + rsi - 0x34] # 140025646
    vpand	ymm13, ymm6, ymm0 # 14002564d
    vpmaddwd	ymm6, ymm13, ymm12 # 140025651
    vpbroadcastd	ymm12, dword ptr [r9 + rsi - 0x30] # 140025656
    vpand	ymm11, ymm11, ymm0 # 14002565d
    vpmaddwd	ymm12, ymm11, ymm12 # 140025661
    vpbroadcastd	ymm14, dword ptr [r9 + rsi - 0x2c] # 140025666
    vpaddd	ymm6, ymm12, ymm6 # 14002566d
    vpand	ymm10, ymm10, ymm0 # 140025671
    vpmaddwd	ymm12, ymm10, ymm14 # 140025675
    vpaddd	ymm6, ymm12, ymm6 # 14002567a
    vpaddd	ymm6, ymm7, ymm6 # 14002567e
    vpbroadcastd	ymm7, dword ptr [r9 + rsi - 0x28] # 140025682
    vpmaddwd	ymm12, ymm8, ymm7 # 140025689
    vpbroadcastd	ymm7, dword ptr [r9 + r15 - 0x34] # 14002568d
    vpbroadcastd	ymm14, dword ptr [r9 + r15 - 0x30] # 140025694
    vpmaddwd	ymm7, ymm13, ymm7 # 14002569b
    vpmaddwd	ymm11, ymm11, ymm14 # 14002569f
    vpbroadcastd	ymm13, dword ptr [r9 + r15 - 0x2c] # 1400256a4
    vpaddd	ymm7, ymm11, ymm7 # 1400256ab
    vpmaddwd	ymm10, ymm10, ymm13 # 1400256af
    vpaddd	ymm7, ymm10, ymm7 # 1400256b4
    vpaddd	ymm7, ymm9, ymm7 # 1400256b8
    vpbroadcastd	ymm9, dword ptr [r9 + r15 - 0x28] # 1400256bc
    vinserti128	ymm5, ymm5, xmmword ptr [r14 + rbx - 0x20], 0x1 # 1400256c3
    vpmaddwd	ymm8, ymm8, ymm9 # 1400256cb
    vpsrlw	ymm9, ymm5, 0xc # 1400256d0
    vpsrlw	ymm10, ymm5, 0x8 # 1400256d5
    vpsrlw	ymm11, ymm5, 0x4 # 1400256da
    vpbroadcastd	ymm13, dword ptr [r9 + rsi - 0x24] # 1400256df
    vpand	ymm14, ymm5, ymm0 # 1400256e6
    vpmaddwd	ymm5, ymm14, ymm13 # 1400256ea
    vpaddd	ymm5, ymm12, ymm5 # 1400256ef
    vpbroadcastd	ymm12, dword ptr [r9 + rsi - 0x20] # 1400256f3
    vpand	ymm11, ymm11, ymm0 # 1400256fa
    vpmaddwd	ymm12, ymm11, ymm12 # 1400256fe
    vpaddd	ymm5, ymm12, ymm5 # 140025703
    vpbroadcastd	ymm12, dword ptr [r9 + rsi - 0x1c] # 140025707
    vpand	ymm10, ymm10, ymm0 # 14002570e
    vpmaddwd	ymm12, ymm10, ymm12 # 140025712
    vpbroadcastd	ymm13, dword ptr [r9 + rsi - 0x18] # 140025717
    vpaddd	ymm5, ymm12, ymm5 # 14002571e
    vpmaddwd	ymm12, ymm9, ymm13 # 140025722
    vpaddd	ymm5, ymm12, ymm5 # 140025727
    vpaddd	ymm5, ymm6, ymm5 # 14002572b
    vpbroadcastd	ymm6, dword ptr [r9 + r15 - 0x24] # 14002572f
    vpmaddwd	ymm6, ymm14, ymm6 # 140025736
    vpaddd	ymm6, ymm8, ymm6 # 14002573a
    vpbroadcastd	ymm8, dword ptr [r9 + r15 - 0x20] # 14002573e
    vpmaddwd	ymm8, ymm11, ymm8 # 140025745
    vpaddd	ymm6, ymm8, ymm6 # 14002574a
    vpbroadcastd	ymm8, dword ptr [r9 + r15 - 0x1c] # 14002574e
    vpmaddwd	ymm8, ymm10, ymm8 # 140025755
    vpaddd	ymm6, ymm8, ymm6 # 14002575a
    vpbroadcastd	ymm8, dword ptr [r9 + r15 - 0x18] # 14002575e
    vpmaddwd	ymm8, ymm9, ymm8 # 140025765
    vpaddd	ymm6, ymm8, ymm6 # 14002576a
    vpaddd	ymm6, ymm7, ymm6 # 14002576e
    vinserti128	ymm4, ymm4, xmmword ptr [r14 + rbx - 0x10], 0x1 # 140025772
    vpsrlw	ymm7, ymm4, 0xc # 14002577a
    vpsrlw	ymm8, ymm4, 0x8 # 14002577f
    vpsrlw	ymm9, ymm4, 0x4 # 140025784
    vpbroadcastd	ymm10, dword ptr [r9 + rsi - 0x14] # 140025789
    vpand	ymm4, ymm4, ymm0 # 140025790
    vpmaddwd	ymm10, ymm10, ymm4 # 140025794
    vpbroadcastd	ymm11, dword ptr [r9 + rsi - 0x10] # 140025798
    vpand	ymm9, ymm9, ymm0 # 14002579f
    vpmaddwd	ymm11, ymm9, ymm11 # 1400257a3
    vpbroadcastd	ymm12, dword ptr [r9 + rsi - 0xc] # 1400257a8
    vpaddd	ymm10, ymm10, ymm11 # 1400257af
    vpand	ymm8, ymm8, ymm0 # 1400257b4
    vpmaddwd	ymm11, ymm8, ymm12 # 1400257b8
    vpaddd	ymm10, ymm10, ymm11 # 1400257bd
    vpbroadcastd	ymm11, dword ptr [r9 + rsi - 0x8] # 1400257c2
    vpmaddwd	ymm11, ymm11, ymm7 # 1400257c9
    vpaddd	ymm10, ymm10, ymm11 # 1400257cd
    vpaddd	ymm5, ymm10, ymm5 # 1400257d2
    vpbroadcastd	ymm10, dword ptr [r9 + r15 - 0x14] # 1400257d6
    vpmaddwd	ymm4, ymm10, ymm4 # 1400257dd
    vpbroadcastd	ymm10, dword ptr [r9 + r15 - 0x10] # 1400257e1
    vpmaddwd	ymm9, ymm9, ymm10 # 1400257e8
    vpaddd	ymm4, ymm9, ymm4 # 1400257ed
    vpbroadcastd	ymm9, dword ptr [r9 + r15 - 0xc] # 1400257f1
    vpmaddwd	ymm8, ymm8, ymm9 # 1400257f8
    vpaddd	ymm4, ymm8, ymm4 # 1400257fd
    vpbroadcastd	ymm8, dword ptr [r9 + r15 - 0x8] # 140025801
    vpmaddwd	ymm7, ymm8, ymm7 # 140025808
    vpaddd	ymm4, ymm4, ymm7 # 14002580c
    vpaddd	ymm4, ymm6, ymm4 # 140025810
    vbroadcastss	ymm6, dword ptr [r9 + rsi] # 140025814
    vcvtdq2ps	ymm5, ymm5 # 14002581a
    vmulps	ymm5, ymm6, ymm5 # 14002581e
    vmulps	ymm5, ymm3, ymm5 # 140025822
    vbroadcastss	ymm6, dword ptr [r9 + r15] # 140025826
    vaddps	ymm2, ymm2, ymm5 # 14002582c
    vcvtdq2ps	ymm4, ymm4 # 140025830
    vmulps	ymm4, ymm6, ymm4 # 140025834
    vmulps	ymm3, ymm3, ymm4 # 140025838
    vaddps	ymm1, ymm1, ymm3 # 14002583c
    add	r9, 0x48 # 140025840
    add	r14, rcx # 140025844
    cmp	rax, r10 # 140025847
    je .Lloop # 14002584a
    cmp	rdx, r10 # 14002584c
    je .Lloop # 14002584f
    lea	rdi, [rax + r10] # 140025855
    cmp	rdi, rdx # 140025859
    jae .Lloop # 14002585c
    cmp	rcx, 0x50 # 140025862
    jne .Lloop # 140025866
    vmovdqu	xmm3, xmmword ptr [r14] # 14002586c
    vinserti128	ymm3, ymm3, xmmword ptr [r14 + rbx], 0x1 # 140025871
    jmp .Lloop # 140025878
