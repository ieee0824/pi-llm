"""Fixed-width greedy draft experiments. All speeds are estimated."""
from dataclasses import replace
from statistics import mean
import sys

from train import BASE,HERE,WORK,NAMES
sys.path.insert(0,str(BASE))
import project as p

COSTS = tuple(p.costs_from(BASE/"widths/fits.csv")[:2])
CURRENT = "old"


def read(path, seqs):
    old = p.read_heads(seqs)
    data = {name:{} for name in [CURRENT,*NAMES]}
    lines = iter(path.read_text().splitlines())
    assert next(lines)=="HISTORY BEGIN"
    for q,seq in seqs.items():
        for k in data:
            data[k][q] = []
        for i,c in enumerate(seq):
            line = next(lines)
            if c.token>=151643:
                assert line==f"STOP {q} {i}" and i==len(seq)-1
                for group in data.values():
                    group[q].append(c)
                continue
            tag,u,v,*items=line.split()
            assert tag=="ROW" and (int(u),int(v))==(q,i) and len(items)==2*len(data)
            assert p.result(items)==old[q,i][0]
            for k,group in enumerate(data.values()):
                token,prob=p.result(items[2*k:2*k+2])
                high=max((j for j in p.CUTOFFS if prob>=p.f32(j/100)),default=0)
                row=replace(c, head=token, high=high)
                group[q].append(row)
                if k==0:
                    for cut in p.CUTOFFS:
                        assert row.choose("prefer",cut)==c.choose("prefer",cut)
    assert next(lines)=="HISTORY END 717" and not list(lines)
    return data


def cost(work, multiplier=1):
    single,pair,hits=work
    one,two=COSTS
    return (single+pair)*one+pair*(two-one)*multiplier


def compute(data):
    result=[]
    questions=[]
    def work(seqs,cut):
        return {q:p.simulate(seq,"prefer",cut) for q,seq in seqs.items()}
    for cut in p.CUTOFFS:
        jobs={key:work(seqs,cut) for key,seqs in data.items()}
        totals={key:p.combine(group.values()) for key,group in jobs.items()}
        assert all(sum(t)==707 for t in totals.values())
        if cut==50:
            assert totals[CURRENT]==(149,323,235)
        for name,seqs in data.items():
            control = CURRENT if name==CURRENT else "TN-"+name[-2:]
            t=totals[name]
            actual=cost(t)
            ratio=cost(totals[control])/actual
            original=cost(totals[CURRENT])/actual
            omit=[]
            origin=[]
            matches=0
            for q,seq in seqs.items():
                # Diagnostics include every position, including those skipped
                # after a hit. They never select candidates in the rollout.
                matches += sum(c.head==seq[i+1].token for i,c in enumerate(seq[:-1]))
                a,b,h=jobs[name][q]
                assert a+b+h==len(seq)-1
                def other_time(k):
                    return cost(totals[k])-cost(jobs[k][q])
                omit.append(other_time(control)/other_time(name))
                origin.append(other_time(CURRENT)/other_time(name))
                if cut==50:
                    questions.append(dict(name=name,q=q,w1=a,w2=b,hits=h,ms=round(cost((a,b,h)),6),
                                          loo_tn=round(omit[-1],8),loo_old=round(origin[-1],8)))
            result.append(dict(name=name,cut=cut,w1=t[0],w2=t[1],hits=t[2],passes=t[0]+t[1],
                               direct_matches=matches,estimated_s=round(actual/1000,6),
                               pps=round(707000/actual,6),visible_ps=round(700000/actual,6),
                               half_pps=round(707000/cost(t,.5),6),extra_pps=round(707000/cost(t,1.5),6),
                               ratio_tn=round(ratio,8),ratio_old=round(original,8),
                               min_tn=round(min(omit),8),max_tn=round(max(omit),8),
                               min_old=round(min(origin),8),max_old=round(max(origin),8)))
    return result,questions


def decide(group,metric):
    assert len(group)==2
    ratios=[r["ratio_"+metric] for r in group]
    positive=min(ratios)>1 and mean(ratios)>=1.03 and min(r["min_"+metric] for r in group)>1
    return "yes" if positive else ("no" if max(ratios)<1 else "open")


def summarize(rows):
    for key in ("GN","TD","GD"):
        group=[r for r in rows if r["name"].startswith(key+"-") and r["cut"]==50]
        a,b=decide(group,"tn"),decide(group,"old")
        yield dict(variant=key,ratio_tn=round(mean(r["ratio_tn"] for r in group),8),
                   ratio_old=round(mean(r["ratio_old"] for r in group),8),
                   vs_tn=a,vs_old=b,eligible=int(a==b=="yes"))


def check(folder):
    seqs=p.load()
    assert sum(len(seq)-1 for seq in seqs.values())==707
    assert sum(s.token<151643 for seq in seqs.values() for s in seq[1:])==700
    data=read(folder/"history.log",seqs)
    rows,questions=compute(data)
    assert len(rows)==81 and len(questions)==90
    for filename,items in [("summary",rows),("questions",questions),("verdict",list(summarize(rows)))]:
        path=folder/(filename+".csv")
        text=p.m.csv_text(items)
        if folder==WORK and not path.exists():
            with path.open("x") as f:
                f.write(text)
        assert path.read_bytes()==text.encode(),path
    for row in rows:
        if row["cut"]==50:
            print(row["name"],row["pps"],row["visible_ps"],row["hits"],row["direct_matches"])
    for r in summarize(rows):
        print(r)


if __name__=="__main__":
    if not __debug__ or sys.argv[1:] not in ([],["--build"]):
        raise SystemExit("score.py [--build]")
    check(WORK if len(sys.argv)>1 else HERE)
