"""Offline metadata layout trials. Not a conversion of the active archive."""
from pathlib import Path
from collections import Counter
import dataclasses
import json
import random
import re
import sys
import time

sys.path.insert(0, str(Path(__file__).resolve().parent))
from bench import a, Edges, split, require

def candidates(k):
    return ["1","2","3"] if k==5 else ["1"]


def test():
    rng=random.Random(352500)
    codec=Edges()
    count=0
    for k in [3,4,5]:
        for n in (a.BLOCK[k],a.BLOCK[k]*257):
            for data in [rng.randbytes(n),bytes(n),bytes([255])*n,bytes(i%256 for i in range(n))]:
                for mode in candidates(k):
                    codec.run(k,mode,data,True)
                    count+=1
    print("synthetic",count,"roundtrips",count*3,"rejections")


def selection(folder):
    dev,first=a.samples(folder)
    _,second=split(folder)
    frames=list(a.frames(folder))
    new=[f for f in frames if f.kind==5 and f.number==10 and
         re.fullmatch(r'blk\.(2|10|25|37)\.ffn_(gate|up|down)_exps\.weight',f.tensor)]
    for k in (3,4):
        rows=sorted((f for f in frames if f.kind==k),key=lambda f:-f.length)
        new.extend(rows[12:16])
    combined=sorted(dev+first+second+new,key=lambda f:(f.part,f.offset))
    require(all(x.part<y.part or x.offset+x.length<=y.offset for x,y in zip(combined,combined[1:])),
            "previously used sample")
    require(Counter(f.kind for f in new)=={3:4,4:4,5:12},"sample sizes")
    return [f for f in dev if f.kind>=3],new


def run(index):
    measures=[]
    codec=Edges()
    for f in sorted(selection(a.CACHE)[index],key=lambda f:(f.part,f.offset)):
        with (a.CACHE/a.name(f.part)).open('rb') as src:
            src.seek(f.offset)
            raw=a.read_exact(src,f.length)
        for mode in ['base','P']+candidates(f.kind):
            t=time.monotonic()
            n=codec.run(f.kind,mode,raw)
            measures.append(dict(**dataclasses.asdict(f),mode=mode,stored=n+a.OVERHEAD,
                                 seconds=time.monotonic()-t))
    results={}
    for k in (5,4,3):
        rows=[r for r in measures if r['kind']==k]
        n=sum(x['length'] for x in rows if x['mode']=='base')
        sizes={m:sum(x['stored'] for x in rows if x['mode']==m) for m in ['base','P']+candidates(k)}
        results[a.KINDS[k]]=dict(raw=n,bytes=sizes)
        print(a.KINDS[k],n,sizes,{m:round(100*(1-s/n),5) for m,s in sizes.items()})
    tag=('development','confirmation')[index]
    path=a.BUILD/'contexts'/('meta-'+tag+'.json')
    with path.open('x') as log:
        json.dump(dict(split=tag,totals=results,frames=measures),log,indent=2)
        log.write('\n')

if __name__=='__main__':
    if sys.argv[1]=='test':test()
    else:run(['development','confirmation'].index(sys.argv[1]))
