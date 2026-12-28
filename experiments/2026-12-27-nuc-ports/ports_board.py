"""Replay by default. --live runs only on the existing, isolated NUC link."""
import argparse
import csv
import hashlib
import json
from pathlib import Path
from statistics import median

from audit_ports import (BLOCK, GUIDE, GUIDE_MODE, HERE, KERNEL, MODEL, PORTS,
                         PREV, UNFUSED, events, frames, preflight, report, result)
from board import capture, SHA, WEIGHTS
import contention
import micro
import samples

CLI=samples.ROOT/"build/nuc/ports/pillm"
DEV=(1,2,5,6)
CHECK="MICROCHECK 80 27440 90"


def save(path,args,commands,live):
    # Never overwrite or append to a result, including a truncated trace.
    if live and not path.exists():
        # Allow time for the manual USB hand-off only on the first probe.
        wait="2h" if path.name=="probe.log" else "12m"
        capture(path,args,commands,executable=CLI,timeout=wait)
    return path.read_text()


def context(text,count):
    lines=[s.removeprefix("> ") for s in text.splitlines()]
    states=[s for s in lines if s.startswith("VSTATE ")]
    assert len(states)==count and len(set(states))==1,"CPU state changed or missing"
    fields=states[0].split()[1:]
    assert all(s.isascii() and s.isdecimal() for s in fields)
    hw,em,fx,os,xcr,cap,mask,size=map(int,fields)
    assert hw==1 and em==0 and fx==1 and os in (0,1)
    assert xcr&1 and cap&7==7 and not xcr&~cap
    assert (mask,size) in ((0,0),(4,832),(228,2688))
    if mask:
        assert (xcr&224==0 if mask==4 else xcr&231==231)
        assert xcr&6!=4 and xcr&24 in (0,24) and not xcr&~0x2ff
    return xcr,cap,mask,size


def probe(folder,live):
    if live:
        if not CLI.is_file():
            raise FileNotFoundError(CLI)
        with (samples.ROOT/WEIGHTS).open("rb") as f:
            if hashlib.file_digest(f,"sha256").hexdigest()!=SHA:
                raise ValueError("wrong weights")
        folder.mkdir(exist_ok=False,parents=True)
    text=save(folder/"probe.log",[],["/vstate","/microcheck","/vstate","/topo",
                                     "/clock","/poolcheck","/vstate"],live)
    xcr,cap,mask,size=context(text,3)
    print("BSP",hex(xcr),"supported",hex(cap),"save",hex(mask),size,
          "micro on",("BSP" if mask else "AP"),flush=True)
    lines=[s.removeprefix("> ") for s in text.splitlines()]
    assert CHECK in lines and lines.count("DETACHED")==1
    state,=[s for s in lines if s.startswith("MODEL ")]
    clock,=[s.split()[1:] for s in lines if s.startswith("CLOCK ")]
    assert len(clock)==5 and all(v.isdecimal() and int(v)>0 for v in clock)
    pool="POOL OK" in lines
    # An unsupported event mode can be isolated from sync MP. A bad
    # vector result or restoration failure cannot be treated as optional.
    optional={"ERROR pool unsupported","ERROR pool startup","ERROR pool event",
              "ERROR pool rendezvous","ERROR pool cpus"}
    if mask==0:
        assert not pool
        optional.add("ERROR pool bsp")
    errors=[s for s in lines if s.startswith("ERROR ") and s!="ERROR topology"]
    assert (not errors if pool else len(errors)==1 and errors[0] in optional),errors
    t=[s for s in lines if s.startswith("TOPO ")]
    if t:
        assert len(t)==1 and "ERROR topology" not in lines
        contention.topology(t[0])
    else:
        assert "ERROR topology" in lines
    if state.startswith("MODEL none "):
        text=save(folder/"load.log",["--model",WEIGHTS,"--kernel",UNFUSED],[],live)
        assert "LOADED "+MODEL in text.splitlines()
        assert list(events(text))==["KERNEL "+UNFUSED,f"MODEL {MODEL} {UNFUSED}","DETACHED"]
    else:
        assert state.startswith("MODEL "+MODEL+" "),state
    print("model verified; pool supported",pool,"2C4T topology",bool(t),flush=True)
    return pool,bool(t)


def run_micro(folder,live,topology):
    cmds=["/vstate","/microcheck"]+[f"/micro {v} {n} {s}" for v,n,s in micro.order(micro.LATEST)]+["/vstate"]
    text=save(folder/"micro.log",[],cmds,live)
    assert context(text,2)==context((folder/"probe.log").read_text(),3)
    tables={"micro":list(micro.table(text,False))}
    if topology:
        cmds=["/topo","/clock"]+["/contend "+" ".join(t) for t in contention.order(False)]
        text=save(folder/"smt.log",[],cmds,live)
        tables["smt"]=list(contention.table(text,False))
    for key,rows in tables.items():
        if live:
            with (folder/(key+".csv")).open("x") as f:
                csv.writer(f,lineterminator="\n").writerows(rows)
        print("verified",key,len(rows)-1,"conditions",flush=True)


def prompts(stage):
    if stage in ("dev","history"):
        old="dev" if stage=="dev" else "confirm"
        qs=preflight.questions(old)
        ids=json.loads((PREV/"inputs.json").read_text())[old]
        chosen=DEV if stage=="dev" else range(1,13)
    else:
        assert stage=="confirm"
        qs=list(samples.questions())
        ids=json.loads((HERE/"inputs.json").read_text())
        chosen=range(1,9)
    return [(i,qs[i-1],ids[i-1]) for i in chosen]


def plan(stage,winners=None,pool=False):
    assert stage in ("dev","confirm","history","control")
    cases=[] if stage=="control" else [(UNFUSED,"plain")]
    for k in (BLOCK,GUIDE):
        if stage=="control":
            names=dict.fromkeys(("default","stock",winners[GUIDE],winners[BLOCK]))
        else:
            names=PORTS if stage=="dev" else ("stock",winners[k])
        cases.extend((k,p) for p in names)
    if stage in ("confirm","history") and pool:
        cases.extend((KERNEL[m],winners[GUIDE]) for m in "BC")
    for trial in (1,2):
        for kernel,port in cases[::1 if trial==1 else -1]:
            yield trial,kernel,port


def session(text,kernel,port,qs,limit,trial,*,vm=False,draft_percent=80):
    it=iter(events(text))
    assert next(it)=="REUSE 1"
    assert next(it)=="KERNEL "+kernel
    if kernel!=UNFUSED and port!="default":
        assert next(it)=="PORT "+port
    if kernel in GUIDE_MODE:
        assert 1 <= draft_percent <= 100 and next(it)==f"DRAFT 1 {draft_percent}"
    for _ in range(2):
        assert next(it)==f"MODEL {MODEL} {kernel}"
    rows=[]
    prev=[]
    for task,_,ids in qs:
        r=result(it,kernel,port,task,ids,prev,limit)
        rows.append(dict(r,trial=trial))
        prev=ids
    assert next(it)==("BYE" if vm else "DETACHED") and not list(it)
    return rows


def summary(rows):
    return (sum(r["n"]-1 for r in rows)/sum(r["decode"] for r in rows),
            median(r["first"] for r in rows),median(r["total"] for r in rows))


def speed(rows,k,p,trial=0):
    return summary([r for r in rows if r["kernel"]==k and r["port"]==p and trial in (0,r["trial"])])[0]


def choose(dev):
    # Stable iteration order resolves ties without consulting the holdout.
    return {k:max(PORTS[1:],key=lambda p:speed(dev,k,p)) for k in (BLOCK,GUIDE)}


def judge(first,second,pooled):
    if min(first,second)>1 and pooled>=1.03:
        return "supported"
    if max(first,second)<=1:
        return "against"
    return "hold"


def compare(rows,k,port):
    ratios=[speed(rows,k,port,i)/speed(rows,k,"stock",i) for i in (1,2,0)]
    verdict=judge(*ratios)
    gains=[v-1 for v in ratios]
    print(k,port,"rate change",*(f"{g:+.3%}" for g in gains),verdict)
    return verdict


def model(folder,stage,live,winners=None,pool=False):
    development=stage in ("dev","control")
    tests=prompts("dev" if development else stage)
    limit=128 if development else 192
    source=list(frames((PREV/"board/A.log").read_text())) if development else None
    return series(folder,stage,live,tests,limit,plan(stage,winners,pool),source)


def series(folder,stage,live,tests,limit,schedule,source=None):
    results,reference,counts=[],{},{}
    for trial,kernel,port in schedule:
        path=folder/f"{stage}-{trial}-{kernel}-{port}.log"
        if stage=="history":
            # The original regular and guided runs used the same inputs.
            ref=("W" if kernel in GUIDE_MODE else "A")+str(trial)
            old=(PREV/f"board/{ref}.log").read_text()
            archived=list(frames(old))
            expected=[tuple(map(int,s.split()[1:3])) for s in events(old) if s.startswith("STATS ")]
        args=["--kernel",kernel,"--reuse","--code","--timing","--length",str(limit)]
        if kernel!=UNFUSED and port!="default":
            args+=["--port",port]
        if kernel in GUIDE_MODE:
            args+=["--draft","1:80"]
        qs=tests[::1 if trial==1 else -1]
        cmds=["/status"]
        for _,q,_ in qs:
            cmds+=["/ask "+json.dumps(q,ensure_ascii=False),"/stats","/avx","/pool","/ports"]
        text=save(path,args,cmds,live)
        runs=session(text,kernel,port,qs,limit,trial)
        trace=list(frames(text))
        assert len(trace)==len(qs)
        for index,(r,wire) in enumerate(zip(runs,trace,strict=True)):
            q=r["task"]
            if stage=="history":
                assert len(archived)==len(expected)==len(runs)==12
                assert wire==archived[index] and expected[index]==(r["proposed"],r["hits"]),(path,q)
            if source is not None:
                assert wire==source[q-1],("archived baseline mismatch",path,q)
            assert r["digest"]==reference.setdefault(q,r["digest"]),("prediction mismatch",path,q)
            key=(q,trial,kernel in GUIDE_MODE)
            fields=[r[f] for f in ("inputs","reuse","n","proposed","hits","rows")]
            assert fields==counts.setdefault(key,fields),("work mismatch",path,q)
        print(path.stem,"pps, first, total",*(f"{v:.4f}" for v in summary(runs)),flush=True)
        results.extend(runs)
    if live:
        with (folder/(stage+".csv")).open("x") as f:
            report(results,f)
    print(stage,"answers",len(results),"predictions",sum(r["n"] for r in results))
    return results


def run(folder,live=False):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    pool,topo=probe(folder,live)
    run_micro(folder,live,topo)
    dev=model(folder,"dev",live)
    winners=choose(dev)
    print("selected on development only",winners,flush=True)
    if live:
        with (folder/"selection.json").open("x") as f:
            json.dump(winners,f,indent=2)
    else:
        assert json.loads((folder/"selection.json").read_text())==winners
    hold=model(folder,"confirm",live,winners,pool)
    for k,p in winners.items():
        compare(hold,k,p)
    for k,p in dict.fromkeys((r["kernel"],r["port"]) for r in hold):
        print("pooled",k,p,f"{speed(hold,k,p):.5f}")
    for row in grades(hold):
        print(row["task"],(row["grade"],row["detail"]))
    return dev,hold


def grades(hold,dataset=samples):
    # Correctness of generated code is separate from equality of inference.
    for row in hold:
        if row["trial"]!=1 or row["kernel"]!=UNFUSED:
            continue
        i=row["task"]
        group=[s for s in hold if s["task"]==i]
        assert {s["digest"] for s in group}=={row["digest"]}
        try:
            answer=row["output"].decode("utf-8")
        except UnicodeDecodeError:
            grade,detail="invalid UTF-8",""
        else:
            grade,detail=samples.verify(i,answer,row["eos"],dataset)
        yield dict(task=i,function=dataset.TASKS[i-1][0],answers=len(group),predictions=row["n"],
                   stop="eos" if row["eos"] else "limit",grade=grade,detail=detail,digest=row["digest"])


def history(folder,live=False):
    # Re-audit the selection and independent holdout before running old tasks.
    # Never consult the older benchmark to change the two selected kernels.
    dev,hold=run(folder)
    pool=any(r["kernel"]==KERNEL["C"] for r in hold)
    target=folder/"history"
    if live:
        target.mkdir(exist_ok=False)
    runs=model(target,"history",live,choose(dev),pool)
    for k,p in dict.fromkeys((r["kernel"],r["port"]) for r in runs):
        group=[r for r in runs if r["kernel"]==k and r["port"]==p]
        assert len(group)==24 and sum(r["n"] for r in group)==972
        guesses=sum(r["proposed"] for r in group)
        hits=sum(r["hits"] for r in group)
        assert (guesses,hits)==((350,300) if k in GUIDE_MODE else (0,0))
        print("prior 12 tasks",k,p,round(speed(group,k,p),6))
    return runs


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder",type=Path)
    parser.add_argument("--live",action="store_true",help="start a new run on the existing isolated cable")
    parser.add_argument("--history",action="store_true",help="repeat the prior 12 questions after confirmation")
    args=parser.parse_args()
    (history if args.history else run)(args.folder,args.live)
