"""Frame-level trials only. No new model or archive is written."""
from pathlib import Path
import ctypes as c
from collections import Counter
import dataclasses
import json
import random
import re
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / '2026-12-29-nuc-qwen4-lossless'))
import archive as a
from archive import require


class Edges(a.Codec):
    def __init__(self):
        super().__init__()
        self.methods = c.CDLL(str(a.BUILD/'contexts'/'contexts.so'))
        for f in (self.methods.encode_edges, self.methods.decode_edges):
            f.argtypes = self.lib.qpack.argtypes
            f.restype = c.c_size_t

    def run(self, k, mode, raw, reject=False):
        if mode=='base':
            m=a.CHOICE[k]
            buf=self.compress(k,m,raw)
            require(self.decompress(k,m,buf,len(raw))==raw,"base")
            return len(buf)
        i="ABP123".index(mode)
        n=self.methods.encode_edges(k,i,raw,len(raw),self.output,a.ENCODED)
        require(0<n<=a.ENCODED,"encode")
        buf=self.output[:n]
        count=self.methods.decode_edges(k,i,buf,n,self.output,len(raw))
        require(count==len(raw) and self.output[:count]==raw,"roundtrip")
        if reject:
            for value in (buf[:-1],buf+b"\x00",buf[:4]+b"\xff"*4+buf[8:]):
                require(self.methods.decode_edges(k,i,value,len(value),self.output,len(raw))==0,
                        "corruption not rejected")
        return n


def test():
    codec=Edges()
    rng=random.Random(350200)
    for k in (3,4,5):
        for n in (a.BLOCK[k],a.BLOCK[k]*127):
            for data in [rng.randbytes(n),bytes([255])*n,bytes(n),bytes(i&255 for i in range(n))]:
                for mode in 'ABP':
                    codec.run(k,mode,data,True)
    print("synthetic 72 roundtrips, 216 rejections")


def split(folder):
    dev,old=a.samples(folder)
    full=list(a.frames(folder))
    new=[]
    for f in full:
        if f.kind!=5 or f.number!=16:continue
        match=re.fullmatch(r"blk\.(6|18|30|38)\.ffn_(gate|up|down)_exps\.weight",f.tensor)
        if match:new.append(f)
    for k in [3,4]:
        order=sorted((f for f in full if f.kind==k),key=lambda f:-f.length)
        new.extend(order[8:12])
    both=sorted(dev+old+new,key=lambda f:(f.part,f.offset))
    require(all(x.part<y.part or x.offset+x.length<=y.offset for x,y in zip(both,both[1:])),
            "overlap with previous data")
    require(Counter(f.kind for f in new)=={3:4,4:4,5:12},"sample sizes")
    return [f for f in dev if f.kind>=3],new


def run(index):
    codec=Edges()
    cases=split(a.CACHE)[index]
    out=[]
    for f in sorted(cases,key=lambda x:(x.part,x.offset)):
        with (a.CACHE/a.name(f.part)).open("rb") as src:
            src.seek(f.offset)
            raw=a.read_exact(src,f.length)
        for mode in ("base","A","B","P"):
            start=time.monotonic()
            n=codec.run(f.kind,mode,raw)
            out.append(dict(**dataclasses.asdict(f),mode=mode,stored=n+a.OVERHEAD,
                            seconds=time.monotonic()-start))
    totals={}
    for k in (5,4,3):
        rows=[r for r in out if r["kind"]==k]
        n=sum(r["length"] for r in rows if r["mode"]=="base")
        sizes={mode:sum(r["stored"] for r in rows if r["mode"]==mode) for mode in ("base","A","B","P")}
        totals[a.KINDS[k]]=dict(raw=n,bytes=sizes)
        print(a.KINDS[k],n,sizes,{m:round(100*(1-b/n),5) for m,b in sizes.items()})
    tag=("development","confirmation")[index]
    with (a.BUILD/'contexts'/(tag+".json")).open('x') as f:
        json.dump(dict(split=tag,totals=totals,frames=out),f,indent=2)
        f.write("\n")

if __name__=="__main__":
    if sys.argv[1]=="test":test()
    else:run(["development","confirmation"].index(sys.argv[1]))
