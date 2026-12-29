"""Replay a new first head with the existing conditional heads. Development only."""
import csv
from functools import cache
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-3b-draft-retrieval"))
from dataset import data, P
import retrieval_walk as replay

MODES=("old","control","py320","py","mix")
CUTS=(10,20,30,35,40,50,60,70,80,90)


@cache
def traces(suite):
    return data(suite)


@cache
def heads(suite,mode,folder=HERE/"options"):
    lines=iter((folder/f"{mode}-{suite}.log").read_text().splitlines())
    assert next(lines)=="DRAFTS BEGIN"
    _,seqs,_,_=traces(suite)
    values={}
    for q,seq in seqs.items():
        for i,x in enumerate(seq):
            line=next(lines)
            if x.token>=151643:
                assert i+1==len(seq) and line==f"STOP {q} {i}"
                continue
            name,a,b,c,*row=line.split()
            assert name=="OPTION" and (q,i,x.token)==tuple(map(int,(a,b,c))) and len(row)==6
            (t,s),two,three=(P.result(row[j:]) for j in (0,2,4))
            if mode=="old":
                high=max((k for k in CUTS if s>=P.f32(k/100)),default=0)
                assert (high==x.high and (high==0 or t==x.head))
            values[q,i]=P.Proposal(t,s,two,three)
    assert next(lines)==f"DRAFTS END {sum(map(len,seqs.values()))}" and not list(lines)
    return values


def compute(suite,mode,cutoff):
    _,seqs,_,limit=traces(suite)
    raw=heads(suite,mode)
    out={}
    p=P.f32(cutoff/100)
    for q,seq in seqs.items():
        for i,x in enumerate(seq[:-1]):
            top=raw[q,i]
            if top.confidence<p:
                top=None if x.copy==P.SKIP else P.Proposal(x.copy,0.,P.EMPTY,P.EMPTY)
            cap=min(limit-i-2,3)
            out[q,i]=*replay.original(top,cap),cap
    return out


def save(results,step,table,per):
    label,suite=step
    base=reference(suite)
    table.append(replay.row(label,suite,results,base,0.))
    for q,r in results.items():
        per.append(dict(mode=label,suite=suite,q=q,**r,base_ms=base[q]["ms"],
                        saved=100*(1-r["ms"]/base[q]["ms"])))


@cache
def reference(suite):
    baseline=replay.validate(suite)
    options=compute(suite,"old",40)
    assert options==replay.setup(suite)[2]
    assert baseline==replay.walk(suite,variants=options)
    return baseline


def main():
    table,per=[],[]
    for suite in replay.SUITES:
        for mode in MODES:
            rows=[]
            for cutoff in CUTS:
                result=replay.walk(suite,variants=compute(suite,mode,cutoff))
                save(result,(f"{mode}-{cutoff}",suite),table,per)
                rows.append(table[-1])
            for case,r in [("fixed",rows[4]), ("exploratory",min(rows,key=lambda x:x["forecast_ms"]))]:
                print(suite,case,r["mode"],r["passes"],r["w1"],r["h1"],r["wins"],r["saved"])
    replay.write(HERE/"screen.csv",table)
    replay.write(HERE/"tasks.csv",per)


if __name__=="__main__":
    if not __debug__:
        raise ValueError("requires assertions")
    main()
