"""Causal fallback after abstention. Offline only. Do not execute generated code."""
import argparse
from hashlib import sha256
import os
from pathlib import Path
import re
import struct
import subprocess
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-3b-cpu-rivals"))
import rivals
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-3b-python-guide"))
import signature as sig
from dataset import HASH
walk=sig.sc.replay
SUITES={"coding":"NUC_DEV_FEATURES","policy":"NUC_POLICY_FEATURES"}
NAME=re.compile(rb" ?[A-Za-z_][A-Za-z_0-9]*")


def candidates(history,token,piece):
    ids=[]
    for t in reversed(history):
        if t<151643 and t!=token and NAME.fullmatch(piece(t)):
            ids.append(t)
            if len(ids)==16:
                break
    return tuple(dict.fromkeys(ids))


def f32(h):
    return struct.unpack(">f",bytes.fromhex(h))[0]


def extract(name,piece,binary):
    _,_,reference=rivals.inputs(name)
    env=SUITES[name]
    raw=Path(os.environ[env])
    assert sha256(raw.read_bytes()).hexdigest()==HASH[env]
    prompts,seqs,_,_=sig.sc.traces(name)
    lookup=[]
    for q,seq in seqs.items():
        first,*records,end=reference[q]
        history=prompts[q][:]
        assert history==list(map(int,first.split()[1:]))
        for i,(x,msg) in enumerate(zip(seq,records,strict=True)):
            tag,cur,second,a,b,_=msg.split()
            assert tag=="TOKEN" and int(cur)==x.token
            ids=candidates(history,x.token,piece)
            lookup.append((q,i,int(cur),int(second),a,b,ids))
            history.append(x.token)
    requests="".join(" ".join(map(str,(q,i,t,u,*ids)))+"\n" for q,i,t,u,_,_,ids in lookup)
    output=subprocess.run([binary,raw],input=requests,text=True,stdout=subprocess.PIPE,check=True).stdout
    verified={}
    for row,actual in zip(lookup,output.splitlines(),strict=True):
        q,i,t,u,a,b,ids=row
        sa,sb,*values=actual.split()
        assert (sa,sb)==(a,b),(name,q,i,(sa,sb),(a,b))
        assert len(ids)==len(values) and all(f32(v)<=f32(b) for v in values)
        verified[q,i]=dict(zip(ids,map(f32,values)))
    print(name,"matched",len(verified)*2,"FP32 scores and their token IDs")
    return verified


def method(name,mode,scores,normal):
    _,truth,_,_=walk.setup(name)
    offers={}
    for q,i in normal:
        # i==0: prompt inference doesn't leave an accepted window row.
        if not i or not scores[q,i] or normal[q,i][0] or not normal[q,i][2]:
            continue
        values=scores[q,i]
        if mode=="recent":
            choice=next(iter(values))
        elif mode=="logits":
            choice=max(values,key=values.get)
        elif mode=="oracle":
            # Non-deployable coverage control, never used in either candidate.
            choice=truth[q][i+1]
            if choice not in values:
                continue
        else:
            assert mode=="off"
            continue
        offers[q,i]=choice,1.
    return walk.walk(name,offers=offers if mode!="off" else None,variants=normal)


def run(binary):
    assert __debug__
    piece=sig.tokenizer(Path("build/qwen/assets"))
    rows,details=[],[]
    for name in SUITES:
        scores=extract(name,piece,binary)
        normal=sig.extend(name,sig.sc.compute(name,"mix",40),piece,True,False)
        base=walk.walk(name,variants=normal)
        if name=="coding":
            assert sum(r["passes"] for r in base.values())==438
        for mode in ("off","recent","logits","oracle"):
            trial=method(name,mode,scores,normal)
            # The prior walk counts a query at position zero, where this
            # rule does not inspect scores. Remove that one charged lookup.
            for q,r in trial.items():
                if mode!="off" and not normal[q,0][0] and normal[q,0][2]:
                    r["queries"]-=1
                assert 0<=r["adopted"]<=r["offered"]<=r["queries"]
                details.append(dict(mode=mode,suite=name,q=q,**r,base_ms=base[q]["ms"]))
            for fee in (0,.01,.10):
                info=walk.row(mode,name,trial,base,fee)
                rows.append(info)
                if fee==.01:
                    print(name,mode,*(info[k] for k in ("queries","offered","adopted","passes","wins","saved")))
    walk.write(HERE/"screen.csv",rows)
    walk.write(HERE/"questions.csv",details)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("scores",type=Path)
    run(p.parse_args().scores)
