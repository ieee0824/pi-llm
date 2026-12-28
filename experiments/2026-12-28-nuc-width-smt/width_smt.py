"""Run one NUC session at a time or replay the original transcripts."""
import argparse
import hashlib
import json
from pathlib import Path
from statistics import median, mean
import sys

HERE=Path(__file__).resolve().parent
WORK=HERE.parents[1]/"build/nuc/width-smt"
sys.path.insert(0,str(HERE.parent/"2026-12-28-nuc-3b-multistep"))
import step_board as s
from step_board import arrivals, b, calibrate, m, compare25 as cmp
CLI_SHA="e170052a99895f8b83e5bab766927ffba64750d2a5dac4c0d2a69a3f16a5c1b9"
PORTS={"W":"zwordpf","B":"zbytepf","N":"zword"}
DRAFTS={"S":m.ONE,"D":s.CONTROL[1]}
ORDER=("W4S","W3S","B4S","N4S","N4D","B4D","W3D","W4D")


def config(name):
    p,k,d=name
    return PORTS[p],DRAFTS[d],{"3":m.K3,"4":m.K4}[k]


def sample(cap,key,trial):
    tasks,limit,refs=s.prompts("dev")
    assert [i for i,q,ids in tasks]==[1,2,5,6] and limit==128
    qs=tasks[::1 if trial==1 else -1]
    port,draft,kernel=config(key)
    opts=["--kernel",kernel,"--port",port,"--reuse","--timing","--draft",draft,
          "--length",str(limit),"--code"]
    cmds=["/status","/vstate"]
    for _,q,_ in qs:
        cmds.extend(["/ask "+json.dumps(q,ensure_ascii=False),"/stats","/avx","/pool","/ports"])
    cmds.append("/vstate")
    name=f"{trial}-{key}"
    path=cap.root/(name+".log")
    if cap.live and not path.exists():
        arrivals.capture(cap.exe,path,opts,cmds)
    text=cap.query(name,opts,cmds)
    assert b.context(text,2)==m.BASE_STATE
    rows=m.decode(text,qs,kernel,port,draft,limit,trial)
    for r,frame in zip(rows,b.frames(text),strict=True):
        assert frame==refs[r["task"]],(key,r["task"],"top two or bytes")
        r.update(w1=r["single"],w2=r["double"],w3=0,w4=0)
    events=list(calibrate.events(qs,rows,path.with_suffix(".times")))
    stats=cmp.summary(rows)
    assert (stats["predictions"],stats["continued"],stats["output_continued"])==(302,298,295)
    print(name,stats["pps"],stats["output_ps"],stats["single"],stats["double"],
          "state checks",sum(r["entered"] for r in rows),flush=True)
    return rows,events


def aligned(events):
    return [(r["trial"],r["task"],r["start"],r["end"],r["width"],r["hits"]) for r in events]


def summarize(groups):
    for key,rows in groups.items():
        port,draft,kernel=config(key)
        for t in (1,2,0):
            g=[r for r in rows if not t or r["trial"]==t]
            yield dict(condition=key,port=port,kernel=kernel,draft=draft,trial=t or "all",
                       **cmp.summary(g),state_checks=sum(r["entered"] for r in g),
                       max_drift_ms=max(abs(r["drift_ms"]) for r in g))


def paired(groups):
    for d in DRAFTS:
        for base,new in (("W3","W4"),("W4","B4"),("W4","N4")):
            row=cmp.pairing(groups[base+d],groups[new+d])
            row.pop("verdict")
            yield dict(base=base+d,new=new+d,**row)


def interaction(groups):
    for trial in (1,2,0):
        def rate(k):
            return cmp.rate(groups[k],trial)
        ratio=lambda d:rate("W4"+d)/rate("W3"+d)
        yield dict(trial=trial or "all",single=round(ratio("S"),7),
                   draft=round(ratio("D"),7),interaction=round(ratio("D")/ratio("S"),7))


def intervals(events):
    for k,items in events.items():
        ref=events["W4"+k[-1]]
        assert aligned(items)==aligned(ref)
        for t in (1,2,0):
            for w in ([1] if k[-1]=="S" else [1,2]):
                pairs=[(r["elapsed_ns"]/1e6,base["elapsed_ns"]/r["elapsed_ns"])
                       for r,base in zip(items,ref,strict=True) if r["width"]==w and (not t or r["trial"]==t)]
                xs,ratios=zip(*pairs)
                yield dict(condition=k,trial=t or "all",width=w,n=len(xs),
                           min_ms=min(xs),median_ms=median(xs),mean_ms=round(mean(xs),6),
                           max_ms=max(xs),paired_to_W4=round(median(ratios),6))


def run(cap,limit=16):
    groups,events={},{}
    count=0
    for trial,direction in ((1,1),(2,-1)):
        for key in ORDER[::direction]:
            if (cap.live and (cap.root.parent/"stop").exists()) or count==limit:
                print("paused after",count,flush=True)
                return
            rows,items=sample(cap,key,trial)
            groups.setdefault(key,[]).extend(rows)
            events.setdefault(key,[]).extend(items)
            count+=1
    cap.table("answers",(dict(condition=k,**{a:v for a,v in r.items() if a not in ("output","lanes")})
                         for k,rows in groups.items() for r in rows))
    cap.table("summary",summarize(groups))
    cap.table("paired",paired(groups))
    cap.table("interaction",interaction(groups))
    cap.table("intervals",intervals(events))
    print("verified",sum(len(g) for g in groups.values()),"answers",flush=True)


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--live",action="store_true")
    p.add_argument("--limit",type=int,choices=range(1,17),default=16)
    args=p.parse_args()
    cap=m.Capture((WORK if args.live else HERE)/"board",args.live)
    if cap.live:
        with cap.exe.open("rb") as f:
            assert hashlib.file_digest(f,"sha256").hexdigest()==CLI_SHA
    run(cap,args.limit)
