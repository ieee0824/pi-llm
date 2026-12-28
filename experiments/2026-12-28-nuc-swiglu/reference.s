.intel_syntax noprefix
.Lstart:
movss	xmm0, dword ptr [rcx + r9 + 0x30]
movss	xmm1, dword ptr [rcx + r9 + 0x20]
unpcklps	xmm1, xmm0
movss	xmm0, dword ptr [rcx + r9 + 0x10]
movss	xmm2, dword ptr [rcx + r9]
unpcklps	xmm2, xmm0
movlhps	xmm2, xmm1
movaps	xmm0, xmm2
movaps	xmm7, xmm2
movaps	xmmword ptr [rsp + 0x10], xmm2
movaps	xmm14, xmmword ptr [rip]
xorps	xmm0, xmm14
movaps	xmm12, xmmword ptr [rip]
minps	xmm0, xmm12
movaps	xmm1, xmm0
movaps	xmm8, xmmword ptr [rip]
mulps	xmm1, xmm8
movaps	xmm3, xmm0
xorps	xmm2, xmm2
cmpltps	xmm3, xmm2
movaps	xmm11, xmmword ptr [rip]
movaps	xmm2, xmm11
andps	xmm2, xmm3
movaps	xmm10, xmmword ptr [rip]
andnps	xmm3, xmm10
orps	xmm3, xmm2
addps	xmm3, xmm1
movaps	xmm4, xmm3
shufps	xmm4, xmm3, 0xff
cvttss2si	r10d, xmm4
movss	xmm9, dword ptr [rip]
ucomiss	xmm4, xmm9
cmova	r10d, r8d
movss	xmm2, dword ptr [rcx + r9 + 0x4]
movss	xmm1, dword ptr [rcx + r9 + 0x8]
movaps	xmmword ptr [rsp], xmm1
ucomiss	xmm4, xmm4
cmovp	r10d, eax
movaps	xmm4, xmm3
unpckhpd	xmm4, xmm3
cvttss2si	r11d, xmm4
ucomiss	xmm4, xmm9
movd	xmm5, r10d
cmova	r11d, r8d
ucomiss	xmm4, xmm4
cmovp	r11d, eax
cvttss2si	r10d, xmm3
ucomiss	xmm3, xmm9
movss	xmm6, dword ptr [rcx + r9 + 0xc]
cmova	r10d, r8d
movaps	xmm1, xmm12
cmpltps	xmm1, xmm7
ucomiss	xmm3, xmm3
movd	xmm4, r11d
cmovp	r10d, eax
shufps	xmm3, xmm3, 0x55
cvttss2si	r11d, xmm3
ucomiss	xmm3, xmm9
punpckldq	xmm4, xmm5
cmova	r11d, r8d
ucomiss	xmm3, xmm3
cmovp	r11d, eax
movd	xmm3, r10d
movd	xmm5, r11d
punpckldq	xmm3, xmm5
punpcklqdq	xmm3, xmm4
cvtdq2ps	xmm4, xmm3
movaps	xmm5, xmm4
movaps	xmm7, xmmword ptr [rip]
mulps	xmm5, xmm7
subps	xmm0, xmm5
movaps	xmm15, xmmword ptr [rip]
mulps	xmm4, xmm15
addps	xmm4, xmm0
pslld	xmm3, 0x17
movdqa	xmm13, xmmword ptr [rip]
paddd	xmm3, xmm13
movss	xmm0, dword ptr [rcx + r9 + 0x34]
movss	xmm5, dword ptr [rcx + r9 + 0x24]
unpcklps	xmm5, xmm0
movss	xmm0, dword ptr [rcx + r9 + 0x14]
unpcklps	xmm2, xmm0
movlhps	xmm2, xmm5
movaps	xmm5, xmm2
movaps	xmmword ptr [rsp + 0x20], xmm2
xorps	xmm5, xmm14
minps	xmm5, xmm12
movaps	xmm7, xmm5
mulps	xmm7, xmm8
movaps	xmm0, xmm5
xorps	xmm8, xmm8
cmpltps	xmm0, xmm8
andps	xmm11, xmm0
movaps	xmm13, xmm10
andnps	xmm0, xmm10
orps	xmm0, xmm11
addps	xmm0, xmm7
movaps	xmm8, xmm0
shufps	xmm8, xmm0, 0xff
cvttss2si	r10d, xmm8
ucomiss	xmm8, xmm9
movaps	xmm7, xmm1
movaps	xmm10, xmm1
cmova	r10d, r8d
andnps	xmm10, xmm4
andnps	xmm7, xmm3
movaps	xmmword ptr [rsp + 0x40], xmm7
ucomiss	xmm8, xmm8
cmovp	r10d, eax
movaps	xmm3, xmm0
unpckhpd	xmm3, xmm0
cvttss2si	r11d, xmm3
ucomiss	xmm3, xmm9
movd	xmm4, r10d
cmova	r11d, r8d
ucomiss	xmm3, xmm3
cmovp	r11d, eax
cvttss2si	r10d, xmm0
ucomiss	xmm0, xmm9
movaps	xmm14, xmm12
cmova	r10d, r8d
cmpltps	xmm14, xmm2
movd	xmm3, r11d
ucomiss	xmm0, xmm0
punpckldq	xmm3, xmm4
cmovp	r10d, eax
shufps	xmm0, xmm0, 0x55
cvttss2si	r11d, xmm0
ucomiss	xmm0, xmm9
movd	xmm11, r10d
cmova	r11d, r8d
ucomiss	xmm0, xmm0
cmovp	r11d, eax
movd	xmm0, r11d
punpckldq	xmm11, xmm0
punpcklqdq	xmm11, xmm3
cvtdq2ps	xmm3, xmm11
movaps	xmm0, xmm3
movaps	xmm7, xmmword ptr [rip]
mulps	xmm0, xmm7
subps	xmm5, xmm0
movaps	xmm1, xmm15
mulps	xmm3, xmm15
movss	xmm0, dword ptr [rcx + r9 + 0x38]
movss	xmm4, dword ptr [rcx + r9 + 0x28]
unpcklps	xmm4, xmm0
movss	xmm0, dword ptr [rcx + r9 + 0x18]
movaps	xmm2, xmmword ptr [rsp]
unpcklps	xmm2, xmm0
movlhps	xmm2, xmm4
movaps	xmm0, xmm2
movaps	xmmword ptr [rsp], xmm2
xorps	xmm0, xmmword ptr [rip]
minps	xmm0, xmm12
movaps	xmm8, xmm0
mulps	xmm8, xmmword ptr [rip]
movaps	xmm4, xmm0
xorps	xmm12, xmm12
cmpltps	xmm4, xmm12
xorps	xmm15, xmm15
movaps	xmm12, xmmword ptr [rip]
andps	xmm12, xmm4
andnps	xmm4, xmm13
orps	xmm4, xmm12
addps	xmm4, xmm8
movaps	xmm8, xmm4
shufps	xmm8, xmm4, 0xff
cvttss2si	r10d, xmm8
ucomiss	xmm8, xmm9
addps	xmm3, xmm5
cmova	r10d, r8d
pslld	xmm11, 0x17
paddd	xmm11, xmmword ptr [rip]
ucomiss	xmm8, xmm8
cmovp	r10d, eax
movaps	xmm5, xmm4
unpckhpd	xmm5, xmm4
cvttss2si	r11d, xmm5
ucomiss	xmm5, xmm9
movd	xmm12, r10d
cmova	r11d, r8d
ucomiss	xmm5, xmm5
cmovp	r11d, eax
cvttss2si	r10d, xmm4
ucomiss	xmm4, xmm9
movaps	xmm8, xmm14
cmova	r10d, r8d
andnps	xmm8, xmm3
andnps	xmm14, xmm11
movaps	xmmword ptr [rsp + 0x30], xmm14
ucomiss	xmm4, xmm4
movd	xmm3, r11d
cmovp	r10d, eax
shufps	xmm4, xmm4, 0x55
cvttss2si	r11d, xmm4
ucomiss	xmm4, xmm9
punpckldq	xmm3, xmm12
cmova	r11d, r8d
ucomiss	xmm4, xmm4
cmovp	r11d, eax
movd	xmm12, r10d
movd	xmm4, r11d
punpckldq	xmm12, xmm4
punpcklqdq	xmm12, xmm3
cvtdq2ps	xmm14, xmm12
movaps	xmm3, xmm14
mulps	xmm3, xmm7
subps	xmm0, xmm3
movss	xmm3, dword ptr [rcx + r9 + 0x3c]
movss	xmm4, dword ptr [rcx + r9 + 0x2c]
unpcklps	xmm4, xmm3
movss	xmm3, dword ptr [rcx + r9 + 0x1c]
unpcklps	xmm6, xmm3
movlhps	xmm6, xmm4
movaps	xmm4, xmm6
xorps	xmm4, xmmword ptr [rip]
movaps	xmm11, xmmword ptr [rip]
minps	xmm4, xmm11
movaps	xmm3, xmm4
cmpltps	xmm3, xmm15
movaps	xmm5, xmmword ptr [rip]
andps	xmm5, xmm3
andnps	xmm3, xmm13
orps	xmm3, xmm5
movaps	xmm5, xmm4
mulps	xmm5, xmmword ptr [rip]
addps	xmm3, xmm5
movaps	xmm5, xmm3
shufps	xmm5, xmm3, 0xff
cvttss2si	r10d, xmm5
ucomiss	xmm5, xmm9
mulps	xmm14, xmm1
cmova	r10d, r8d
addps	xmm14, xmm0
movaps	xmm15, xmm11
ucomiss	xmm5, xmm5
cmovp	r10d, eax
movaps	xmm0, xmm3
unpckhpd	xmm0, xmm3
cvttss2si	r11d, xmm0
ucomiss	xmm0, xmm9
cmpltps	xmm15, xmm2
cmova	r11d, r8d
pslld	xmm12, 0x17
ucomiss	xmm0, xmm0
movaps	xmm5, xmm15
andnps	xmm5, xmm14
movd	xmm0, r10d
cmovp	r11d, eax
cvttss2si	r10d, xmm3
ucomiss	xmm3, xmm9
movdqa	xmm7, xmmword ptr [rip]
paddd	xmm12, xmm7
cmova	r10d, r8d
andnps	xmm15, xmm12
movd	xmm12, r11d
ucomiss	xmm3, xmm3
punpckldq	xmm12, xmm0
cmovp	r10d, eax
shufps	xmm3, xmm3, 0x55
cvttss2si	r11d, xmm3
ucomiss	xmm3, xmm9
movd	xmm0, r10d
cmova	r11d, r8d
ucomiss	xmm3, xmm3
cmovp	r11d, eax
movd	xmm3, r11d
punpckldq	xmm0, xmm3
punpcklqdq	xmm0, xmm12
cvtdq2ps	xmm3, xmm0
movaps	xmm12, xmm3
mulps	xmm12, xmmword ptr [rip]
subps	xmm4, xmm12
movaps	xmm14, xmm11
cmpltps	xmm14, xmm6
mulps	xmm3, xmm1
addps	xmm3, xmm4
movaps	xmm12, xmm14
andnps	xmm12, xmm3
pslld	xmm0, 0x17
paddd	xmm0, xmm7
andnps	xmm14, xmm0
movaps	xmm0, xmm10
movaps	xmm1, xmmword ptr [rip]
divps	xmm0, xmm1
movaps	xmm11, xmmword ptr [rip]
addps	xmm0, xmm11
mulps	xmm0, xmm10
movaps	xmm2, xmmword ptr [rip]
addps	xmm0, xmm2
mulps	xmm0, xmm10
movaps	xmm9, xmmword ptr [rip]
addps	xmm0, xmm9
mulps	xmm0, xmm10
movaps	xmm13, xmmword ptr [rip]
addps	xmm0, xmm13
mulps	xmm0, xmm10
movaps	xmm9, xmmword ptr [rip]
addps	xmm0, xmm9
mulps	xmm0, xmm10
addps	xmm0, xmm7
mulps	xmm0, xmm10
addps	xmm0, xmm7
mulps	xmm0, xmmword ptr [rsp + 0x40]
movaps	xmm3, xmm8
movaps	xmm10, xmm1
divps	xmm3, xmm1
addps	xmm3, xmm11
mulps	xmm3, xmm8
addps	xmm3, xmm2
mulps	xmm3, xmm8
movaps	xmm1, xmmword ptr [rip]
addps	xmm3, xmm1
mulps	xmm3, xmm8
addps	xmm3, xmm13
mulps	xmm3, xmm8
addps	xmm3, xmm9
mulps	xmm3, xmm8
addps	xmm3, xmm7
mulps	xmm3, xmm8
addps	xmm3, xmm7
mulps	xmm3, xmmword ptr [rsp + 0x30]
movaps	xmm4, xmm5
divps	xmm4, xmm10
addps	xmm4, xmm11
mulps	xmm4, xmm5
addps	xmm4, xmm2
mulps	xmm4, xmm5
addps	xmm4, xmm1
mulps	xmm4, xmm5
addps	xmm4, xmm13
mulps	xmm4, xmm5
addps	xmm4, xmm9
mulps	xmm4, xmm5
addps	xmm4, xmm7
mulps	xmm4, xmm5
addps	xmm4, xmm7
mulps	xmm4, xmm15
movaps	xmm5, xmm12
divps	xmm5, xmm10
addps	xmm5, xmm11
mulps	xmm5, xmm12
addps	xmm5, xmm2
mulps	xmm5, xmm12
addps	xmm5, xmm1
mulps	xmm5, xmm12
addps	xmm5, xmm13
mulps	xmm5, xmm12
addps	xmm5, xmm9
mulps	xmm5, xmm12
addps	xmm5, xmm7
mulps	xmm5, xmm12
addps	xmm5, xmm7
mulps	xmm5, xmm14
addps	xmm0, xmm7
movaps	xmm8, xmmword ptr [rsp + 0x10]
divps	xmm8, xmm0
addps	xmm3, xmm7
movaps	xmm1, xmmword ptr [rsp + 0x20]
divps	xmm1, xmm3
addps	xmm4, xmm7
movaps	xmm2, xmmword ptr [rsp]
divps	xmm2, xmm4
addps	xmm5, xmm7
divps	xmm6, xmm5
movaps	xmm0, xmm2
unpcklps	xmm0, xmm6
movaps	xmm3, xmm1
shufps	xmm3, xmm8, 0x11
shufps	xmm3, xmm0, 0xe2
movaps	xmm0, xmm6
movlhps	xmm0, xmm2
movaps	xmm4, xmm8
unpcklps	xmm4, xmm1
shufps	xmm4, xmm0, 0x24
movaps	xmm0, xmm2
unpckhps	xmm0, xmm6
movaps	xmm5, xmm1
shufps	xmm5, xmm8, 0x33
shufps	xmm5, xmm0, 0xe2
unpckhpd	xmm6, xmm2
movaps	xmm0, xmm8
unpckhps	xmm0, xmm1
shufps	xmm0, xmm6, 0x24
movups	xmmword ptr [rcx + r9 + 0x20], xmm0
movups	xmmword ptr [rcx + r9 + 0x30], xmm5
movups	xmmword ptr [rcx + r9], xmm4
movups	xmmword ptr [rcx + r9 + 0x10], xmm3
add	r9, 0x40
cmp	r9, 0xac00
jne .Lstart
