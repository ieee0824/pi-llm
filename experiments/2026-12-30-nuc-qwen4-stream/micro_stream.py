"""Compare the two streaming layouts and compact routers without model data."""
import argparse
import json
from pathlib import Path
import sys
HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-30-nuc-qwen4-decode10"))
from micro_decode import Replay, client, clock, hello, require, spread, stats

NAMES = ("x","d16","w16","u16","du16","wu16")
MODES = tuple(p+"-tvfast" for p in NAMES)


def check(q, stem, small):
    task="stream-lite" if small else "stream"
    cmd=f"Q4 TEST {stem}-tvfast 4 {task}"
    line=q.ask(cmd)
    require(line.startswith(cmd+" "), line[:120])
    number,raw=line[len(cmd)+1:].split(" ",1)
    report=stats(raw,4)
    packed=stem[0] in "dw"
    count,loops,repeat=(16,1,1) if small else (2048,8,32)
    entries=repeat*(1 if "u" in stem else 4)
    for stride in ((296,1184) if packed else (288,1152)):
        n=min(512,(512<<10)//stride)
        if packed:
            n=n//16*16
        entries+=loops*((count+n-1)//n)
    work=2*loops*count+64*repeat
    require(report["work"]==[work]*4 and report["entered"]==[entries]*4 and
            report["jobs"]==2*loops+repeat and int(number)==work*4,"stream row coverage")
    ticks=report["ticks"]
    require(ticks[3]>0 and ticks[4]>0 and sum(ticks)==ticks[3]+ticks[4],
            "router/expert breakdown")
    q.state()
    return dict(profile=stem,outputs=int(number),**report)


def collect(q,live=False):
    before=hello(q,0)
    for cap in ("Q8","JOINT","BLOCK4","EXPERT","MIXER","DECODE","STREAM"):
        q.ask("Q4 "+cap, "Q4 "+cap+" 1")
    q.ask("Q4 STREAM INFO","Q4 STREAM INFO 0 0")
    hz=clock(q)
    checks=[check(q,stem,True) for stem in NAMES]
    runs=[]
    rotate=NAMES[3:]+NAMES[:3]
    for n,order in enumerate((NAMES,NAMES,NAMES[::-1],rotate,rotate[::-1])):
        for stem in order:
            r=check(q,stem,False)
            runs.append(dict(turn=n,**r))
            if live:
                print(n,stem,*(round(t*1e3/hz,4) for t in r["ticks"][3:5]),flush=True)
    require(q.status()==(0,1,1),"model not empty")
    return dict(before=before,after=q.memory(0),hz=hz,checks=checks,runs=runs)


def analyze(path,live=False):
    wire=path/"wire.log"
    if live:
        path.mkdir()
        with wire.open("x") as f,client(120,f) as q:
            v=collect(q,True)
    log=Replay(wire)
    data=collect(log)
    log.end()
    if live:
        require(v==data,"probe replay")
    output={}
    for stem in NAMES:
        rows=[r for r in data["runs"] if r["turn"] and r["profile"]==stem]
        require(len(rows)==4,"missing comparisons")
        output[stem]=dict(router_ms=spread([r["ticks"][3]*1e3/data["hz"] for r in rows]),
                          expert_ms=spread([r["ticks"][4]*1e3/data["hz"] for r in rows]),
                          guards=sum(rows[0]["entered"]))
    return dict(modes=output,hz=data["hz"],
                values=sum(r["outputs"] for r in data["checks"]+data["runs"]))


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("folder",type=Path)
    p.add_argument("--run",action="store_true")
    args=p.parse_args()
    print(json.dumps(analyze(args.folder,args.run),indent=2,sort_keys=True))
