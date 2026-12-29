"""Numerical checkpoints for the single-sequence development prompts."""
import argparse
import collections
import csv
import math
from pathlib import Path
import re
import sys

sys.path.insert(0,str(Path(__file__).resolve().parent))
from layout import require
from measure import similarity


def tensors(path):
    counters=collections.Counter()
    with path.open("rb") as f:
        while heading:=f.readline(256):
            require(heading.endswith(b"\n"),"trace header missing")
            # ggml may append labels such as " (view)" to derived
            # tensors. Keep those names distinct from their source.
            pos,rest=heading.decode("ascii").rstrip("\n").split(" ",1)
            tag,count=rest.rsplit(" ",1)
            require(tag and int(pos)>=0,"trace tag or position")
            count=int(count)
            # No projection requested: the GGML graph crops the last
            # FFN and output mixer to zero width on prompt-only calls.
            require(0<=count<=65536 and int(pos)<2048,"trace dimensions")
            if count==0:
                continue
            data=f.read(count*4)
            require(len(data)==count*4,"trace truncated")
            m=re.fullmatch(r"(.*?)-(\d+)",tag)
            name,layer=(m[1],int(m[2])) if m else (tag,40)
            group=(int(pos),layer,name)
            counters[group]+=1
            yield (*group,counters[group]),memoryview(data).cast("f")


def diagnose(left,right):
    source=dict(tensors(left))
    available=collections.Counter()
    rows=[]
    for key,y in tensors(right):
        if key not in source or len(source[key])!=len(y):
            available[key[2]]+=1
            continue
        x=source.pop(key)
        require(all(math.isfinite(v) for v in x) and all(math.isfinite(v) for v in y),
                f"nonfinite {key!r}")
        row=dict(zip(("pos","layer","name","occurrence"),key))
        row.update(n=len(y),cos=similarity(x,y),max_abs=max(abs(i-j) for i,j in zip(x,y)),
                   rms_ref=math.sqrt(math.fsum(i*i for i in x)/len(x)),
                   rms_delta=math.sqrt(math.fsum((i-j)**2 for i,j in zip(x,y))/len(x)),
                   same=sum(i==j for i,j in zip(x,y)))
        rows.append(row)
    require(rows,"no matching tensors")
    w=csv.DictWriter(sys.stdout,fieldnames=list(rows[0]),lineterminator="\n")
    w.writeheader()
    w.writerows(rows)
    print("paired",len(rows),"reference-only",len(source),"host-only",dict(available),file=sys.stderr)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("reference",type=Path)
    p.add_argument("host",type=Path)
    a=p.parse_args()
    diagnose(a.reference,a.host)
