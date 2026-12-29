"""Compare multiply and add orders in the captured, rotated K tensor."""
import ctypes as c
import math
from pathlib import Path
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent.parent / '2026-12-29-nuc-qwen-moe'))
import trace

lib=c.CDLL(None)
for name,n in [('fmaf',3),('sinf',1),('cosf',1)]:
    op=getattr(lib,name)
    op.argtypes=[c.c_float]*n
    op.restype=c.c_float

def f(x):
    return c.c_float(x).value

def main(path):
    pairs={}
    counts=[[0]*6 for _ in range(2)]
    total=0
    for (pos,layer,name,occ),v in trace.tensors(path):
        if not pos or (name,occ) not in [('Kcur_normed',1),('Kcur',2)]:
            continue
        if occ==1:
            pairs[pos,layer]=v
            continue
        x=pairs.pop((pos,layer))
        assert len(x)==len(v)==512
        theta=f(pos)
        for k in range(32):
            for base in (0,256):
                j=k+base
                a,b=x[j],x[j+32]
                total+=1
                for ix,(s,co) in enumerate(((lib.sinf(theta),lib.cosf(theta)),(f(math.sin(theta)),f(math.cos(theta))))):
                    for coord,(r,t,h,g) in enumerate(((a,co,-b,s),(a,s,b,co))):
                        u,w=f(r*t),f(h*g)
                        for m,y in enumerate((f(u+w),lib.fmaf(r,t,w),lib.fmaf(h,g,u))):
                            counts[coord][3*ix+m]+=int(y!=v[j+coord*32])
            theta=f(theta*f(0.6042964))
    print('values per component',total,'[FP32, FMA(first), FMA(second)] for (sinf,cosf), then (sin,cos) rounded')
    print('real',counts[0],'imaginary',counts[1])

if __name__=='__main__':
    main(Path(sys.argv[1]))
