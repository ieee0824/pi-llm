.intel_syntax noprefix
.Lstart:
movups	xmm14, xmmword ptr [rcx + rax]
movaps	xmm15, xmm14
xorps	xmm15, xmm0
movaps	xmm3, xmm15
minps	xmm3, xmmword ptr [rip + 0x491d8]
maxps	xmm3, xmm2
movaps	xmm1, xmm3
xorps	xmm5, xmm5
cmpltps	xmm1, xmm5
andps	xmm1, xmm0
orps	xmm1, xmm4
movaps	xmm5, xmm3
mulps	xmm5, xmmword ptr [rip + 0x491cb]
addps	xmm5, xmm1
cvttps2dq	xmm1, xmm5
cvtdq2ps	xmm5, xmm1
movaps	xmm6, xmm5
mulps	xmm6, xmmword ptr [rip + 0x49537]
addps	xmm6, xmm3
mulps	xmm5, xmm7
addps	xmm5, xmm6
movaps	xmm3, xmm5
divps	xmm3, xmm8
addps	xmm3, xmm9
mulps	xmm3, xmm5
addps	xmm3, xmm10
mulps	xmm3, xmm5
addps	xmm3, xmm11
mulps	xmm3, xmm5
addps	xmm3, xmm12
mulps	xmm3, xmm5
addps	xmm3, xmm4
mulps	xmm3, xmm5
addps	xmm3, xmm13
mulps	xmm3, xmm5
addps	xmm3, xmm13
pslld	xmm1, 0x17
paddd	xmm1, xmm13
mulps	xmm1, xmm3
cmpltps	xmm15, xmm2
andnps	xmm15, xmm1
addps	xmm15, xmm13
divps	xmm14, xmm15
movups	xmm1, xmmword ptr [rdx + rax]
mulps	xmm1, xmm14
movups	xmmword ptr [rcx + rax], xmm1
add	rax, 0x10
cmp	rax, 0xac00
jne .Lstart
