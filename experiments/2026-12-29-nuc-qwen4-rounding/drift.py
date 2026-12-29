"""Identify earliest differences in host activation traces without loading two full runs."""
import argparse
import collections
import itertools
from pathlib import Path
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent.parent / '2026-12-29-nuc-qwen-moe'))
import trace

def groups(path):
    for k,v in itertools.groupby(trace.tensors(path),key=lambda t:t[0][0]):
        yield k,dict(v)

def drift(ref,host):
    first=set()
    for (pos,src),(index,other) in zip(groups(ref),groups(host),strict=True):
        assert index==pos
        for key,x in src.items():
            if key not in other or key[2] in first: continue
            y=other[key]
            if len(x)!=len(y) or x.tobytes()==y.tobytes():continue
            n=sum(i!=j for i,j in zip(x,y))
            if not n:continue
            first.add(key[2])
            print(*key,n,len(y),'%.3g'%max(abs(i-j) for i,j in zip(x,y)),flush=True)

if __name__=='__main__':
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument('ref',type=Path)
    parser.add_argument('host',type=Path)
    args=parser.parse_args()
    drift(args.ref,args.host)
