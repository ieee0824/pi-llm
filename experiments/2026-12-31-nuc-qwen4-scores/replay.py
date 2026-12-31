"""Counterfactual FP32 replay of the two tied pairs from the route trace."""
import ctypes
import json
from pathlib import Path
import struct
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent))
from layers import read
sys.path.insert(0,str(Path(__file__).resolve().parent.parent/"2026-12-29-nuc-qwen-moe"))
from trace import tensors

exp = ctypes.CDLL(None).expf
exp.argtypes = [ctypes.c_float]
exp.restype = ctypes.c_float

def f(x):
    return ctypes.c_float(x).value

def fingerprint(values):
    h = 0
    for v in values:
        word = struct.unpack("<I",struct.pack("<f",v))[0]
        h = ((h ^ word)*1099511628211) % (1<<64)
    return h

def replay(d,p,l):
    data = {}
    for (pos,layer,name,index),v in tensors(d/"mac.bin"):
        if pos == p and layer == l:
            data[name,index] = v
        if pos>p or (pos,layer,name)==(p,l,"l_last"):
            break
    weights = data["ffn_moe_weights",1]
    ids = list(map(int,data["ffn_moe_topk",1]))
    assert weights[6]==weights[7] and ids[6]<ids[7]
    weighted = data["ffn_moe_weighted",1]
    gates = [f(2/f(1+exp(-x))) for x in data["hc_inject",2]]
    def compute(order):
        out=[]
        for j in range(2048):
            y=0.
            for i in order:
                y=f(y+weighted[i*2048+j])
            out.append(y)
        ff=[f(a+b) for a,b in zip(out,data["ffn_shexp_gated",1],strict=True)]
        res=[f(x+f(ff[i%2048]*gates[i//2048])) for i,x in enumerate(data["hc_combine",1])]
        return out,res
    a,x=compute(range(8))
    b,y=compute([0,1,2,3,4,5,7,6])
    assert a==list(data["ffn_moe_out",1])
    assert x==list(data["l_last",1])
    def residual(name):
        return next(h for i,j,k,h in read(d/(name+".log")) if (i,j,k)==(p,l,"l_last"))
    assert fingerprint(x)==residual("route")
    assert fingerprint(y)==residual("angle")
    return dict(pos=p,layer=l,ids=ids[6:],probability=weights[6],
                changed_moe=sum(i!=j for i,j in zip(a,b)),
                changed_residual=sum(i!=j for i,j in zip(x,y)),
                peak=max(abs(i-j) for i,j in zip(x,y)),
                original=str(fingerprint(y)),stable=str(fingerprint(x)))

if __name__=="__main__":
    print(json.dumps([replay(Path(sys.argv[1]),p,l) for p,l in [(789,36),(1482,2)]],indent=2))
