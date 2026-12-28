.intel_syntax noprefix
.Lstart:
movups	xmm1, xmmword ptr [r13]
movups	xmm12, xmmword ptr [r13 + 0x10]
movups	xmm2, xmmword ptr [r13 + 0x20]
movups	xmm3, xmmword ptr [r13 + 0x30]
movaps	xmm0, xmm3
movlhps	xmm0, xmm2
movaps	xmm13, xmm1
unpcklps	xmm13, xmm12
shufps	xmm13, xmm0, 0x24
movaps	xmm0, xmm2
unpcklps	xmm0, xmm3
movaps	xmm4, xmm12
shufps	xmm4, xmm1, 0x11
shufps	xmm4, xmm0, 0xe2
movaps	xmm11, xmm4
movaps	xmm5, xmm3
unpckhpd	xmm5, xmm2
movaps	xmm0, xmm13
xorps	xmm0, xmm10
movaps	xmm15, xmmword ptr [rip + 0x5a44c]
minps	xmm0, xmm15
movaps	xmm8, xmm0
movaps	xmm4, xmmword ptr [rip + 0x5a44d]
mulps	xmm8, xmm4
movaps	xmm4, xmm0
xorps	xmm6, xmm6
cmpltps	xmm4, xmm6
movaps	xmm10, xmmword ptr [rip + 0x5a447]
andps	xmm10, xmm4
movaps	xmm6, xmmword ptr [rip + 0x5a32c]
andnps	xmm4, xmm6
orps	xmm4, xmm10
addps	xmm4, xmm8
movaps	xmm8, xmm4
shufps	xmm8, xmm4, 0xff
cvttss2si	edx, xmm8
movss	xmm6, dword ptr [rip + 0x5a243]
ucomiss	xmm8, xmm6
movaps	xmm10, xmm1
cmova	edx, ebp
unpckhps	xmm10, xmm12
shufps	xmm10, xmm5, 0x24
movaps	xmm14, xmm10
ucomiss	xmm8, xmm8
cmovp	edx, r14d
movaps	xmm5, xmm4
unpckhpd	xmm5, xmm4
cvttss2si	eax, xmm5
ucomiss	xmm5, xmm6
movd	xmm10, edx
cmova	eax, ebp
ucomiss	xmm5, xmm5
cmovp	eax, r14d
cvttss2si	edx, xmm4
ucomiss	xmm4, xmm6
unpckhps	xmm2, xmm3
cmova	edx, ebp
shufps	xmm12, xmm1, 0x33
shufps	xmm12, xmm2, 0xe2
ucomiss	xmm4, xmm4
movd	xmm1, eax
cmovp	edx, r14d
shufps	xmm4, xmm4, 0x55
cvttss2si	eax, xmm4
ucomiss	xmm4, xmm6
movaps	xmm7, xmm15
cmova	eax, ebp
cmpltps	xmm7, xmm13
punpckldq	xmm1, xmm10
ucomiss	xmm4, xmm4
movd	xmm2, edx
cmovp	eax, r14d
movd	xmm3, eax
punpckldq	xmm2, xmm3
punpcklqdq	xmm2, xmm1
cvtdq2ps	xmm3, xmm2
movaps	xmm1, xmm3
movaps	xmm8, xmmword ptr [rip + 0x5a38b]
mulps	xmm1, xmm8
subps	xmm0, xmm1
movaps	xmm1, xmmword ptr [rip + 0x5a38d]
mulps	xmm3, xmm1
addps	xmm3, xmm0
pslld	xmm2, 0x17
movdqa	xmm9, xmmword ptr [rip + 0x5a389]
paddd	xmm2, xmm9
movaps	xmmword ptr [rsp + 0xa0], xmm11
movaps	xmm1, xmm11
xorps	xmm1, xmmword ptr [rip + 0x5a220]
minps	xmm1, xmm15
movaps	xmm4, xmm1
mulps	xmm4, xmmword ptr [rip + 0x5a322]
movaps	xmm0, xmm1
xorps	xmm5, xmm5
cmpltps	xmm0, xmm5
movaps	xmm8, xmmword ptr [rip + 0x5a320]
movaps	xmm5, xmm8
andps	xmm5, xmm0
andnps	xmm0, xmmword ptr [rip + 0x5a202]
orps	xmm0, xmm5
addps	xmm0, xmm4
movaps	xmm4, xmm0
shufps	xmm4, xmm0, 0xff
cvttss2si	eax, xmm4
ucomiss	xmm4, xmm6
movaps	xmm10, xmm7
cmova	eax, ebp
andnps	xmm10, xmm3
andnps	xmm7, xmm2
movaps	xmmword ptr [rsp + 0x90], xmm7
ucomiss	xmm4, xmm4
cmovp	eax, r14d
movaps	xmm2, xmm0
unpckhpd	xmm2, xmm0
cvttss2si	edx, xmm2
ucomiss	xmm2, xmm6
movd	xmm3, eax
cmova	edx, ebp
ucomiss	xmm2, xmm2
cmovp	edx, r14d
cvttss2si	eax, xmm0
ucomiss	xmm0, xmm6
movaps	xmm2, xmm15
cmova	eax, ebp
cmpltps	xmm2, xmm11
movd	xmm4, edx
ucomiss	xmm0, xmm0
punpckldq	xmm4, xmm3
cmovp	eax, r14d
shufps	xmm0, xmm0, 0x55
cvttss2si	edx, xmm0
ucomiss	xmm0, xmm6
movd	xmm3, eax
cmova	edx, ebp
ucomiss	xmm0, xmm0
cmovp	edx, r14d
movd	xmm0, edx
punpckldq	xmm3, xmm0
punpcklqdq	xmm3, xmm4
cvtdq2ps	xmm4, xmm3
movaps	xmm11, xmm4
mulps	xmm11, xmmword ptr [rip + 0x5a27f]
movaps	xmm0, xmm14
movaps	xmm7, xmm14
movaps	xmmword ptr [rsp + 0x70], xmm14
xorps	xmm0, xmmword ptr [rip + 0x5a13a]
minps	xmm0, xmm15
movaps	xmm5, xmm0
xorps	xmm14, xmm14
cmpltps	xmm5, xmm14
movaps	xmm14, xmm8
andps	xmm14, xmm5
movaps	xmm8, xmmword ptr [rip + 0x5a12a]
andnps	xmm5, xmm8
orps	xmm5, xmm14
movaps	xmm14, xmm0
mulps	xmm14, xmmword ptr [rip + 0x5a216]
addps	xmm5, xmm14
movaps	xmm14, xmm5
shufps	xmm14, xmm5, 0xff
cvttss2si	eax, xmm14
ucomiss	xmm14, xmm6
subps	xmm1, xmm11
cmova	eax, ebp
movaps	xmm8, xmmword ptr [rip + 0x5a221]
mulps	xmm4, xmm8
addps	xmm4, xmm1
ucomiss	xmm14, xmm14
cmovp	eax, r14d
movaps	xmm1, xmm5
unpckhpd	xmm1, xmm5
cvttss2si	edx, xmm1
ucomiss	xmm1, xmm6
movd	xmm11, eax
cmova	edx, ebp
ucomiss	xmm1, xmm1
cmovp	edx, r14d
cvttss2si	eax, xmm5
ucomiss	xmm5, xmm6
pslld	xmm3, 0x17
cmova	eax, ebp
paddd	xmm3, xmm9
movaps	xmm1, xmm2
ucomiss	xmm5, xmm5
movd	xmm15, edx
cmovp	eax, r14d
shufps	xmm5, xmm5, 0x55
cvttss2si	edx, xmm5
ucomiss	xmm5, xmm6
andnps	xmm1, xmm4
cmova	edx, ebp
andnps	xmm2, xmm3
movaps	xmmword ptr [rsp + 0x80], xmm2
punpckldq	xmm15, xmm11
ucomiss	xmm5, xmm5
movd	xmm14, eax
cmovp	edx, r14d
movd	xmm3, edx
punpckldq	xmm14, xmm3
punpcklqdq	xmm14, xmm15
cvtdq2ps	xmm11, xmm14
movaps	xmm3, xmm11
mulps	xmm3, xmmword ptr [rip + 0x5a178]
subps	xmm0, xmm3
movaps	xmm15, xmm12
xorps	xmm15, xmmword ptr [rip + 0x5a039]
movaps	xmm4, xmmword ptr [rip + 0x5a132]
minps	xmm15, xmm4
movaps	xmm5, xmm15
xorps	xmm2, xmm2
cmpltps	xmm5, xmm2
movaps	xmm3, xmmword ptr [rip + 0x5a13c]
andps	xmm3, xmm5
andnps	xmm5, xmmword ptr [rip + 0x5a022]
orps	xmm5, xmm3
movaps	xmm3, xmm15
mulps	xmm3, xmmword ptr [rip + 0x5a114]
addps	xmm5, xmm3
movaps	xmm3, xmm5
shufps	xmm3, xmm5, 0xff
cvttss2si	eax, xmm3
ucomiss	xmm3, xmm6
mulps	xmm11, xmm8
cmova	eax, ebp
addps	xmm11, xmm0
movaps	xmm2, xmm4
ucomiss	xmm3, xmm3
cmovp	eax, r14d
movaps	xmm0, xmm5
unpckhpd	xmm0, xmm5
cvttss2si	edx, xmm0
ucomiss	xmm0, xmm6
cmpltps	xmm2, xmm7
cmova	edx, ebp
pslld	xmm14, 0x17
ucomiss	xmm0, xmm0
movaps	xmm3, xmm2
andnps	xmm3, xmm11
movd	xmm0, eax
cmovp	edx, r14d
cvttss2si	eax, xmm5
ucomiss	xmm5, xmm6
paddd	xmm14, xmm9
cmova	eax, ebp
andnps	xmm2, xmm14
movd	xmm11, edx
ucomiss	xmm5, xmm5
punpckldq	xmm11, xmm0
cmovp	eax, r14d
shufps	xmm5, xmm5, 0x55
cvttss2si	edx, xmm5
ucomiss	xmm5, xmm6
movd	xmm14, eax
cmova	edx, ebp
ucomiss	xmm5, xmm5
cmovp	edx, r14d
movd	xmm0, edx
punpckldq	xmm14, xmm0
punpcklqdq	xmm14, xmm11
cvtdq2ps	xmm11, xmm14
movaps	xmm0, xmm11
mulps	xmm0, xmmword ptr [rip + 0x5a086]
subps	xmm15, xmm0
cmpltps	xmm4, xmm12
mulps	xmm11, xmm8
addps	xmm11, xmm15
movaps	xmm15, xmmword ptr [rip + 0x5a09d]
movaps	xmm7, xmmword ptr [rip + 0x5a0a6]
movaps	xmm5, xmm4
andnps	xmm5, xmm11
movaps	xmm11, xmmword ptr [rip + 0x5a0a7]
pslld	xmm14, 0x17
paddd	xmm14, xmm9
andnps	xmm4, xmm14
movaps	xmm14, xmm10
divps	xmm14, xmm15
addps	xmm14, xmm7
mulps	xmm14, xmm10
addps	xmm14, xmm11
mulps	xmm14, xmm10
movaps	xmm11, xmmword ptr [rip + 0x5a088]
addps	xmm14, xmm11
mulps	xmm14, xmm10
movaps	xmm0, xmmword ptr [rip + 0x5a089]
addps	xmm14, xmm0
mulps	xmm14, xmm10
movaps	xmm6, xmmword ptr [rip + 0x59eea]
addps	xmm14, xmm6
mulps	xmm14, xmm10
addps	xmm14, xmm9
mulps	xmm14, xmm10
addps	xmm14, xmm9
mulps	xmm14, xmmword ptr [rsp + 0x90]
movaps	xmm8, xmm1
divps	xmm8, xmm15
addps	xmm8, xmm7
mulps	xmm8, xmm1
movaps	xmm10, xmmword ptr [rip + 0x5a025]
addps	xmm8, xmm10
mulps	xmm8, xmm1
addps	xmm8, xmm11
mulps	xmm8, xmm1
addps	xmm8, xmm0
mulps	xmm8, xmm1
addps	xmm8, xmm6
mulps	xmm8, xmm1
addps	xmm8, xmm9
mulps	xmm8, xmm1
addps	xmm8, xmm9
mulps	xmm8, xmmword ptr [rsp + 0x80]
movaps	xmm1, xmm3
divps	xmm1, xmm15
addps	xmm1, xmm7
mulps	xmm1, xmm3
addps	xmm1, xmm10
mulps	xmm1, xmm3
addps	xmm1, xmm11
mulps	xmm1, xmm3
addps	xmm1, xmm0
mulps	xmm1, xmm3
addps	xmm1, xmm6
mulps	xmm1, xmm3
addps	xmm1, xmm9
mulps	xmm1, xmm3
addps	xmm1, xmm9
mulps	xmm1, xmm2
movaps	xmm2, xmm5
divps	xmm2, xmm15
addps	xmm2, xmm7
mulps	xmm2, xmm5
addps	xmm2, xmm10
mulps	xmm2, xmm5
addps	xmm2, xmm11
mulps	xmm2, xmm5
addps	xmm2, xmm0
mulps	xmm2, xmm5
addps	xmm2, xmm6
mulps	xmm2, xmm5
addps	xmm2, xmm9
mulps	xmm2, xmm5
addps	xmm2, xmm9
mulps	xmm2, xmm4
addps	xmm14, xmm9
divps	xmm13, xmm14
addps	xmm8, xmm9
movaps	xmm4, xmmword ptr [rsp + 0xa0]
divps	xmm4, xmm8
addps	xmm1, xmm9
movaps	xmm3, xmmword ptr [rsp + 0x70]
divps	xmm3, xmm1
addps	xmm2, xmm9
movaps	xmm10, xmmword ptr [rip + 0x59dd6]
divps	xmm12, xmm2
movaps	xmm0, xmm3
unpcklps	xmm0, xmm12
movaps	xmm1, xmm4
shufps	xmm1, xmm13, 0x11
shufps	xmm1, xmm0, 0xe2
movaps	xmm0, xmm12
movlhps	xmm0, xmm3
movaps	xmm2, xmm13
unpcklps	xmm2, xmm4
shufps	xmm2, xmm0, 0x24
movaps	xmm0, xmm3
movaps	xmm5, xmm3
unpckhps	xmm0, xmm12
movaps	xmm3, xmm4
shufps	xmm3, xmm13, 0x33
shufps	xmm3, xmm0, 0xe2
unpckhpd	xmm12, xmm5
unpckhps	xmm13, xmm4
shufps	xmm13, xmm12, 0x24
movups	xmmword ptr [r13 + 0x20], xmm13
movups	xmmword ptr [r13 + 0x30], xmm3
movups	xmmword ptr [r13], xmm2
movups	xmmword ptr [r13 + 0x10], xmm1
add	r13, 0x40
add	r12, -0x4
jne .Lstart
