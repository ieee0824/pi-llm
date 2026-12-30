"""Read only the same complete matrix-vector tiles as store/panels.rs."""
import argparse
import json
import math
from pathlib import Path
import struct
import subprocess
import sys
HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-qwen-moe"))
from layout import load, name, require, REVISION


def run(folder,utility):
    tensors=load(folder)[1]
    names=[]
    with subprocess.Popen([utility], stdin=subprocess.PIPE, stdout=subprocess.PIPE) as proc:
        for key,t in sorted(tensors.items(),key=lambda kv:(kv[1].part,kv[1].start)):
            if t.kind not in ("Q8_0","BF16") or ".indexer." in key or key in (
                    "token_embd.weight","blk.1.ple_conv1d.weight"):
                continue
            cols,rows=t.shape
            rows-=rows%8
            with (folder/name(t.part)).open("rb") as src:
                src.seek(t.start)
                n=rows*t.row
                if t.kind=="Q8_0":
                    proc.stdin.write(struct.pack("<II",n//34,0))
                else:
                    names.append((key,cols))
                    proc.stdin.write(struct.pack("<II",cols,rows))
                while n:
                    part=src.read(min(n,1<<20))
                    require(len(part)>0, "short file")
                    n-=len(part)
                    proc.stdin.write(part)
        proc.stdin.close()
        data=proc.stdout.read().decode("ascii").splitlines()
        require(proc.wait()==0, "scan failed")
    result={}
    for (key,cols),line in zip(names,data[:-2],strict=True):
        i,a,b,z,neg,h,n,s,total=map(int,line.split())
        require(i==len(result), "scan coverage")
        result[key]=dict(cols=cols,min_exp=a,max_exp=b,zero=z,negative_zero=neg,
                         half=h,nonzero=n,small=s,tiles=total)
    counts={k:sum(r[k]*8*r["cols"] for r in result.values()) for k in ("tiles","half","nonzero","small")}
    n,zeros,seven,width=map(int,data[-2].split()[1:])
    hist=json.loads(data[-1])
    require(n*34==2233794560 and sum(hist)==n*32 and counts["tiles"]*2==351797248,"layout size")
    entropy=-sum((v/sum(hist))*math.log2(v/sum(hist)) for v in hist if v)
    return dict(revision=REVISION, bf16=counts, q8=dict(blocks=n,zero=zeros,seven=seven,range7=width,
                entropy=entropy,histogram=hist),matrices=result)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("folder",type=Path)
    p.add_argument("binary",type=Path)
    a=p.parse_args()
    print(json.dumps(run(a.folder,a.binary),indent=2))
