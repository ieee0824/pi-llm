"""Sequential, cable-only verification. Recheck every reply before advancing."""
import argparse
from collections import Counter
import csv
import json
from pathlib import Path
from statistics import median

from widths import HERE, WORK, PREV, PORT, K4, m, b, baseline, OPTIONS
import compare25
import reserve
import arrivals
import calibrate

TRIPLE, SWAP = calibrate.PORTS
CHECK = "VNNICHECK 72 61824"
CONTROL = (PORT, calibrate.PREFER)
ORIGINAL = ("mix", "1:80")
STAGES = ["setup","shadow","micro","dev","policy","reserve","history"]


def micro(capture, name="micro", ports=(PORT,TRIPLE), widths=(3,)):
    order = []
    for t in range(5):
        for i,size in enumerate(b.micro.SETS):
            for k,w in enumerate(widths):
                for j in (0,1):
                    order.append((ports[(t+i+j+k)%2],size,w))
    text = capture.query(name, [], ["/vstate", *[f"/micro {p} {w} {size}"
                         for p,size,w in order], "/vstate"])
    assert b.context(text,2)==m.BASE_STATE
    lines = m.lines(text)
    answers = [s.split() for s in lines if s.startswith("MICRO ")]
    echoes = [s for s in lines if s.startswith("NUC micro ")]
    groups = {}
    for (p,size,w),r,s in zip(order,answers,echoes,strict=True):
        assert r[:4]==["MICRO",p,str(w),size]
        ticks,n,checks=map(int,r[4:])
        count,guards=b.micro.SETS[size]
        assert ticks>0 and (n,checks)==(count*(2 if size=="hot" else 1),guards)
        assert s==f"NUC micro {p} {w} {size} ticks={ticks} panels={n} restores={checks}"
        groups.setdefault((p,size,w),[]).append(ticks/n)
    rows=[]
    for (p,size,w),g in groups.items():
        assert len(g)==5
        speedups=[x/y for x,y in zip(groups[ports[0],size,w],g,strict=True)]
        rows.append(dict(port=p, size=size, width=w, samples=len(g),
                         minimum=round(min(g),6),median=round(median(g),6),maximum=round(max(g),6),
                         paired_min=round(min(speedups),6), paired_median=round(median(speedups),6),
                         paired_max=round(max(speedups),6)))
    capture.table(name,rows)


def counts(r, panels, depth, port):
    if port not in (TRIPLE, SWAP):
        return baseline.widths(r, panels, depth)
    prefix=r["inputs"]-r["reuse"]
    body,head=m.audit.BODY,m.audit.HEAD
    unit=body+head
    pre=[int(prefix%4==i)*body for i in (1,2,3)]+[prefix//4*body]
    pre[0]+=head
    work = [v-u for u,v in zip(pre,panels,strict=True)]
    assert all(v>=0 and v%unit==0 for v in work)
    w=[v//unit for v in work]
    assert not any(w[depth+1:])
    assert sum(i*v for i,v in enumerate(w))==r["proposed"]
    assert sum(w)+r["hits"]==r["n"]-1
    return dict(zip(("w1","w2","w3","w4"),w,strict=True))


def parse(text,qs,limit,refs,trial,port,draft,shadow):
    assert b.context(text,2)==m.BASE_STATE
    it=iter(b.events(text))
    model=f"MODEL {b.MODEL} {K4}"
    for expected in ("REUSE 1","KERNEL "+K4,"PORT "+port,
                     "DRAFT "+draft.replace(":"," "),model,model):
        got=next(it)
        assert got==expected,(got,expected)
    depth=0 if draft==m.ONE else int(draft.split(":")[0])
    rows=[]
    prev=[]
    for (i,_,ids),frame in zip(qs,b.frames(text),strict=True):
        assert refs.setdefault(i,frame)==frame,(i,port,draft,"different top two or output")
        r=m.audit.read_answer(it,"C",i,ids,prev,limit,max_draft=max(1,depth))
        tag,active,*panels=next(it).split()
        assert (tag,active)==("PORTS",port)
        histogram=counts(r,list(map(int,panels)),depth,port)
        prev=ids
        rows.append(dict(r,trial=trial,port=port,draft=draft,**histogram))
    assert list(it)==["DETACHED"]
    if shadow:
        r,=rows
        messages=[s for s in m.lines(text) if s.startswith(("SHADOW ","CHECKED "))]
        evaluated=r["n"]-r["hits"]+r["proposed"]
        num=m.BODY*(r["inputs"]-r["reuse"]+evaluated-1)+151936*evaluated
        assert messages==["SHADOW on",f"CHECKED {num}","SHADOW off"]
        r["checked"]=num
    return rows


def prompts(stage):
    if stage=="reserve":
        raw=json.loads(reserve.INPUTS.read_text())
        return [(i,q,ids) for i,(q,ids) in enumerate(zip(reserve.questions(),raw,strict=True),1)],192,{}
    if stage=="shadow":
        tasks,_,_=m.question_set("shadow")
        ref=next(b.frames((m.PORTS/"revb/pool.log").read_text()))
        assert len(ref)==18 and ref[-1]=="DONE eos"
        return tasks,32,{1:ref}
    return m.question_set(stage)


def summary(group):
    def total(field):
        return sum(r[field] for r in group)
    n=total("n")-len(group)
    out=n-total("eos")
    w=[total(f"w{i}") for i in range(1,5)]
    t=total("decode")
    assert sum(w)+total("hits")==n
    assert sum(i*c for i,c in enumerate(w))==total("proposed")
    return dict(answers=len(group),continued=n,output_continued=out,
                decode_s=round(t,6),pps=round(n/t,6),output_ps=round(out/t,6),
                first_median_s=round(median(r["first"] for r in group),6),
                total_median_s=round(median(r["total"] for r in group),6),
                wall_s=round(total("total"),6),full_output_ps=round((out+len(group))/total("total"),6),
                proposed=total("proposed"),hits=total("hits"),passes=sum(w),
                w1=w[0],w2=w[1],w3=w[2],w4=w[3],per_pass=round(n/sum(w),6),
                ms=round(t*1000/sum(w),6),logical_GBs=round(sum(w)*m.MATRIX_BYTES/1e9/t,6),
                min_pps=round(min((r["n"]-1)/r["decode"] for r in group),6),
                max_pps=round(max((r["n"]-1)/r["decode"] for r in group),6))


def scores(rows):
    for r in rows:
        if r["trial"]!=1:
            continue
        i=r["task"]
        try:
            code=r["output"].decode()
        except UnicodeDecodeError:
            grade,detail="invalid UTF-8",""
        else:
            grade,detail=b.samples.verify(i,code,r["eos"],reserve)
        yield dict(task=i,name=reserve.TASKS[i-1][0],n=r["n"],eos=r["eos"],
                   grade=grade,detail=detail,digest=r["digest"])


def run(capture,stage,conditions):
    tasks,limit,refs=prompts(stage)
    groups={}
    work={}
    bursts=[]
    for trial,direction in enumerate((1,) if stage=="shadow" else (1,-1),1):
        qs=tasks[::direction]
        for port,draft in list(dict.fromkeys(conditions))[::direction]:
            args=["--kernel",K4,"--port",port,"--draft",draft,
                  "--reuse","--timing","--length",str(limit)]
            if stage!="shadow":
                args+=["--code"]
            cmds=["/status","/vstate"]
            check=stage=="shadow" and port!="mix"
            if check:
                cmds+=["/shadow on"]
            for _,q,_ in qs:
                cmds+=["/ask "+json.dumps(q,ensure_ascii=False),"/stats","/avx","/pool","/ports"]
            if check:
                cmds+=["/shadowstats","/shadow off"]
            cmds+=["/vstate"]
            name=f"{stage}/{trial}-{port}-"+draft.replace(":","-")
            path=capture.root/(name+".log")
            if stage=="dev" and capture.live and not path.exists():
                arrivals.capture(capture.exe,path,args,cmds)
            text=capture.query(name,args,cmds)
            rows=parse(text,qs,limit,refs,trial,port,draft,check)
            if stage in ("dev","policy"):
                stamps=path.with_suffix(".times") if stage=="dev" else None
                bursts.extend(calibrate.events(qs,rows,stamps))
            for row in rows:
                key=(row["task"],draft)
                values=tuple(row[k] for k in ("proposed","hits","w1","w2","w3","w4"))
                assert values==work.setdefault(key,values),(name,key,"nondeterministic work")
            groups.setdefault((port,draft),[]).extend(rows)
            print(name, "pps",summary(rows)["pps"], "hits",summary(rows)["hits"], flush=True)
    answers=[{k:v for k,v in r.items() if k not in {"output","lanes","checked"}} | {"checked":r.get("checked","")}
             for rows in groups.values() for r in rows]
    capture.table(stage+"/answers",answers)
    if stage=="dev":
        capture.table(stage+"/bursts",bursts)
        capture.table(stage+"/costs",calibrate.fit(bursts))
    data=[]
    for (p,d),rows in groups.items():
        if stage=="history":
            assert summary(rows)["continued"]==948
        for trial in (1,2,0):
            g=[r for r in rows if not trial or r["trial"]==trial]
            if g:
                data.append(dict(port=p,draft=d,trial=trial or "all",**summary(g)))
    capture.table(stage+"/summary",data)
    if stage!="shadow":
        base=next(iter(groups.values()))
        capture.table(stage+"/paired",(dict(port=p,draft=d,**compare25.pairing(base,rows))
                                          for (p,d),rows in groups.items()))
        if stage=="reserve":
            capture.table(stage+"/grades",scores(base))
    return groups


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--until",choices=STAGES,required=True)
    parser.add_argument("--live",action="store_true")
    parser.add_argument("--root",type=Path)
    a=parser.parse_args()
    cap=m.Capture(a.root or (WORK if a.live else HERE)/"board",a.live,
                  exe=WORK/"pillm",vnni_ok=CHECK)
    cap.setup()
    if a.until=="setup": return
    run(cap,"shadow",[ORIGINAL,(TRIPLE,"2:50:dep-0-1"),(TRIPLE,"3:50:dep-0-1-1"),
                       (SWAP,"2:50:dep-0-1"),(SWAP,"3:50:dep-0-1-1")])
    if a.until=="shadow": return
    micro(cap)
    micro(cap,"swap",(TRIPLE,SWAP),(1,2,3,4))
    if a.until=="micro": return
    run(cap,"dev",calibrate.DEV)
    projections,shortlist=calibrate.rank(cap.root)
    cap.table("dev/estimates",projections)
    cap.table("dev/shortlist",(dict(port=k,draft=d) for k,d in shortlist))
    print("shortlist",shortlist,flush=True)
    if a.until=="dev": return
    measured=run(cap,"policy",shortlist)
    key=max(measured,key=lambda k:summary(measured[k])["pps"])
    print("locked development choice",key,flush=True)
    if a.until=="policy": return
    confirmed=run(cap,"reserve",[CONTROL,key,ORIGINAL])
    print("additional eight", compare25.pairing(confirmed[CONTROL],confirmed[key]),flush=True)
    if a.until=="reserve": return
    hist=run(cap,"history",[CONTROL,key,ORIGINAL])
    print("historical twelve",summary(hist[key]),flush=True)


if __name__=="__main__":
    main()
