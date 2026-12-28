.intel_syntax noprefix
.Lstart:
movups	xmm5, xmmword ptr [rdi]
movups	xmm2, xmmword ptr [rdi + 0x10]
movups	xmm7, xmmword ptr [rdi + 0x20]
movups	xmm8, xmmword ptr [rdi + 0x30]
movaps	xmm0, xmm8
movlhps	xmm0, xmm7
movaps	xmm1, xmm5
unpcklps	xmm1, xmm2
shufps	xmm1, xmm0, 0x24
movaps	xmm0, xmm7
unpcklps	xmm0, xmm8
movaps	xmm3, xmm2
shufps	xmm3, xmm5, 0x11
shufps	xmm3, xmm0, 0xe2
movaps	xmm14, xmm3
movaps	xmm10, xmm8
unpckhpd	xmm10, xmm7
movaps	xmm0, xmm1
movaps	xmmword ptr [rsp + 0x10], xmm1
movaps	xmm15, xmmword ptr [rip + 0x530f0]
xorps	xmm0, xmm15
movaps	xmm13, xmmword ptr [rip + 0x532b4]
minps	xmm0, xmm13
movaps	xmm3, xmm0
movaps	xmm6, xmmword ptr [rip + 0x532b6]
mulps	xmm3, xmm6
movaps	xmm6, xmm0
xorps	xmm4, xmm4
cmpltps	xmm6, xmm4
movaps	xmm11, xmmword ptr [rip + 0x532b1]
andps	xmm11, xmm6
movaps	xmm12, xmmword ptr [rip + 0x530c5]
andnps	xmm6, xmm12
orps	xmm6, xmm11
addps	xmm6, xmm3
movaps	xmm11, xmm6
shufps	xmm11, xmm6, 0xff
cvttss2si	ebx, xmm11
movss	xmm9, dword ptr [rip + 0x52ffb]
ucomiss	xmm11, xmm9
movaps	xmm4, xmm5
cmova	ebx, r10d
unpckhps	xmm4, xmm2
shufps	xmm4, xmm10, 0x24
ucomiss	xmm11, xmm11
cmovp	ebx, r11d
movaps	xmm10, xmm6
unpckhpd	xmm10, xmm6
cvttss2si	ebp, xmm10
ucomiss	xmm10, xmm9
movd	xmm11, ebx
cmova	ebp, r10d
ucomiss	xmm10, xmm10
cmovp	ebp, r11d
cvttss2si	ebx, xmm6
ucomiss	xmm6, xmm9
unpckhps	xmm7, xmm8
cmova	ebx, r10d
shufps	xmm2, xmm5, 0x33
shufps	xmm2, xmm7, 0xe2
movaps	xmmword ptr [rsp], xmm2
ucomiss	xmm6, xmm6
movd	xmm7, ebp
cmovp	ebx, r11d
shufps	xmm6, xmm6, 0x55
cvttss2si	ebp, xmm6
ucomiss	xmm6, xmm9
movaps	xmm10, xmm13
movaps	xmm3, xmm13
cmova	ebp, r10d
cmpltps	xmm3, xmm1
punpckldq	xmm7, xmm11
ucomiss	xmm6, xmm6
movd	xmm5, ebx
cmovp	ebp, r11d
movd	xmm6, ebp
punpckldq	xmm5, xmm6
punpcklqdq	xmm5, xmm7
cvtdq2ps	xmm6, xmm5
movaps	xmm7, xmm6
movaps	xmm8, xmmword ptr [rip + 0x531e8]
mulps	xmm7, xmm8
subps	xmm0, xmm7
movaps	xmm7, xmmword ptr [rip + 0x531ea]
mulps	xmm6, xmm7
addps	xmm6, xmm0
pslld	xmm5, 0x17
movdqa	xmm13, xmmword ptr [rip + 0x531e6]
paddd	xmm5, xmm13
movaps	xmmword ptr [rsp + 0x30], xmm14
movaps	xmm8, xmm14
xorps	xmm8, xmm15
minps	xmm8, xmm10
movaps	xmm11, xmm10
movaps	xmm7, xmm8
mulps	xmm7, xmmword ptr [rip + 0x53180]
movaps	xmm0, xmm8
xorps	xmm10, xmm10
cmpltps	xmm0, xmm10
movaps	xmm2, xmmword ptr [rip + 0x5317c]
movaps	xmm10, xmm2
andps	xmm10, xmm0
movaps	xmm13, xmm12
andnps	xmm0, xmm12
orps	xmm0, xmm10
addps	xmm0, xmm7
movaps	xmm10, xmm0
shufps	xmm10, xmm0, 0xff
cvttss2si	ebx, xmm10
ucomiss	xmm10, xmm9
movaps	xmm7, xmm3
cmova	ebx, r10d
andnps	xmm7, xmm6
andnps	xmm3, xmm5
movaps	xmmword ptr [rsp + 0x20], xmm3
ucomiss	xmm10, xmm10
cmovp	ebx, r11d
movaps	xmm5, xmm0
unpckhpd	xmm5, xmm0
cvttss2si	ebp, xmm5
ucomiss	xmm5, xmm9
movd	xmm6, ebx
cmova	ebp, r10d
ucomiss	xmm5, xmm5
cmovp	ebp, r11d
cvttss2si	ebx, xmm0
ucomiss	xmm0, xmm9
movaps	xmm5, xmm11
movaps	xmm3, xmm11
cmova	ebx, r10d
cmpltps	xmm3, xmm14
movd	xmm11, ebp
ucomiss	xmm0, xmm0
punpckldq	xmm11, xmm6
cmovp	ebx, r11d
shufps	xmm0, xmm0, 0x55
cvttss2si	ebp, xmm0
ucomiss	xmm0, xmm9
movd	xmm10, ebx
cmova	ebp, r10d
ucomiss	xmm0, xmm0
cmovp	ebp, r11d
movd	xmm0, ebp
punpckldq	xmm10, xmm0
punpcklqdq	xmm10, xmm11
cvtdq2ps	xmm11, xmm10
movaps	xmm12, xmm11
movaps	xmm1, xmmword ptr [rip + 0x530c8]
mulps	xmm12, xmm1
movaps	xmm0, xmm4
xorps	xmm0, xmm15
minps	xmm0, xmm5
movaps	xmm6, xmm0
xorps	xmm5, xmm5
cmpltps	xmm6, xmm5
andps	xmm2, xmm6
andnps	xmm6, xmm13
orps	xmm6, xmm2
movaps	xmm14, xmm0
mulps	xmm14, xmmword ptr [rip + 0x5307a]
addps	xmm6, xmm14
movaps	xmm14, xmm6
shufps	xmm14, xmm6, 0xff
cvttss2si	ebx, xmm14
ucomiss	xmm14, xmm9
subps	xmm8, xmm12
cmova	ebx, r10d
movaps	xmm13, xmmword ptr [rip + 0x53084]
mulps	xmm11, xmm13
addps	xmm11, xmm8
ucomiss	xmm14, xmm14
cmovp	ebx, r11d
movaps	xmm8, xmm6
unpckhpd	xmm8, xmm6
cvttss2si	ebp, xmm8
ucomiss	xmm8, xmm9
movd	xmm12, ebx
cmova	ebp, r10d
ucomiss	xmm8, xmm8
cmovp	ebp, r11d
cvttss2si	ebx, xmm6
ucomiss	xmm6, xmm9
pslld	xmm10, 0x17
cmova	ebx, r10d
movdqa	xmm8, xmmword ptr [rip + 0x53046]
paddd	xmm10, xmm8
movaps	xmm5, xmm3
ucomiss	xmm6, xmm6
movd	xmm15, ebp
cmovp	ebx, r11d
shufps	xmm6, xmm6, 0x55
cvttss2si	ebp, xmm6
ucomiss	xmm6, xmm9
andnps	xmm5, xmm11
cmova	ebp, r10d
andnps	xmm3, xmm10
punpckldq	xmm15, xmm12
ucomiss	xmm6, xmm6
movd	xmm14, ebx
cmovp	ebp, r11d
movd	xmm6, ebp
punpckldq	xmm14, xmm6
punpcklqdq	xmm14, xmm15
cvtdq2ps	xmm6, xmm14
movaps	xmm10, xmm6
mulps	xmm10, xmm1
subps	xmm0, xmm10
movaps	xmm2, xmmword ptr [rsp]
movaps	xmm15, xmm2
xorps	xmm15, xmmword ptr [rip + 0x52dbb]
movaps	xmm11, xmmword ptr [rip + 0x52f83]
minps	xmm15, xmm11
movaps	xmm12, xmm15
xorps	xmm10, xmm10
cmpltps	xmm12, xmm10
movaps	xmm10, xmmword ptr [rip + 0x52f8a]
andps	xmm10, xmm12
andnps	xmm12, xmmword ptr [rip + 0x52d9e]
orps	xmm12, xmm10
movaps	xmm10, xmm15
mulps	xmm10, xmmword ptr [rip + 0x52f5e]
addps	xmm12, xmm10
movaps	xmm10, xmm12
shufps	xmm10, xmm12, 0xff
cvttss2si	ebx, xmm10
ucomiss	xmm10, xmm9
mulps	xmm6, xmm13
cmova	ebx, r10d
addps	xmm6, xmm0
movaps	xmm13, xmm11
ucomiss	xmm10, xmm10
cmovp	ebx, r11d
movaps	xmm0, xmm12
unpckhpd	xmm0, xmm12
cvttss2si	ebp, xmm0
ucomiss	xmm0, xmm9
cmpltps	xmm13, xmm4
cmova	ebp, r10d
pslld	xmm14, 0x17
ucomiss	xmm0, xmm0
movaps	xmm10, xmm13
andnps	xmm10, xmm6
movd	xmm0, ebx
cmovp	ebp, r11d
cvttss2si	ebx, xmm12
ucomiss	xmm12, xmm9
paddd	xmm14, xmm8
cmova	ebx, r10d
andnps	xmm13, xmm14
movd	xmm6, ebp
ucomiss	xmm12, xmm12
punpckldq	xmm6, xmm0
cmovp	ebx, r11d
shufps	xmm12, xmm12, 0x55
cvttss2si	ebp, xmm12
ucomiss	xmm12, xmm9
movd	xmm0, ebx
cmova	ebp, r10d
ucomiss	xmm12, xmm12
cmovp	ebp, r11d
movd	xmm12, ebp
punpckldq	xmm0, xmm12
punpcklqdq	xmm0, xmm6
cvtdq2ps	xmm6, xmm0
movaps	xmm12, xmm6
mulps	xmm12, xmm1
subps	xmm15, xmm12
movaps	xmm14, xmm11
cmpltps	xmm14, xmm2
mulps	xmm6, xmmword ptr [rip + 0x52ebd]
addps	xmm6, xmm15
movaps	xmm12, xmm14
andnps	xmm12, xmm6
pslld	xmm0, 0x17
paddd	xmm0, xmm8
andnps	xmm14, xmm0
movaps	xmm0, xmm7
movaps	xmm1, xmmword ptr [rip + 0x52eb9]
divps	xmm0, xmm1
movaps	xmm2, xmmword ptr [rip + 0x52ebf]
addps	xmm0, xmm2
mulps	xmm0, xmm7
movaps	xmm15, xmmword ptr [rip + 0x52ec1]
addps	xmm0, xmm15
mulps	xmm0, xmm7
movaps	xmm11, xmmword ptr [rip + 0x52ec2]
addps	xmm0, xmm11
mulps	xmm0, xmm7
movaps	xmm9, xmmword ptr [rip + 0x52ec3]
addps	xmm0, xmm9
mulps	xmm0, xmm7
movaps	xmm6, xmmword ptr [rip + 0x52c55]
addps	xmm0, xmm6
mulps	xmm0, xmm7
addps	xmm0, xmm8
mulps	xmm0, xmm7
addps	xmm0, xmm8
mulps	xmm0, xmmword ptr [rsp + 0x20]
movaps	xmm7, xmm5
divps	xmm7, xmm1
addps	xmm7, xmm2
mulps	xmm7, xmm5
addps	xmm7, xmm15
mulps	xmm7, xmm5
addps	xmm7, xmm11
mulps	xmm7, xmm5
addps	xmm7, xmm9
mulps	xmm7, xmm5
addps	xmm7, xmm6
mulps	xmm7, xmm5
addps	xmm7, xmm8
mulps	xmm7, xmm5
addps	xmm7, xmm8
mulps	xmm7, xmm3
movaps	xmm5, xmm10
divps	xmm5, xmm1
addps	xmm5, xmm2
mulps	xmm5, xmm10
addps	xmm5, xmm15
mulps	xmm5, xmm10
addps	xmm5, xmm11
mulps	xmm5, xmm10
addps	xmm5, xmm9
mulps	xmm5, xmm10
addps	xmm5, xmm6
movaps	xmm3, xmm6
mulps	xmm5, xmm10
addps	xmm5, xmm8
mulps	xmm5, xmm10
addps	xmm5, xmm8
mulps	xmm5, xmm13
movaps	xmm6, xmm12
divps	xmm6, xmm1
addps	xmm6, xmm2
mulps	xmm6, xmm12
addps	xmm6, xmm15
mulps	xmm6, xmm12
addps	xmm6, xmm11
mulps	xmm6, xmm12
addps	xmm6, xmm9
mulps	xmm6, xmm12
addps	xmm6, xmm3
mulps	xmm6, xmm12
addps	xmm6, xmm8
mulps	xmm6, xmm12
addps	xmm6, xmm8
mulps	xmm6, xmm14
addps	xmm0, xmm8
movaps	xmm1, xmmword ptr [rsp + 0x10]
divps	xmm1, xmm0
addps	xmm7, xmm8
movaps	xmm3, xmmword ptr [rsp + 0x30]
divps	xmm3, xmm7
addps	xmm5, xmm8
divps	xmm4, xmm5
addps	xmm6, xmm8
movaps	xmm2, xmmword ptr [rsp]
divps	xmm2, xmm6
movaps	xmm0, xmm4
unpcklps	xmm0, xmm2
movaps	xmm5, xmm3
shufps	xmm5, xmm1, 0x11
shufps	xmm5, xmm0, 0xe2
movaps	xmm0, xmm2
movlhps	xmm0, xmm4
movaps	xmm6, xmm1
unpcklps	xmm6, xmm3
shufps	xmm6, xmm0, 0x24
movaps	xmm0, xmm4
unpckhps	xmm0, xmm2
movaps	xmm7, xmm3
shufps	xmm7, xmm1, 0x33
shufps	xmm7, xmm0, 0xe2
unpckhpd	xmm2, xmm4
movaps	xmm0, xmm1
unpckhps	xmm0, xmm3
shufps	xmm0, xmm2, 0x24
movups	xmmword ptr [rdi + 0x20], xmm0
movups	xmmword ptr [rdi + 0x30], xmm7
movups	xmmword ptr [rdi], xmm6
movups	xmmword ptr [rdi + 0x10], xmm5
add	rdi, 0x40
add	rsi, -0x4
jne .Lstart
