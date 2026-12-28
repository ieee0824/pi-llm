"""Estimate context-dependent elapsed time from previous real NUC measurements.

A within-request slope is descriptive. Time, heat, LAN and response contents
can all co-vary with position. This is not a profile of the Attention kernel.
"""
from collections import defaultdict
import csv
from pathlib import Path
from statistics import mean,median
import sys

HERE = Path(__file__).resolve().parent
STEPS = HERE.parent/"2026-12-28-nuc-3b-multistep"
sys.path.insert(0,str(STEPS))
import project as p
from widths import m, PREV


def read(path):
    with path.open() as f:
        return list(csv.DictReader(f))


def write(name, data):
    rows = list(data)
    with (HERE/(name+".csv")).open("w",newline="") as f:
        writer=csv.DictWriter(f,fieldnames=rows[0],lineterminator="\n")
        writer.writeheader()
        writer.writerows(rows)


def observed():
    root = STEPS/"widths"
    by_request = defaultdict(list)
    for r in read(root/"bursts.csv"):
        by_request[int(r["trial"]),r["draft"],int(r["task"])].append(r)
    assert len(by_request) == 32
    records = []
    for ans in read(root/"answers.csv"):
        trial,draft,q = int(ans["trial"]),ans["draft"],int(ans["task"])
        rows = by_request.pop((trial,draft,q))
        prompt = int(ans["inputs"])
        index = hits = total = proposals = 0
        widths = [0]*4
        for row in rows:
            start,end,w,h,ns = [int(row[k]) for k in ("start","end","width","hits","elapsed_ns")]
            assert index == start and end-start == h+1 and 0<=h<w<=4 and ns>0
            assert start+w < 128
            widths[w-1]+=1
            index,hits,total,proposals = end,hits+h,total+ns,proposals+w-1
            records.append(dict(trial=trial,draft=draft,task=q,width=w,hits=h,
                 keys=prompt+start+(w+1)/2,us=ns/1000))
        assert (index,hits,proposals)==(int(ans["n"])-1,int(ans["hits"]),int(ans["proposed"]))
        assert widths==[int(ans[f"w{i}"]) for i in range(1,5)]
        assert abs(total/1e9-float(ans["arrivals_s"]))<1e-8
        assert abs((total/1e9-float(ans["decode"]))*1000-float(ans["drift_ms"]))<1e-5
    assert not by_request
    return records


def within(records):
    grouped = defaultdict(list)
    for r in records:
        group = tuple(r[k] for k in ("trial","draft","task","width","hits"))
        grouped[group].append((r["keys"],r["us"]))
    xs,ys = [],[]
    for group in grouped.values():
        if len(group) < 2:
            continue
        mx,my = map(mean,zip(*group))
        for x,y in group:
            xs.append(x-mx)
            ys.append(y-my)
    den=sum(x*x for x in xs)
    if not den:
        raise ValueError('no within-group variation')
    slope = sum(x*y for x,y in zip(xs,ys,strict=True))/den
    unfit = sum(y*y for y in ys)
    r2 = slope*slope*den/unfit if unfit else 0.
    return slope, r2, len(xs)


def contrasts(data):
    for tag,w in (("single",1),("assisted",1),("assisted",2),("assisted",3),("assisted",4)):
        values=[r for r in data if r["width"]==w and (r["draft"]==m.ONE)==(tag=="single")]
        if tag=="single":
            assert len(values)==596
        for trial,omit in [(0,0),(1,0),(2,0)]+[(0,q) for q in (1,2,5,6)]:
            subset=[r for r in values if (not trial or r["trial"]==trial) and r["task"]!=omit]
            try:
                slope,r2,n=within(subset)
            except ValueError:
                # For rare widths the leave-one subset may have no within-stratum pairs.
                if w<3:
                    raise
                slope=r2=None
                n=0
            yield dict(group=tag,width=w,trial=trial or "all",omit=omit,rows=len(subset),used=n,
                       us_per_key=round(slope,6) if n else "",r2=round(r2,6) if n else "",
                       us_per_key_position=round(slope/w,6) if n else "")


def quartiles(data):
    for trial in (1,2):
        for q in (1,2,5,6):
            group=[r for r in data if r["trial"]==trial and r["draft"]==m.ONE and r["task"]==q]
            n=len(group)//4
            slope,r2,_=within(group)
            first,last=[median(r["us"] for r in g) for g in (group[:n],group[-n:])]
            yield dict(trial=trial,q=q,first_key=int(group[0]["keys"]),last_key=int(group[-1]["keys"]),
                       quarter_n=n,first_ms=round(first/1000,7),last_ms=round(last/1000,7),gap_ms=round((last-first)/1000,6),
                       us_per_key=round(slope,6),r2=round(r2,6))


def budget(slope):
    seqs=p.load()
    prompts={i:ids for i,_,ids in m.question_set("policy")[0]}
    rows=[r for r in read(PREV/"board/policy/answers.csv") if r["draft"]=="1:50:prefer"]
    assert len(rows)==20 and {r["port"] for r in rows}=={"zwordpf"}
    exposure = 0
    for q,seq in seqs.items():
        prompt=len(prompts[q])
        i = one = two = hit = 0
        while i<len(seq)-1:
            candidate=seq[i].choose("prefer",50) if i+2<128 else p.SKIP
            w=1+int(candidate!=p.SKIP)
            exposure+=sum(prompt+i+1+j for j in range(w))
            one+=w==1
            two+=w==2
            i+=1
            if candidate==seq[i].token:
                hit+=1
                i+=1
        for r in (a for a in rows if int(a["task"])==q):
            assert [int(r[k]) for k in ("inputs","n","single","double","hits")]==[prompt,len(seq),one,two,hit]
    elapsed=sum(float(r["decode"]) for r in rows)
    n=sum(int(r["n"])-1 for r in rows)
    out=n-sum(r["eos"]=="True" for r in rows)
    assert (n,out)==(1414,1400)
    portion=slope*exposure*2/1e6
    for fraction in (0.,.25,.5,.75,1.):
        sec=elapsed-fraction*portion
        yield dict(positions=sum(int(r["single"])+2*int(r["double"]) for r in rows),
                   total_keys=2*exposure,fraction=fraction,original_s=round(elapsed,6),
                   estimated_s=round(sec,6),estimated_pps=round(n/sec,6),
                   estimated_output_ps=round(out/sec,6),gain_pct=round(100*(elapsed/sec-1),3))


if __name__=="__main__":
    if not __debug__:
        raise RuntimeError("enable assertions")
    data=observed()
    write("slopes",contrasts(data))
    write("quartiles",quartiles(data))
    primary=[r for r in data if r["draft"]==m.ONE]
    write("budget",budget(within(primary)[0]))
