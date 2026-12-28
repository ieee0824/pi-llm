"""Paired, post-hoc transfer of single-step savings to actual verified requests."""
from collections import defaultdict
import csv
from pathlib import Path
from statistics import mean
import sys

from context import within, read

HERE = Path(__file__).resolve().parent
SINGLE = "1:100:single"


def align(ref, variant, fields):
    def to_dict(rows):
        data = {}
        for row in rows:
            key = tuple(row[k] for k in fields)
            assert key not in data
            data[key] = row
        return data
    old, new = to_dict(ref), to_dict(variant)
    assert old and old.keys()==new.keys()
    return [(r,new[k]) for k,r in old.items()]


def fit(data, field, name):
    def singles(mode):
        return [x for x in data if x[field]==mode and x["draft"]==SINGLE]
    items=[]
    for old,new in align(singles("ref"),singles(name),
                         ("port","trial","task","start","end","width","hits","keys")):
        assert old["width"]=="1" and old["hits"]=="0"
        items.append(dict(old,keys=float(old["keys"]),
                          us=(int(old["elapsed_ns"])-int(new["elapsed_ns"]))/1000))
    b=0.0 if field=="swiglu" else within(items)[0]
    a=mean(x["us"]-b*x["keys"] for x in items)
    return a,b,len(items)


def positions(row, field):
    n = int(row["n"])-1 + int(row["proposed"]) - int(row["hits"])
    if field=="swiglu":
        return n,0
    keys=int(row["key_visits"])
    x,u=int(row["inputs"]),int(row["reuse"])
    prompt=(x*(x+1)-u*(u+1))//2
    assert keys%72==0 and int(row["groups"])==72*(n+x-u)
    length=keys//72-prompt
    assert (x+1)*n<=length<=(x+192)*n
    return n,length


def summarize(pairs,a,b,field):
    n,keys=map(sum,zip(*(positions(y,field) for x,y in pairs)))
    predicted=(a*n+b*keys)/1e6
    ref=sum(float(x["decode"]) for x,y in pairs)
    actual=ref-sum(float(y["decode"]) for x,y in pairs)
    return dict(positions=n, keys=keys if field=="attention" else "",
                intercept_us=round(a,6), slope_us=round(b,6),
                before_s=round(ref,6), estimated_saved_s=round(predicted,6),
                observed_saved_s=round(actual,6), residual_s=round(actual-predicted,6))


def estimate(folder,field,stages):
    data=read(folder/"dev/bursts.csv")
    coef={name:fit(data,field,name) for name in sorted({r[field] for r in data}-{"ref"})}
    assert all(count==596 for a,b,count in coef.values())
    for stage in stages:
        separate=defaultdict(lambda:defaultdict(list))
        for r in read(folder/stage/"answers.csv"):
            if r["draft"] != SINGLE:
                other=r["attention"] if field=="swiglu" else "ref"
                separate[r["port"],r["draft"],other][r[field]].append(r)
        for (port,draft,other),group in separate.items():
            for name,rows in group.items():
                if name=="ref":
                    continue
                a,b,_=coef[name]
                pairs=align(group["ref"],rows,("trial","task","digest","inputs","reuse","n","eos",
                                               "proposed","hits","w1","w2","w3","w4"))
                for trial in ("1","2","all"):
                    part=[p for p in pairs if trial=="all" or p[0]["trial"]==trial]
                    yield dict(stage=stage,port=port,draft=draft,
                               attention=name if field=="attention" else other,
                               swiglu=name if field=="swiglu" else "ref",
                               trial=trial, **summarize(part,a,b,field))


if __name__=="__main__":
    if not __debug__ or sys.argv[1:] not in (["attention"],["swiglu"],
                                            ["attention","dev"],["swiglu","dev"]):
        raise SystemExit("savings.py {attention|swiglu} [dev]")
    field=sys.argv[1]
    source=HERE.parent/("2026-12-28-nuc-"+field)/"board"
    stages=["dev"] if len(sys.argv)>2 else ["dev","unseen","history"]
    result=list(estimate(source, field, stages))
    writer=csv.DictWriter(sys.stdout, fieldnames=result[0],lineterminator="\n")
    writer.writeheader()
    writer.writerows(result)
