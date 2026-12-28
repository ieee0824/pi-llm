.intel_syntax noprefix
.Lstart:
movups	xmm0, xmmword ptr [rdx + 4*rax - 0x30]
movups	xmm1, xmmword ptr [rdx + 4*rax - 0x20]
movups	xmm2, xmmword ptr [rcx + 4*rax - 0x30]
mulps	xmm2, xmm0
movups	xmm0, xmmword ptr [rcx + 4*rax - 0x20]
mulps	xmm0, xmm1
movups	xmm1, xmmword ptr [rcx + 4*rax - 0x10]
movups	xmm3, xmmword ptr [rcx + 4*rax]
movups	xmmword ptr [rcx + 4*rax - 0x30], xmm2
movups	xmmword ptr [rcx + 4*rax - 0x20], xmm0
movups	xmm0, xmmword ptr [rdx + 4*rax - 0x10]
mulps	xmm0, xmm1
movups	xmm1, xmmword ptr [rdx + 4*rax]
mulps	xmm1, xmm3
movups	xmmword ptr [rcx + 4*rax - 0x10], xmm0
movups	xmmword ptr [rcx + 4*rax], xmm1
add	rax, 0x10
cmp	rax, 0x2b0c
jne .Lstart
