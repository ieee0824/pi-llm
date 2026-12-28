"""One direct-link measurement at a time. Without --live, only replay saved data."""
import argparse
import csv
from itertools import combinations
import json
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
WORK = HERE.parents[1]/"build/nuc/attention"
STEPS = HERE.parent/"2026-12-28-nuc-3b-multistep"
sys.path.insert(0,str(STEPS))
import step_board as s
from step_board import b, m, arrivals, calibrate, compare25
import unseen
from context import within

MODES = ("ref","sse","zmm","soft")
LENGTHS = (128,192,256,1024)
STAGES = ("setup","shadow","micro","dev","unseen","history")
SINGLE = s.PORT, m.ONE


def micro(cap):
    order = [(i,n,mode) for i in range(1,9) for direction in [1 if i%2 else -1]
             for n in LENGTHS[::direction] for mode in MODES[::direction]]
    commands = ["/vstate", *[f"/attnmicro {name} {n}" for i,n,name in order], "/vstate"]
    text = cap.query("micro", [], commands)
    assert b.context(text,2) == m.BASE_STATE
    direct = [x for x in m.lines(text) if x.startswith("ATTNMICRO ")]
    echo = [x for x in m.lines(text) if x.startswith("NUC ATTNMICRO ")]
    assert echo == ["NUC "+x for x in direct]
    values = {(n,k):[] for n in LENGTHS for k in MODES}
    rows = []
    for (trial,n,mode),line in zip(order,direct,strict=True):
        fields = line.split()
        assert fields[:3] == ["ATTNMICRO",mode,str(n)]
        reps,ticks,checked,restored = map(int,fields[3:])
        assert reps == (8191+n)//n and ticks > 0 and checked == 2*(1024+8*n)
        assert restored == (reps+1 if mode in ("zmm","soft") else 0)
        cost = ticks/(reps*n)
        values[n,mode].append(cost)
        rows.append(dict(trial=trial,keys=n,mode=mode,reps=reps,ticks=ticks,checked=checked,
                         restored=restored,ticks_per_key=round(cost,6)))
    cap.table("micro-raw", rows)
    out = []
    for (n,mode),costs in values.items():
        assert len(costs) == 8
        ratios = [x/y for x,y in zip(values[n,"ref"],costs,strict=True)]
        r = dict(keys=n,mode=mode)
        for what,sequence in [("ticks",costs),("paired",ratios)]:
            r.update({f"{what}_{f.__name__}":round(f(sequence),6) for f in (min,median,max)})
        out.append(r)
        if n == 192:
            print("192 keys",mode,"ticks/key",r["ticks_median"],"paired",r["paired_median"],flush=True)
    cap.table("micro",out)


def receipts(text,mode,rows,limit):
    lines = m.lines(text)
    assert [r for r in lines if r.startswith("ATTENTION ")] == ["ATTENTION "+mode]
    raw = [r for r in lines if r.startswith("ATTNSTATS ")]
    assert [r for r in lines if r.startswith("NUC ATTNSTATS ")] == ["NUC "+r for r in raw]
    for r,reply in zip(rows,raw,strict=True):
        tag,name,*fields = reply.split()
        assert (tag,name) == ("ATTNSTATS",mode)
        g,k,saves,checked,failed = map(int,fields)
        assert not failed
        inputs,reused = r["inputs"],r["reuse"]
        end = inputs+r["n"]-1
        extra = r["proposed"]-r["hits"]
        groups = (end-reused+extra)*72
        lower = (end*(end+1)-reused*(reused+1))//2
        if mode=="ref":
            assert g==k==0
        else:
            assert g==groups and k%72==0
            assert lower+extra*(inputs+2) <= k//72 <= lower+extra*(inputs+limit-1)
        assert saves == (g if mode.removeprefix("check-") in ("zmm","soft") else 0)
        assert checked == (g*1024 if mode.startswith("check-") else 0)
        r.update(attention=mode,groups=g,key_visits=k,restored=saves,compared=checked)


def prompts(stage):
    if stage!="unseen":
        return s.prompts(stage)
    ids = json.loads(unseen.INPUTS.read_text())
    return [(i,q,seq) for i,(q,seq) in enumerate(zip(unseen.questions(),ids,strict=True),1)],192,{}


def measured_bursts(qs,rows,path):
    bursts=list(calibrate.events(qs,rows,path))
    for r in rows:
        items=[x for x in bursts if x["task"]==r["task"]]
        total=(r["inputs"]*(r["inputs"]+1)-r["reuse"]*(r["reuse"]+1))//2
        for event in items:
            width=event["width"]
            keys=r["inputs"]+event["start"]+(width+1)/2
            total+=int(keys*width)
            event.update(keys=keys,us=event["elapsed_ns"]/1000,attention=r["attention"])
        if r["attention"]!="ref":
            assert total*72==r["key_visits"],(r["task"],total,r["key_visits"])
    return bursts


def slopes(bursts):
    for mode in MODES:
        for (port,draft),width in [(SINGLE,1),(s.CONTROL,1),(s.CONTROL,2)]:
            subset = [x for x in bursts if (x["attention"],x["draft"],x["width"])==(mode,draft,width)]
            for t in (1,2,0):
                slope,r2,count=within([v for v in subset if not t or v["trial"]==t])
                yield dict(attention=mode,draft=draft,width=width,trial=t or "all",count=count,
                           us_per_key=round(slope,6),r2=round(r2,6),per_position=round(slope/width,6))


def grade(group,dataset=unseen):
    for r in group:
        if r["trial"]!=1:
            continue
        q=r["task"]
        try:
            code=r["output"].decode()
        except UnicodeDecodeError:
            result,detail="invalid UTF-8",""
        else:
            result,detail=b.samples.verify(q,code,r["eos"],dataset)
        yield dict(task=q,name=dataset.TASKS[q-1][0],n=r["n"],eos=r["eos"],grade=result,
                   detail=detail,digest=r["digest"])


def run(cap,stage,conditions,*,gate_receipts=None,gate_pair=None,question_set=prompts):
    """Share the same prompts, transcript verification and timing with the SwiGLU study."""
    gate = gate_receipts is not None
    assert gate == (gate_pair is not None)
    tasks,limit,refs = question_set(stage)
    groups = {}
    work = {}
    bursts = []
    checks = stage=="shadow"
    for trial,direction in enumerate((1,) if checks else (1,-1),1):
        qs=tasks[::direction]
        for condition in list(dict.fromkeys(conditions))[::direction]:
            port,draft,mode,*extra = condition
            assert len(extra)==int(gate)
            opts=["--kernel",s.K4,"--port",port,"--draft",draft,"--attention",mode,
                  "--reuse","--length",str(limit),"--timing"]
            if gate:
                opts.extend(["--swiglu",extra[0]])
            if not checks:
                opts.append("--code")
            cmds=["/status","/vstate"]
            for _,question,_ in qs:
                cmds.extend(["/ask "+json.dumps(question,ensure_ascii=False),
                             "/stats","/avx","/pool","/ports","/attnstats"])
                if gate:
                    cmds.append("/glustats")
            cmds.append("/vstate")
            name=f"{stage}/{trial}-{port}-"+draft.replace(":","-")+"-"+mode
            if gate:
                name+="-"+extra[0]
            path=cap.root/(name+".log")
            if stage=="dev" and cap.live and not path.exists():
                arrivals.capture(cap.exe,path,opts,cmds)
            text=cap.query(name,opts,cmds)
            rows=s.parse(text,qs,limit,refs,trial,port,draft,False)
            receipts(text,mode,rows,limit)
            if gate:
                gate_receipts(text, extra[0], rows)
            if stage=="dev":
                items=measured_bursts(qs,rows,path.with_suffix(".times"))
                if gate:
                    for item in items:
                        item["swiglu"]=extra[0]
                bursts.extend(items)
            for row in rows:
                key=(row["task"],draft)
                repeated=tuple(row[k] for k in ("proposed","hits","w1","w2","w3","w4"))
                assert repeated==work.setdefault(key,repeated),(name,key,"different proposal work")
                if mode!="ref":
                    key=(trial,row["task"],draft,"keys")
                    assert row["key_visits"]==work.setdefault(key,row["key_visits"])
            groups.setdefault(condition,[]).extend(rows)
            result=s.summary(rows)
            print(name,"pps",result["pps"],"tokens/s",result["output_ps"],
                  "FP32 checked",sum(x["compared"]+x.get("glu_compared",0) for x in rows),flush=True)
    answers=[{k:v for k,v in row.items() if k not in ("output","lanes")}
             for g in groups.values() for row in g]
    cap.table(stage+"/answers",answers)
    if stage=="dev":
        cap.table(stage+"/bursts",bursts)
        if not gate:
            cap.table(stage+"/slopes",slopes(bursts))
    data=[]
    for (p,d,a,*extra),rows in groups.items():
        if stage=="history":
            assert (s.summary(rows)["continued"],s.summary(rows)["output_continued"])==(948,924)
        for trial in ((1,) if checks else (1,2,0)):
            g = [r for r in rows if not trial or r["trial"]==trial]
            keys = dict(port=p,draft=d,attention=a)
            if gate:
                keys["swiglu"]=extra[0]
            data.append(dict(**keys,trial=trial or "all",**s.summary(g)))
    cap.table(stage+"/summary",data)
    if not checks and gate:
        cap.table(stage+"/contrasts",gate_pair(groups))
    elif not checks and len(groups)>1:
        cap.table(stage+"/contrasts",(dict(base_port=x[0],base_draft=x[1],base_attention=x[2],
            port=y[0],draft=y[1],attention=y[2],**compare25.pairing(groups[x],groups[y]))
            for x,y in combinations(groups,2)))
    if stage=="unseen":
        cap.table(stage+"/grades",grade(next(iter(groups.values()))))
    return groups


def locked(root):
    # One already-completed development study. Never select using confirmation.
    with (root/"policy/summary.csv").open() as f:
        rows = [r for r in csv.DictReader(f) if r["trial"]=="all"]
    assert len(rows)>=4 and all(int(r["continued"])==1414 for r in rows)
    best=max(rows,key=lambda r:float(r["pps"]))
    return best["port"],best["draft"]


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--until",choices=STAGES,required=True)
    parser.add_argument("--root",type=Path)
    parser.add_argument("--live",action="store_true")
    args=parser.parse_args()
    study=s.WORK if args.live else STEPS
    cap=m.Capture(args.root or (WORK if args.live else HERE)/"board",args.live,
                  exe=WORK/"pillm",vnni_ok=s.CHECK)
    cap.setup()
    if args.until=="setup": return
    run(cap,"shadow",[(*s.CONTROL,"ref"),*[( *s.CONTROL,"check-"+k) for k in MODES[1:]]])
    if args.until=="shadow": return
    micro(cap)
    if args.until=="micro": return
    dev=run(cap,"dev",[(*pd,mode) for pd in (SINGLE,s.CONTROL) for mode in MODES])
    a=max(MODES,key=lambda mode:s.summary(dev[(*s.CONTROL,mode)])["pps"])
    print("locked attention",a,flush=True)
    if args.until=="dev": return
    k=locked(study/"board")
    order=[(*pd,mode) for pd in (s.CONTROL,k) for mode in ("ref",a)]
    print("locked matrix and draft",k,flush=True)
    for stage in ("unseen","history"):
        study_groups=run(cap,stage,order)
        baseline=study_groups[(*k,"ref")]
        best=study_groups[(*k,a)]
        print(stage,s.summary(best),flush=True)
        if a!="ref":
            print(stage,"within K",compare25.pairing(baseline,best),flush=True)
        if args.until==stage: return


if __name__=="__main__":
    main()
