"""Only greedy prefixes and the raw proposal scores enter the draft choices."""
import itertools
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-3b-python-guide"))
import score as sc
P=sc.P
walk=sc.replay

def proposals(suite):
    runs={"oo":sc.heads(suite,"mix")}
    for mode in ("no","on","nn"):
        runs[mode]=sc.heads(suite,mode,HERE/"options")
    first=runs["oo"]
    for mode,items in runs.items():
        assert set(items)==set(first)
        for k,a in items.items():
            assert (a.first,a.confidence)==(first[k].first,first[k].confidence)
            assert a.second==runs[mode[0]+"o"][k].second
    return runs


def make(suite,raw,cuts):
    first,two,threshold,last=map(lambda k:P.f32(k/100),cuts)
    _,seqs,_,limit=sc.traces(suite)
    out={}
    for q,seq in seqs.items():
        for i,token in enumerate(seq[:-1]):
            row=raw[q,i]
            cap=min(limit-i-2,3)
            d=[]
            calls=0
            if cap and row.confidence>=first:
                d=[row.first]
                if cap>=2 and row.confidence>=two:
                    calls+=1
                    if row.second[1]>=threshold:
                        d.append(row.second[0])
                        if cap>=3:
                            calls+=1
                            if row.third[1]>=last:
                                d.append(row.third[0])
            elif cap and token.copy!=P.SKIP:
                d=[token.copy]
            out[q,i]=(tuple(d),calls,cap)
    return out


def main():
    fixed=(40,80,70,70)
    table,by_task,extra=[],[],[]
    for suite in walk.SUITES:
        by=proposals(suite)
        baseline=sc.compute(suite,"mix",40)
        assert make(suite,by["oo"],fixed)==baseline
        ref=walk.walk(suite,variants=baseline)
        for mode,rows in by.items():
            result=walk.walk(suite,variants=make(suite,rows,fixed))
            r=walk.row(mode,suite,result,ref,0.)
            table.append(r)
            for q,t in result.items():
                by_task.append(dict(mode=mode,suite=suite,q=q,**t,ref_ms=ref[q]["ms"]))
            print(suite,mode,"passes",r["passes"],"h2",r["h2"],"h3",r["h3"],
                  "wins",r["wins"],"saved",r["saved"])
            for cfg in itertools.product((30,40),(50,65,80,90),(50,60,70,80),(50,60,70,80)):
                measurements=walk.walk(suite,variants=make(suite,rows,cfg))
                label=mode+"-"+"-".join(map(str,cfg))
                extra.append(walk.row(label,suite,measurements,ref,0.))
        best=min((r for r in extra if r["suite"]==suite),key=lambda r:r["forecast_ms"])
        print(suite,"exploratory",best["mode"],best["passes"],best["saved"])
    for name,rows in (("comparison",table),("by-task",by_task),("explore",extra)):
        walk.write(HERE/(name+".csv"),rows)


if __name__=="__main__":
    if not __debug__:
        raise ValueError("requires assertions")
    main()
