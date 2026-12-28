.intel_syntax noprefix
.Lstart:
vmovdqu64	zmm25, zmmword ptr [rcx + rax]
vpxord	zmm26, zmm25, zmm0
vminps	zmm27, zmm26, zmm1
vmaxps	zmm27, zmm27, zmm2
vcmplt_oqps	k1, zmm27, zmm3
vblendmps	zmm28 {k1}, zmm4, dword ptr [rip]{1to16}
vmulps	zmm29, zmm27, zmm5
vaddps	zmm28, zmm29, zmm28
vcvttps2dq	zmm28, zmm28
vcvtdq2ps	zmm29, zmm28
vmulps	zmm30, zmm29, zmm16
vaddps	zmm27, zmm27, zmm30
vmulps	zmm29, zmm29, zmm17
vaddps	zmm27, zmm29, zmm27
vdivps	zmm29, zmm27, zmm18
vaddps	zmm29, zmm29, zmm19
vmulps	zmm29, zmm27, zmm29
vaddps	zmm29, zmm29, zmm20
vmulps	zmm29, zmm27, zmm29
vaddps	zmm29, zmm29, zmm21
vmulps	zmm29, zmm27, zmm29
vaddps	zmm29, zmm29, zmm22
vmulps	zmm29, zmm27, zmm29
vaddps	zmm29, zmm29, zmm4
vmulps	zmm29, zmm27, zmm29
vaddps	zmm29, zmm29, zmm23
vmulps	zmm27, zmm27, zmm29
vaddps	zmm27, zmm27, zmm23
vpslld	zmm28, zmm28, 0x17
vpaddd	zmm28, zmm28, zmm24
vmulps	zmm27, zmm27, zmm28
vaddps	zmm27, zmm27, zmm23
vdivps	zmm27, zmm25, zmm27
vcmplt_oqps	k1, zmm26, zmm2
vmovaps	zmm27 {k1}, zmm25
vmulps	zmm25, zmm27, zmmword ptr [rdx + rax]
vmovups	zmmword ptr [rcx + rax], zmm25
add	rax, 0x40
cmp	rax, 0xac00
jne .Lstart
