.intel_syntax noprefix
.Lloop:
    lea	r11, [rbx + r12] # 140024ec0
    cmp	r11, rdx # 140024ec4
    jae .Lloop # 140024ec7
    mov	r14, r12 # 140024ecd
    mov	r8, qword ptr [rsp + 0x1c0] # 140024ed0
    lea	r12, [rbx + r8] # 140024ed8
    cmp	r12, rdx # 140024edc
    jae .Lloop # 140024edf
    mov	r15, r9 # 140024ee5
    mov	r8, qword ptr [rsp + 0x1a0] # 140024ee8
    lea	r9, [rbx + r8] # 140024ef0
    cmp	r9, rdx # 140024ef4
    jae .Lloop # 140024ef7
    lea	r8, [rbx + 8*rbx] # 140024efd
    lea	rsi, [8*r8] # 140024f01
    add	rsi, r13 # 140024f09
    mov	qword ptr [rsp + 0x110], rsi # 140024f0c
    xor	esi, esi # 140024f14
    sub	esi, dword ptr [r13 + 8*r8 + 0x40] # 140024f16
    vmovd	xmm5, esi # 140024f1b
    vpbroadcastd	ymm8, xmm5 # 140024f1f
    lea	r8, [r11 + 8*r11] # 140024f24
    xor	r11d, r11d # 140024f28
    sub	r11d, dword ptr [r13 + 8*r8 + 0x40] # 140024f2b
    lea	r8, [8*r8] # 140024f30
    add	r8, r13 # 140024f38
    mov	qword ptr [rsp + 0x130], r8 # 140024f3b
    vmovd	xmm5, r11d # 140024f43
    vpbroadcastd	ymm6, xmm5 # 140024f48
    lea	r8, [r12 + 8*r12] # 140024f4d
    lea	r11, [8*r8] # 140024f51
    add	r11, r13 # 140024f59
    xor	r8d, r8d # 140024f5c
    sub	r8d, dword ptr [r11 + 0x40] # 140024f5f
    vmovd	xmm5, r8d # 140024f63
    vpbroadcastd	ymm5, xmm5 # 140024f68
    lea	r8, [r9 + 8*r9] # 140024f6d
    lea	r12, [8*r8] # 140024f71
    add	r12, r13 # 140024f79
    xor	r9d, r9d # 140024f7c
    sub	r9d, dword ptr [r13 + 8*r8 + 0x40] # 140024f7f
    vmovd	xmm7, r9d # 140024f84
    vpbroadcastd	ymm7, xmm7 # 140024f89
    imul	rbx, rdi # 140024f8e
    add	rbx, qword ptr [rsp + 0xf0] # 140024f92
    xor	r9d, r9d # 140024f9a
    nop	dword ptr [rax] # 140024f9d
    vmovdqu	xmm9, xmmword ptr [rax + r9] # 140024fa0
    vinserti128	ymm10, ymm9, xmmword ptr [rbp + r9], 0x1 # 140024fa6
    vpsrlw	ymm9, ymm10, 0xc # 140024fae
    vpsrlw	ymm12, ymm10, 0x8 # 140024fb4
    vpsrlw	ymm11, ymm10, 0x4 # 140024fba
    lea	r8, [rcx + r9] # 140024fc0
    vpbroadcastd	ymm13, dword ptr [rcx + r9] # 140024fc4
    vpand	ymm10, ymm10, ymm0 # 140024fca
    vpmaddwd	ymm13, ymm10, ymm13 # 140024fce
    vpaddd	ymm8, ymm13, ymm8 # 140024fd3
    vpbroadcastd	ymm13, dword ptr [rcx + r9 + 0x4] # 140024fd8
    vpand	ymm11, ymm11, ymm0 # 140024fdf
    vpmaddwd	ymm13, ymm11, ymm13 # 140024fe3
    vpbroadcastd	ymm14, dword ptr [rcx + r9 + 0x8] # 140024fe8
    vpaddd	ymm8, ymm8, ymm13 # 140024fef
    vpand	ymm12, ymm12, ymm0 # 140024ff4
    vpbroadcastd	ymm13, dword ptr [rcx + r9 + 0xc] # 140024ff8
    vpmaddwd	ymm14, ymm12, ymm14 # 140024fff
    vpmaddwd	ymm13, ymm9, ymm13 # 140025004
    vpaddd	ymm13, ymm14, ymm13 # 140025009
    vpaddd	ymm8, ymm8, ymm13 # 14002500e
    lea	rsi, [r8 + r10] # 140025013
    vpbroadcastd	ymm13, dword ptr [r10 + r8] # 140025017
    vpmaddwd	ymm13, ymm10, ymm13 # 14002501d
    vpaddd	ymm6, ymm13, ymm6 # 140025022
    vpbroadcastd	ymm13, dword ptr [r10 + r8 + 0x4] # 140025026
    vpmaddwd	ymm13, ymm11, ymm13 # 14002502d
    vpaddd	ymm6, ymm13, ymm6 # 140025032
    vpbroadcastd	ymm13, dword ptr [r10 + r8 + 0x8] # 140025036
    vpmaddwd	ymm13, ymm12, ymm13 # 14002503d
    vpbroadcastd	ymm14, dword ptr [r10 + r8 + 0xc] # 140025042
    vpmaddwd	ymm14, ymm9, ymm14 # 140025049
    vpaddd	ymm13, ymm13, ymm14 # 14002504e
    vpaddd	ymm6, ymm13, ymm6 # 140025053
    lea	r8, [rsi + r10] # 140025057
    vpbroadcastd	ymm13, dword ptr [r10 + rsi] # 14002505b
    vpmaddwd	ymm13, ymm10, ymm13 # 140025061
    vpaddd	ymm5, ymm13, ymm5 # 140025066
    vpbroadcastd	ymm13, dword ptr [r10 + rsi + 0x4] # 14002506a
    vpmaddwd	ymm13, ymm11, ymm13 # 140025071
    vpaddd	ymm5, ymm13, ymm5 # 140025076
    vpbroadcastd	ymm13, dword ptr [r10 + rsi + 0x8] # 14002507a
    vpmaddwd	ymm13, ymm12, ymm13 # 140025081
    vpbroadcastd	ymm14, dword ptr [r10 + rsi + 0xc] # 140025086
    vpmaddwd	ymm14, ymm9, ymm14 # 14002508d
    vpaddd	ymm13, ymm13, ymm14 # 140025092
    vpaddd	ymm5, ymm13, ymm5 # 140025097
    vpbroadcastd	ymm13, dword ptr [r10 + r8] # 14002509b
    vpmaddwd	ymm10, ymm10, ymm13 # 1400250a1
    vpaddd	ymm7, ymm10, ymm7 # 1400250a6
    vpbroadcastd	ymm10, dword ptr [r10 + r8 + 0x4] # 1400250aa
    vpmaddwd	ymm10, ymm11, ymm10 # 1400250b1
    vpaddd	ymm7, ymm10, ymm7 # 1400250b6
    vpbroadcastd	ymm10, dword ptr [r10 + r8 + 0x8] # 1400250ba
    vpmaddwd	ymm10, ymm12, ymm10 # 1400250c1
    vpbroadcastd	ymm11, dword ptr [r10 + r8 + 0xc] # 1400250c6
    vpmaddwd	ymm9, ymm9, ymm11 # 1400250cd
    vpaddd	ymm9, ymm10, ymm9 # 1400250d2
    vpaddd	ymm7, ymm9, ymm7 # 1400250d7
    add	r9, 0x10 # 1400250db
    cmp	r9, 0x40 # 1400250df
    jne .Lloop # 1400250e3
    vmovdqu	xmm9, xmmword ptr [rax + r9] # 140024fa0
    vinserti128	ymm10, ymm9, xmmword ptr [rbp + r9], 0x1 # 140024fa6
    vpsrlw	ymm9, ymm10, 0xc # 140024fae
    vpsrlw	ymm12, ymm10, 0x8 # 140024fb4
    vpsrlw	ymm11, ymm10, 0x4 # 140024fba
    lea	r8, [rcx + r9] # 140024fc0
    vpbroadcastd	ymm13, dword ptr [rcx + r9] # 140024fc4
    vpand	ymm10, ymm10, ymm0 # 140024fca
    vpmaddwd	ymm13, ymm10, ymm13 # 140024fce
    vpaddd	ymm8, ymm13, ymm8 # 140024fd3
    vpbroadcastd	ymm13, dword ptr [rcx + r9 + 0x4] # 140024fd8
    vpand	ymm11, ymm11, ymm0 # 140024fdf
    vpmaddwd	ymm13, ymm11, ymm13 # 140024fe3
    vpbroadcastd	ymm14, dword ptr [rcx + r9 + 0x8] # 140024fe8
    vpaddd	ymm8, ymm8, ymm13 # 140024fef
    vpand	ymm12, ymm12, ymm0 # 140024ff4
    vpbroadcastd	ymm13, dword ptr [rcx + r9 + 0xc] # 140024ff8
    vpmaddwd	ymm14, ymm12, ymm14 # 140024fff
    vpmaddwd	ymm13, ymm9, ymm13 # 140025004
    vpaddd	ymm13, ymm14, ymm13 # 140025009
    vpaddd	ymm8, ymm8, ymm13 # 14002500e
    lea	rsi, [r8 + r10] # 140025013
    vpbroadcastd	ymm13, dword ptr [r10 + r8] # 140025017
    vpmaddwd	ymm13, ymm10, ymm13 # 14002501d
    vpaddd	ymm6, ymm13, ymm6 # 140025022
    vpbroadcastd	ymm13, dword ptr [r10 + r8 + 0x4] # 140025026
    vpmaddwd	ymm13, ymm11, ymm13 # 14002502d
    vpaddd	ymm6, ymm13, ymm6 # 140025032
    vpbroadcastd	ymm13, dword ptr [r10 + r8 + 0x8] # 140025036
    vpmaddwd	ymm13, ymm12, ymm13 # 14002503d
    vpbroadcastd	ymm14, dword ptr [r10 + r8 + 0xc] # 140025042
    vpmaddwd	ymm14, ymm9, ymm14 # 140025049
    vpaddd	ymm13, ymm13, ymm14 # 14002504e
    vpaddd	ymm6, ymm13, ymm6 # 140025053
    lea	r8, [rsi + r10] # 140025057
    vpbroadcastd	ymm13, dword ptr [r10 + rsi] # 14002505b
    vpmaddwd	ymm13, ymm10, ymm13 # 140025061
    vpaddd	ymm5, ymm13, ymm5 # 140025066
    vpbroadcastd	ymm13, dword ptr [r10 + rsi + 0x4] # 14002506a
    vpmaddwd	ymm13, ymm11, ymm13 # 140025071
    vpaddd	ymm5, ymm13, ymm5 # 140025076
    vpbroadcastd	ymm13, dword ptr [r10 + rsi + 0x8] # 14002507a
    vpmaddwd	ymm13, ymm12, ymm13 # 140025081
    vpbroadcastd	ymm14, dword ptr [r10 + rsi + 0xc] # 140025086
    vpmaddwd	ymm14, ymm9, ymm14 # 14002508d
    vpaddd	ymm13, ymm13, ymm14 # 140025092
    vpaddd	ymm5, ymm13, ymm5 # 140025097
    vpbroadcastd	ymm13, dword ptr [r10 + r8] # 14002509b
    vpmaddwd	ymm10, ymm10, ymm13 # 1400250a1
    vpaddd	ymm7, ymm10, ymm7 # 1400250a6
    vpbroadcastd	ymm10, dword ptr [r10 + r8 + 0x4] # 1400250aa
    vpmaddwd	ymm10, ymm11, ymm10 # 1400250b1
    vpaddd	ymm7, ymm10, ymm7 # 1400250b6
    vpbroadcastd	ymm10, dword ptr [r10 + r8 + 0x8] # 1400250ba
    vpmaddwd	ymm10, ymm12, ymm10 # 1400250c1
    vpbroadcastd	ymm11, dword ptr [r10 + r8 + 0xc] # 1400250c6
    vpmaddwd	ymm9, ymm9, ymm11 # 1400250cd
    vpaddd	ymm9, ymm10, ymm9 # 1400250d2
    vpaddd	ymm7, ymm9, ymm7 # 1400250d7
    add	r9, 0x10 # 1400250db
    cmp	r9, 0x40 # 1400250df
    jne .Lloop # 1400250e3
    vmovdqu	xmm9, xmmword ptr [rax + r9] # 140024fa0
    vinserti128	ymm10, ymm9, xmmword ptr [rbp + r9], 0x1 # 140024fa6
    vpsrlw	ymm9, ymm10, 0xc # 140024fae
    vpsrlw	ymm12, ymm10, 0x8 # 140024fb4
    vpsrlw	ymm11, ymm10, 0x4 # 140024fba
    lea	r8, [rcx + r9] # 140024fc0
    vpbroadcastd	ymm13, dword ptr [rcx + r9] # 140024fc4
    vpand	ymm10, ymm10, ymm0 # 140024fca
    vpmaddwd	ymm13, ymm10, ymm13 # 140024fce
    vpaddd	ymm8, ymm13, ymm8 # 140024fd3
    vpbroadcastd	ymm13, dword ptr [rcx + r9 + 0x4] # 140024fd8
    vpand	ymm11, ymm11, ymm0 # 140024fdf
    vpmaddwd	ymm13, ymm11, ymm13 # 140024fe3
    vpbroadcastd	ymm14, dword ptr [rcx + r9 + 0x8] # 140024fe8
    vpaddd	ymm8, ymm8, ymm13 # 140024fef
    vpand	ymm12, ymm12, ymm0 # 140024ff4
    vpbroadcastd	ymm13, dword ptr [rcx + r9 + 0xc] # 140024ff8
    vpmaddwd	ymm14, ymm12, ymm14 # 140024fff
    vpmaddwd	ymm13, ymm9, ymm13 # 140025004
    vpaddd	ymm13, ymm14, ymm13 # 140025009
    vpaddd	ymm8, ymm8, ymm13 # 14002500e
    lea	rsi, [r8 + r10] # 140025013
    vpbroadcastd	ymm13, dword ptr [r10 + r8] # 140025017
    vpmaddwd	ymm13, ymm10, ymm13 # 14002501d
    vpaddd	ymm6, ymm13, ymm6 # 140025022
    vpbroadcastd	ymm13, dword ptr [r10 + r8 + 0x4] # 140025026
    vpmaddwd	ymm13, ymm11, ymm13 # 14002502d
    vpaddd	ymm6, ymm13, ymm6 # 140025032
    vpbroadcastd	ymm13, dword ptr [r10 + r8 + 0x8] # 140025036
    vpmaddwd	ymm13, ymm12, ymm13 # 14002503d
    vpbroadcastd	ymm14, dword ptr [r10 + r8 + 0xc] # 140025042
    vpmaddwd	ymm14, ymm9, ymm14 # 140025049
    vpaddd	ymm13, ymm13, ymm14 # 14002504e
    vpaddd	ymm6, ymm13, ymm6 # 140025053
    lea	r8, [rsi + r10] # 140025057
    vpbroadcastd	ymm13, dword ptr [r10 + rsi] # 14002505b
    vpmaddwd	ymm13, ymm10, ymm13 # 140025061
    vpaddd	ymm5, ymm13, ymm5 # 140025066
    vpbroadcastd	ymm13, dword ptr [r10 + rsi + 0x4] # 14002506a
    vpmaddwd	ymm13, ymm11, ymm13 # 140025071
    vpaddd	ymm5, ymm13, ymm5 # 140025076
    vpbroadcastd	ymm13, dword ptr [r10 + rsi + 0x8] # 14002507a
    vpmaddwd	ymm13, ymm12, ymm13 # 140025081
    vpbroadcastd	ymm14, dword ptr [r10 + rsi + 0xc] # 140025086
    vpmaddwd	ymm14, ymm9, ymm14 # 14002508d
    vpaddd	ymm13, ymm13, ymm14 # 140025092
    vpaddd	ymm5, ymm13, ymm5 # 140025097
    vpbroadcastd	ymm13, dword ptr [r10 + r8] # 14002509b
    vpmaddwd	ymm10, ymm10, ymm13 # 1400250a1
    vpaddd	ymm7, ymm10, ymm7 # 1400250a6
    vpbroadcastd	ymm10, dword ptr [r10 + r8 + 0x4] # 1400250aa
    vpmaddwd	ymm10, ymm11, ymm10 # 1400250b1
    vpaddd	ymm7, ymm10, ymm7 # 1400250b6
    vpbroadcastd	ymm10, dword ptr [r10 + r8 + 0x8] # 1400250ba
    vpmaddwd	ymm10, ymm12, ymm10 # 1400250c1
    vpbroadcastd	ymm11, dword ptr [r10 + r8 + 0xc] # 1400250c6
    vpmaddwd	ymm9, ymm9, ymm11 # 1400250cd
    vpaddd	ymm9, ymm10, ymm9 # 1400250d2
    vpaddd	ymm7, ymm9, ymm7 # 1400250d7
    add	r9, 0x10 # 1400250db
    cmp	r9, 0x40 # 1400250df
    jne .Lloop # 1400250e3
    vmovdqu	xmm9, xmmword ptr [rax + r9] # 140024fa0
    vinserti128	ymm10, ymm9, xmmword ptr [rbp + r9], 0x1 # 140024fa6
    vpsrlw	ymm9, ymm10, 0xc # 140024fae
    vpsrlw	ymm12, ymm10, 0x8 # 140024fb4
    vpsrlw	ymm11, ymm10, 0x4 # 140024fba
    lea	r8, [rcx + r9] # 140024fc0
    vpbroadcastd	ymm13, dword ptr [rcx + r9] # 140024fc4
    vpand	ymm10, ymm10, ymm0 # 140024fca
    vpmaddwd	ymm13, ymm10, ymm13 # 140024fce
    vpaddd	ymm8, ymm13, ymm8 # 140024fd3
    vpbroadcastd	ymm13, dword ptr [rcx + r9 + 0x4] # 140024fd8
    vpand	ymm11, ymm11, ymm0 # 140024fdf
    vpmaddwd	ymm13, ymm11, ymm13 # 140024fe3
    vpbroadcastd	ymm14, dword ptr [rcx + r9 + 0x8] # 140024fe8
    vpaddd	ymm8, ymm8, ymm13 # 140024fef
    vpand	ymm12, ymm12, ymm0 # 140024ff4
    vpbroadcastd	ymm13, dword ptr [rcx + r9 + 0xc] # 140024ff8
    vpmaddwd	ymm14, ymm12, ymm14 # 140024fff
    vpmaddwd	ymm13, ymm9, ymm13 # 140025004
    vpaddd	ymm13, ymm14, ymm13 # 140025009
    vpaddd	ymm8, ymm8, ymm13 # 14002500e
    lea	rsi, [r8 + r10] # 140025013
    vpbroadcastd	ymm13, dword ptr [r10 + r8] # 140025017
    vpmaddwd	ymm13, ymm10, ymm13 # 14002501d
    vpaddd	ymm6, ymm13, ymm6 # 140025022
    vpbroadcastd	ymm13, dword ptr [r10 + r8 + 0x4] # 140025026
    vpmaddwd	ymm13, ymm11, ymm13 # 14002502d
    vpaddd	ymm6, ymm13, ymm6 # 140025032
    vpbroadcastd	ymm13, dword ptr [r10 + r8 + 0x8] # 140025036
    vpmaddwd	ymm13, ymm12, ymm13 # 14002503d
    vpbroadcastd	ymm14, dword ptr [r10 + r8 + 0xc] # 140025042
    vpmaddwd	ymm14, ymm9, ymm14 # 140025049
    vpaddd	ymm13, ymm13, ymm14 # 14002504e
    vpaddd	ymm6, ymm13, ymm6 # 140025053
    lea	r8, [rsi + r10] # 140025057
    vpbroadcastd	ymm13, dword ptr [r10 + rsi] # 14002505b
    vpmaddwd	ymm13, ymm10, ymm13 # 140025061
    vpaddd	ymm5, ymm13, ymm5 # 140025066
    vpbroadcastd	ymm13, dword ptr [r10 + rsi + 0x4] # 14002506a
    vpmaddwd	ymm13, ymm11, ymm13 # 140025071
    vpaddd	ymm5, ymm13, ymm5 # 140025076
    vpbroadcastd	ymm13, dword ptr [r10 + rsi + 0x8] # 14002507a
    vpmaddwd	ymm13, ymm12, ymm13 # 140025081
    vpbroadcastd	ymm14, dword ptr [r10 + rsi + 0xc] # 140025086
    vpmaddwd	ymm14, ymm9, ymm14 # 14002508d
    vpaddd	ymm13, ymm13, ymm14 # 140025092
    vpaddd	ymm5, ymm13, ymm5 # 140025097
    vpbroadcastd	ymm13, dword ptr [r10 + r8] # 14002509b
    vpmaddwd	ymm10, ymm10, ymm13 # 1400250a1
    vpaddd	ymm7, ymm10, ymm7 # 1400250a6
    vpbroadcastd	ymm10, dword ptr [r10 + r8 + 0x4] # 1400250aa
    vpmaddwd	ymm10, ymm11, ymm10 # 1400250b1
    vpaddd	ymm7, ymm10, ymm7 # 1400250b6
    vpbroadcastd	ymm10, dword ptr [r10 + r8 + 0x8] # 1400250ba
    vpmaddwd	ymm10, ymm12, ymm10 # 1400250c1
    vpbroadcastd	ymm11, dword ptr [r10 + r8 + 0xc] # 1400250c6
    vpmaddwd	ymm9, ymm9, ymm11 # 1400250cd
    vpaddd	ymm9, ymm10, ymm9 # 1400250d2
    vpaddd	ymm7, ymm9, ymm7 # 1400250d7
    add	r9, 0x10 # 1400250db
    cmp	r9, 0x40 # 1400250df
    jne .Lloop # 1400250e3
    cmp	rdi, 0x50 # 1400250e9
    jne .Lloop # 1400250ed
    vmovdqu	xmm9, xmmword ptr [rbx + 0x40] # 1400250ef
    mov	r8, qword ptr [rsp + 0xd0] # 1400250f4
    vinserti128	ymm9, ymm9, xmmword ptr [rbx + r8 + 0x40], 0x1 # 1400250fc
    jmp .Lloop # 140025104
    mov	r8, qword ptr [rsp + 0x110] # 140025134
    vbroadcastss	ymm10, dword ptr [r8 + 0x44] # 14002513c
    vcvtdq2ps	ymm8, ymm8 # 140025142
    vmulps	ymm8, ymm10, ymm8 # 140025147
    vmulps	ymm8, ymm9, ymm8 # 14002514c
    vaddps	ymm4, ymm8, ymm4 # 140025151
    mov	r8, qword ptr [rsp + 0x130] # 140025155
    vbroadcastss	ymm8, dword ptr [r8 + 0x44] # 14002515d
    vcvtdq2ps	ymm6, ymm6 # 140025163
    vmulps	ymm6, ymm8, ymm6 # 140025167
    vmulps	ymm6, ymm9, ymm6 # 14002516b
    vbroadcastss	ymm8, dword ptr [r11 + 0x44] # 14002516f
    vaddps	ymm3, ymm3, ymm6 # 140025175
    vcvtdq2ps	ymm5, ymm5 # 140025179
    vmulps	ymm5, ymm8, ymm5 # 14002517d
    vmulps	ymm5, ymm9, ymm5 # 140025181
    vaddps	ymm2, ymm2, ymm5 # 140025185
    vbroadcastss	ymm5, dword ptr [r12 + 0x44] # 140025189
    vcvtdq2ps	ymm6, ymm7 # 140025190
    vmulps	ymm5, ymm5, ymm6 # 140025194
    vmulps	ymm5, ymm9, ymm5 # 140025198
    vaddps	ymm1, ymm1, ymm5 # 14002519c
    cmp	r15, r14 # 1400251a0
    je .Lloop # 1400251a3
    mov	r12, r14 # 1400251a5
    lea	r9, [r15 + 0x1] # 1400251a8
    add	rcx, 0x48 # 1400251ac
    add	rbp, rdi # 1400251b0
    add	rax, rdi # 1400251b3
    mov	rbx, r15 # 1400251b6
    cmp	r15, rdx # 1400251b9
    jne .Lloop # 1400251bc
