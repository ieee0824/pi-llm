# Probe the actual QPU arithmetic and both signed half-word extracts.
mov ra0, unif
ldi ra1, 0xfffffe
ldi rb0, 5
ldi ra2, 0x8001fffd
mul24 r0,ra1,rb0
itof r1,ra2.16a
itof r2,ra2.16b
mul24 r3,ra2.8d,rb0
mov -,mutex_acq
mov vw_setup,vpm_setup(0,1,h32(0))
mov vpm,r0
mov vpm,r1
mov vpm,r2
mov vpm,r3
mov vw_setup,vdw_setup_1(0)
mov vw_setup,vdw_setup_0(4,16,dma_h32(0,0))
mov vw_addr,ra0
mov -,vw_wait
mov mutex_rel,0
thrend
nop
nop
