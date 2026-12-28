"""Recompute the schedule, comparisons and checks from LAN transcripts."""
from pathlib import Path
from statistics import median

import measure as m
from measure import (K3, K4, OLD, ONE, PHASES, PORTS_ALL, Capture, b, collect,
                     decisions, fresh)


def summary(rows):
    def total(s):
        return sum(x[s] for x in rows)
    pps,first,elapsed = b.summary(rows)
    continued = total("n")-len(rows)
    out = continued-total("eos")
    t = total("decode")
    passes = total("single")+total("double")
    assert passes+total("hits")==continued
    return dict(answers=len(rows),predictions=total("n"),continued=continued,
                output_continued=out,decode_s=round(t,6),pps=round(pps,6),
                output_ps=round(out/t,6),first_median_s=round(first,6),
                total_median_s=round(elapsed,6),wall_s=round(total("total"),6),
                full_output_ps=round((out+len(rows))/total("total"),6),
                single=total("single"),double=total("double"),hits=total("hits"),
                passes=passes,logical_GBs=round(m.MATRIX_BYTES*passes/1e9/t,5),
                min_pps=round(min((r["n"]-1)/r["decode"] for r in rows),5),
                max_pps=round(max((r["n"]-1)/r["decode"] for r in rows),5))


def records(groups):
    for key,rows in groups.items():
        port,draft,kernel=key
        for t in (1,2,0):
            trial=[r for r in rows if not t or r["trial"]==t]
            if trial:
                yield dict(port=port,draft=draft,kernel=kernel,trial=t or "all",**summary(trial))


def rate(rows,trial):
    return b.summary([r for r in rows if not trial or r["trial"]==trial])[0]


def pairing(base,new):
    digest = lambda r: (r["task"],r["trial"],r["inputs"],r["reuse"],r["n"],r["eos"],r["digest"])
    assert list(map(digest,base))==list(map(digest,new))
    first,second,both = [rate(new,i)/rate(base,i) for i in (1,2,0)]
    leave = []
    for q in sorted({r["task"] for r in base}):
        a,b0 = [rate([r for r in group if r["task"]!=q],0) for group in [base,new]]
        leave.append(b0/a)
    return dict(first=round(first,6),second=round(second,6),both=round(both,6),
                leave_min=round(min(leave),6),leave_max=round(max(leave),6),
                verdict=b.judge(first,second,both))


def grades(rows):
    for r in rows:
        if r["trial"]!=1:
            continue
        i = r["task"]
        try:
            source=r["output"].decode()
        except UnicodeDecodeError:
            grade,detail="invalid UTF-8",""
        else:
            grade,detail=b.samples.verify(i,source,r["eos"],fresh)
        yield dict(task=i,function=fresh.TASKS[i-1][0],n=r["n"],eos=r["eos"],
                   grade=grade,detail=detail,digest=r["digest"])


def cost(rows,single):
    assert all(r["draft"]==ONE for r in single)
    base=summary(single)
    guided=summary(rows)
    assert base["continued"]==guided["continued"]
    t1=1000*base["decode_s"]/base["continued"]
    t2=(1000*guided["decode_s"]-t1*guided["single"])/guided["double"]
    if not (0 < t1 <= t2 < 2*t1):
        print("nonphysical estimate",t1,t2,"falling back to previous costs")
        return decisions.T1,decisions.T2
    return t1,t2


def choices(t1,t2):
    data=list(decisions.strategies(t1,t2))
    selected=[]
    for mode in decisions.POLICIES:
        cases=[r for r in data if r["draft"].endswith(":"+mode)
               or mode=="copy" and r["draft"].count(":")==1]
        selected.append(min(cases,key=lambda r:r["projected_s"])["draft"])
    return data,list(dict.fromkeys([OLD,*selected,"1:50:prefer"]))


def phase_run(session,phase,conditions):
    groups=collect(session,phase,conditions)
    public = ("port","draft","kernel","trial","task","inputs","reuse","n","eos","first",
              "decode","total","single","double","hits","jobs","rows","slices","overlap",
              "entered","n1","n2","n4","checked","digest")
    session.table(phase+"/answers",({k:r.get(k,"") for k in public}
                                     for rows in groups.values() for r in rows))
    session.table(phase+"/summary",records(groups))
    if phase in ("fresh","history","kernels","policy"):
        base=next(iter(groups.values()))
        session.table(phase+"/paired", (dict(port=p,draft=d,kernel=k,**pairing(base,rows))
                                        for (p,d,k),rows in groups.items()))
        if phase=="fresh":
            session.table(phase+"/grades",grades(base))
        if phase=="history":
            assert all(summary(rows)["continued"]==948 for rows in groups.values())
    return groups


def run(session,until):
    session.setup()
    if until=="setup": return
    phase_run(session,"shadow",[(p,OLD,K4) for p in PORTS_ALL])
    if until=="shadow": return
    m.micro(session)
    if until=="micro": return
    kernels=phase_run(session,"kernels",[(p,OLD,K4) for p in PORTS_ALL])
    port=max(kernels,key=lambda k:rate(kernels[k],0))[0]
    print("development kernel",port,flush=True)
    if until=="kernels": return
    controls=phase_run(session,"controls",[("mix",ONE,K4),(port,ONE,K4),(port,OLD,K3)])
    t1,t2=cost(kernels[port,OLD,K4],controls[port,ONE,K4])
    forecasts,options=choices(t1,t2)
    session.table("controls/forecasts",forecasts)
    print(f"measured-cost estimates {t1:.4f} ms {t2:.4f} ms",options,flush=True)
    if until=="controls": return
    policy=phase_run(session,"policy",[(port,d,K4) for d in options])
    draft=max(policy,key=lambda k:rate(policy[k],0))[1]
    print("development choice",port,draft,flush=True)
    if until=="policy": return
    baseline=("mix",OLD,K4)
    chosen=(port,draft,K4)
    tests=[baseline,(port,OLD,K4),("mix",draft,K4),chosen,("mix",ONE,K4),(port,ONE,K4)]
    confirmed=phase_run(session,"fresh",tests)
    print("new 8 questions",pairing(confirmed[baseline],confirmed[chosen]),flush=True)
    if until=="fresh": return
    history=phase_run(session,"history",[baseline,chosen])
    print("original 12 questions",summary(history[chosen]),flush=True)


if __name__=="__main__":
    p=m.argparse.ArgumentParser(description=__doc__)
    p.add_argument("--until",choices=PHASES,default=PHASES[-1])
    p.add_argument("--live",action="store_true",help="use the configured direct cable for missing logs")
    p.add_argument("--root",type=Path)
    a=p.parse_args()
    run(Capture(a.root or (m.WORK if a.live else m.HERE)/"board",a.live),a.until)
