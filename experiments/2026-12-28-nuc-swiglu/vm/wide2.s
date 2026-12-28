.intel_syntax noprefix
.Lstart:
vmovdqu64	zmm27, zmmword ptr [rcx + rax - 0x40]
vmovdqu64	zmm26, zmmword ptr [rcx + rax]
vpxord	zmm28, zmm27, zmm0
vminps	zmm29, zmm28, zmm1
vmaxps	zmm29, zmm29, zmm2
vcmplt_oqps	k1, zmm29, zmm3
vblendmps	zmm30 {k1}, zmm5, zmm4
vmulps	zmm31, zmm29, zmm16
vaddps	zmm30, zmm31, zmm30
vcvttps2dq	zmm30, zmm30
vcvtdq2ps	zmm31, zmm30
vmulps	zmm6, zmm31, zmm17
vsubps	zmm29, zmm29, zmm6
vmulps	zmm31, zmm31, zmm18
vaddps	zmm29, zmm31, zmm29
vdivps	zmm31, zmm29, zmm19
vaddps	zmm31, zmm31, zmm20
vmulps	zmm31, zmm29, zmm31
vaddps	zmm31, zmm31, zmm21
vmulps	zmm31, zmm29, zmm31
vaddps	zmm31, zmm31, zmm22
vmulps	zmm31, zmm29, zmm31
vaddps	zmm31, zmm31, zmm23
vmulps	zmm31, zmm29, zmm31
vaddps	zmm31, zmm31, zmm5
vmulps	zmm31, zmm29, zmm31
vaddps	zmm31, zmm31, zmm24
vmulps	zmm29, zmm29, zmm31
vaddps	zmm29, zmm29, zmm24
vpslld	zmm30, zmm30, 0x17
vpaddd	zmm30, zmm30, zmm25
vpxord	zmm31, zmm26, zmm0
vminps	zmm6, zmm31, zmm1
vmaxps	zmm6, zmm6, zmm2
vcmplt_oqps	k1, zmm6, zmm3
vblendmps	zmm7 {k1}, zmm5, zmm4
vmulps	zmm29, zmm29, zmm30
vmulps	zmm30, zmm6, zmm16
vaddps	zmm30, zmm30, zmm7
vcvttps2dq	zmm30, zmm30
vcvtdq2ps	zmm7, zmm30
vmulps	zmm8, zmm7, zmm17
vsubps	zmm6, zmm6, zmm8
vaddps	zmm29, zmm29, zmm24
vdivps	zmm29, zmm27, zmm29
vmulps	zmm7, zmm7, zmm18
vaddps	zmm6, zmm7, zmm6
vdivps	zmm7, zmm6, zmm19
vcmplt_oqps	k1, zmm28, zmm2
vmovaps	zmm29 {k1}, zmm27
vaddps	zmm27, zmm7, zmm20
vmulps	zmm27, zmm6, zmm27
vaddps	zmm27, zmm27, zmm21
vmulps	zmm27, zmm6, zmm27
vaddps	zmm27, zmm27, zmm22
vmulps	zmm27, zmm6, zmm27
vaddps	zmm27, zmm27, zmm23
vmulps	zmm27, zmm6, zmm27
vaddps	zmm27, zmm27, zmm5
vmulps	zmm27, zmm6, zmm27
vaddps	zmm27, zmm27, zmm24
vmulps	zmm27, zmm6, zmm27
vaddps	zmm27, zmm27, zmm24
vcmplt_oqps	k1, zmm31, zmm2
vpslld	zmm28, zmm30, 0x17
vpaddd	zmm28, zmm28, zmm25
vmulps	zmm27, zmm27, zmm28
vaddps	zmm27, zmm27, zmm24
vdivps	zmm27, zmm26, zmm27
vmovaps	zmm27 {k1}, zmm26
vmulps	zmm26, zmm29, zmmword ptr [rdx + rax - 0x40]
vmulps	zmm27, zmm27, zmmword ptr [rdx + rax]
vmovups	zmmword ptr [rcx + rax - 0x40], zmm26
vmovups	zmmword ptr [rcx + rax], zmm27
sub	rax, -0x80
cmp	rax, 0xac40
jne .Lstart
