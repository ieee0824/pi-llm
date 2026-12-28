"""NUC 3B one-stream comparison. Offline unless --live. Validate before continuing."""
import argparse
import csv
import hashlib
import io
import json
from pathlib import Path
from statistics import median

import decisions
from decisions import HERE, PORTS, b
import fresh
import audit_ports as audit
from check_runs import BODY

ROOT = HERE.parents[1]
WORK = ROOT/"build/nuc/25"
VNNI = ("yword","ybyte","zword","zbyte","zwordpf","zbytepf")
PORTS_ALL = ("mix",*VNNI)
K3,K4 = b.KERNEL["B"],b.KERNEL["C"]
OLD = "1:80"
ONE = "1:100:single"
MATRIX_BYTES = 1_928_560_640
VNNI_OK = "VNNICHECK 54 46368"
PHASES = ("setup","shadow","micro","kernels","controls","policy","fresh","history")
BASE_STATE = b.context((HERE/"baseline/probe.log").read_text(),2)


def csv_text(rows):
    rows = list(rows)
    out = io.StringIO()
    writer = csv.DictWriter(out, fieldnames=rows[0].keys(),lineterminator="\n")
    writer.writeheader()
    writer.writerows(rows)
    return out.getvalue()


class Capture:
    def __init__(self,root,live=False,*,exe=None,vnni_ok=VNNI_OK):
        if not __debug__:
            raise ValueError("enable assertions")
        self.root,self.live = root,live
        self.exe = exe if exe is not None else WORK/"pillm"
        self.vnni_ok = vnni_ok

    def query(self,name,opts,commands):
        path = self.root/(name+".log")
        if self.live and not path.exists():
            path.parent.mkdir(exist_ok=True,parents=True)
            b.capture(path,opts,commands,executable=self.exe,
                      timeout="2h" if name=="preflight" else "12m")
        result=path.read_text()
        assert "READY pillm-nuc/1" in result and result.count("DETACHED")==1
        # Validate any unrecognized failure even when the parser below
        # reads only a subset of the telemetry.
        list(b.events(result))
        return result

    def table(self,name,rows):
        s = csv_text(rows)
        path = self.root/(name+".csv")
        if self.live and not path.exists():
            with path.open("x") as f:
                f.write(s)
        assert path.read_text()==s, f"replay differs for {path}"

    def setup(self):
        if self.live:
            with (ROOT/b.WEIGHTS).open("rb") as f:
                assert hashlib.file_digest(f,"sha256").hexdigest()==b.SHA
        text=self.query("preflight",[],["/vstate","/topo","/clock","/poolcheck",
                          "/vnnicheck","/vstate","/microcheck","/vstate"])
        assert b.context(text,3)==BASE_STATE
        msg = lines(text)
        assert msg.count(self.vnni_ok)==msg.count(b.CHECK)==msg.count("POOL OK")==1
        topo, = [s for s in msg if s.startswith("TOPO ")]
        b.contention.topology(topo)
        clock, = [s.split()[1:] for s in msg if s.startswith("CLOCK ")]
        assert len(clock)==5 and all(int(x)>0 for x in clock)
        print("verified",topo,"state",BASE_STATE,"ticks/20ms",median(map(int,clock)),flush=True)
        model, = [s for s in msg if s.startswith("MODEL ")]
        if model.startswith("MODEL none "):
            ready = self.query("load",["--model",b.WEIGHTS,"--kernel",K4],[])
            assert "LOADED "+b.MODEL in lines(ready)
            assert list(b.events(ready))==["KERNEL "+K4,f"MODEL {b.MODEL} {K4}","DETACHED"]
        else:
            assert model.startswith("MODEL "+b.MODEL+" ")
        print("QW41 3B ready",flush=True)


def lines(text):
    return [s.removeprefix("> ") for s in text.splitlines()]


def micro(session):
    variants = ("stock",*PORTS_ALL)
    order = list(b.micro.order(variants))
    commands = [f"/micro {port} {n} {size}" for port,n,size in order]
    text = session.query("micro",[],["/vstate",*commands,"/vstate"])
    assert b.context(text,2)==BASE_STATE
    raw=lines(text)
    msgs = [s.split() for s in raw if s.startswith("MICRO ")]
    echoes = [s for s in raw if s.startswith("NUC micro ")]
    samples={}
    for key,words,echo in zip(order,msgs,echoes,strict=True):
        port,n,size=key
        assert words[:4]==["MICRO",port,str(n),size]
        ticks,count,guards=map(int,words[4:])
        panels,checks=b.micro.SETS[size]
        if size=="hot" and port.startswith("z"):
            panels*=2
        assert ticks>0 and (count,guards)==(panels,checks)
        assert echo==f"NUC micro {port} {n} {size} ticks={ticks} panels={count} restores={guards}"
        samples.setdefault(key,[]).append(ticks/count)
    data=[]
    for size in b.micro.SETS:
        for n in b.micro.WIDTHS:
            for port in variants:
                group=samples[port,n,size]
                assert len(group)==5
                base=samples["mix",n,size]
                paired=[m/v for m,v in zip(base,group,strict=True)]
                kib = {"hot":20 if port.startswith("z") else 10,"mid":640,"stream":20480}[size]
                data.append(dict(port=port,n=n,size=size,weight_kib=kib,trials=len(group),
                    minimum=round(min(group),5),median=round(median(group),5),maximum=round(max(group),5),
                    mix_over_variant=round(median(base)/median(group),6),
                    paired_min=round(min(paired),6),paired_max=round(max(paired),6)))
    session.table("micro",data)
    print("micro",len(data),"conditions",len(order),"calls",flush=True)


def decode(text,questions,kernel,port,draft,limit,trial,shadow=False):
    it=iter(b.events(text))
    model=f"MODEL {b.MODEL} {kernel}"
    for tag in ("REUSE 1","KERNEL "+kernel,"PORT "+port,"DRAFT "+draft.replace(":"," "),model,model):
        actual=next(it)
        assert actual==tag,(tag,actual)
    rows=[]
    prev=[]
    for task,_,ids in questions:
        r=b.result(it,kernel,port,task,ids,prev,limit)
        prev=ids
        single=r["n"]-1-r["hits"]-r["proposed"]
        assert single>=0
        if draft==ONE:
            assert not r["proposed"]
        rows.append(dict(r,trial=trial,draft=draft,single=single,double=r["proposed"]))
    assert list(it)==["DETACHED"]
    if shadow:
        messages=[s for s in lines(text) if s.startswith(("SHADOW ","CHECKED "))]
        row,=rows
        predictions=row["n"]-row["hits"]+row["proposed"]
        checked=BODY*(row["inputs"]-row["reuse"]+predictions-1)+151936*predictions
        assert messages==["SHADOW on",f"CHECKED {checked}","SHADOW off"], (messages,checked)
        row["checked"]=checked
    return rows


def question_set(phase):
    if phase=="shadow":
        f = next(b.frames((PORTS/"revb/pool.log").read_text()))
        return [(1,"Write Python function inc(x) that returns x+1. Code only.",
                list(map(int,f[0].split()[1:])))],6,{1:[*f[:7],"DONE limit"]}
    if phase=="fresh":
        ids=json.loads(fresh.INPUTS.read_text())
        return [(i,q,t) for i,(q,t) in enumerate(zip(fresh.questions(),ids,strict=True),1)],192,{}
    if phase=="history":
        tasks=b.prompts("history")
        trace=list(b.frames((b.PREV/"board/A1.log").read_text()))
        assert len(trace)==len(tasks)==12
        return tasks,192,{i:frame for i,frame in enumerate(trace,1)}
    qs=b.prompts("dev")
    if phase=="policy":
        ids=json.loads((b.PREV/"inputs.json").read_text())["dev"]
        qs=[(i,q,v) for i,(q,v) in enumerate(zip(b.preflight.questions("dev"),ids,strict=True),1)]
    return qs,128,dict(enumerate(b.frames(decisions.TRACE.read_text()),1))


def condition(rows):
    return (rows["port"],rows["draft"],rows["kernel"])


def collect(session,phase,conditions):
    tasks,limit,refs=question_set(phase)
    dev = decisions.load() if phase in ("kernels","policy","controls") else {}
    groups={}
    counts={}
    for trial in range(1,2 if phase=="shadow" else 3):
        direction=1 if trial==1 else -1
        qs=tasks[::direction]
        for key in list(dict.fromkeys(conditions))[::direction]:
            port,draft,kernel=key
            opts=["--kernel",kernel,"--port",port,"--reuse","--timing","--draft",draft,"--length",str(limit)]
            if phase!="shadow":
                opts.append("--code")
            check = phase=="shadow" and port in VNNI
            cmds=["/status","/vstate"]
            if check:
                cmds+=["/shadow on"]
            for _,q,_ in qs:
                cmds+=["/ask "+json.dumps(q,ensure_ascii=False),"/stats","/avx","/pool","/ports"]
            if check:
                cmds+=["/shadowstats","/shadow off"]
            cmds+=["/vstate"]
            name=f"{phase}/{trial}-{kernel[-1]}-{port}-{draft.replace(':','-')}"
            text=session.query(name,opts,cmds)
            assert b.context(text,2)==BASE_STATE
            runs=decode(text,qs,kernel,port,draft,limit,trial,check)
            for r,frame in zip(runs,b.frames(text),strict=True):
                i=r["task"]
                assert refs.setdefault(i,frame)==frame,(phase,key,i,"different top-2 or bytes")
                work=(r["n"],r["proposed"],r["hits"])
                assert work==counts.setdefault((i,draft),work),(phase,key,i,"nondeterministic work")
                if dev:
                    limit1,threshold,*mode=draft.split(":")
                    assert limit1=="1"
                    rule=mode[0] if mode else "copy"
                    expected=decisions.simulate(dev[i],rule,int(threshold))
                    assert (r["single"],r["double"],r["hits"])==expected,(phase,key,i,expected)
            print(name,"predictions",sum(r["n"] for r in runs),"pps %.4f first %.4f total %.4f"%b.summary(runs),
                  "checked",sum(r.get("checked",0) for r in runs),flush=True)
            groups.setdefault(key,[]).extend(runs)
    return groups
