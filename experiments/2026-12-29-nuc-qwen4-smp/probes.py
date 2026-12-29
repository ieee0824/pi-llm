"""Verify lane accounting and compare one-layer kernels on the direct NUC."""
import argparse
import json
from pathlib import Path
import re
import statistics
import sys

HERE=Path(__file__).resolve().parent
sys.path[:0]=[str(HERE.parent/"2026-12-29-nuc-qwen-moe")]
from channel import STATE,COUNT,client
from layout import require

MODES=("base","rows","cached","dense","swap","gdn","kv","quant","experts","no-gdn","no-kv","p8","p16","pall","prows",
       "hc","silu","gates","fast","pgates","pfast","p8fast","p16fast","rfast","sfast","s8fast","srfast")
LENGTHS=(0,1,40,256,768,2048)


def stats(line,threads,audit=False,*,pages=False):
    parts=line.split(" ")
    fields="ids jobs work entered restored ticks total".split()
    if audit:
        fields+=["logits","routes"]
    result={}
    for item,field in zip(parts,fields,strict=True):
        key,sep,value=item.partition("=")
        require(key==field and sep=="=","unexpected field")
        if key in ("routes","logits"):
            require(re.fullmatch("[a-f0-9]{64}",value),"digest")
            result[key]=value
        elif key in ("jobs","total"):
            require(re.fullmatch("[0-9]+",value),"invalid count")
            result[key]=int(value)
        else:
            require(re.fullmatch(r"\[[0-9]+(?:,[0-9]+)+\]",value),"invalid vector")
            vec=json.loads(value)
            require(len(vec)==(7 if field=="ticks" else 4),"counter count")
            result[key]=vec
    require(threads in (1,2,4),"width")
    require(result["ids"]==([4294967295]*4 if threads==1 else [0,2,3,1]),"processor topology")
    require(result["entered"]==result["restored"],"CPU restore counters differ")
    require(not any(result["entered"][threads:]+result["work"][threads:]),"inactive CPU ran")
    if pages:
        # Two HC matrix calls are timed. No decoder position is executed.
        t=result["ticks"]
        require(result["total"]==0 and t[1]>0 and t[2]>0 and
                sum(t)==t[1]+t[2],"matrix probe intervals")
    else:
        require(sum(result["ticks"])<=result["total"],"overlapping intervals")
    return result


def clock(q):
    response=q.ask("CLOCK")
    require(re.fullmatch("CLOCK(?: [0-9]+){5}",response),"TSC calibration")
    values=list(map(int,response.split()[1:]))
    med=statistics.median(values)
    require(1e6<med<1e9 and max(values)/min(values)<1.1,"unstable TSC")
    return med*50


def hello(q,n):
    require(q.hello()==(n,STATE,1),"wrong Qwen4 status")
    require(q.ask("Q4 SMP") in ("Q4 SMP 1","Q4 SMP 2"),"unknown Qwen4 application")
    return q.memory(n)


def probe(q,plan,width,task):
    cmd=f"Q4 TEST {plan} {width} {task}"
    reply=q.ask(cmd)
    require(reply.startswith(cmd+" "),reply[:190])
    val,tail=reply[len(cmd)+1:].split(" ",1)
    s=stats(tail,width,pages=task=="pages")
    require(int(val)>0,"empty probe")
    if task=="rows":
        counts=[152,144,0,0] if width==2 else [80,72,72,72]
        require(int(val)==296 and s["work"]==counts and s["jobs"]==8,"missing row")
    elif task=="activation":
        require(int(val)==3084 and s["work"]==[1]*4 and s["jobs"]==1 and
                s["entered"]==[3]*4,"incomplete activation probe")
    elif task=="prefill":
        expected=[12]*4 if plan=="pfast" else [16,12,12,12]
        require(plan in ("pfast","sfast") and width==4 and int(val)==1536 and
                s["work"]==[16]*4 and s["jobs"]==4 and s["entered"]==expected,
                "incomplete QKVZ comparison")
    elif task=="pages":
        work=[20]*4 if plan in ("pall","pfast","sfast") else [134,132,132,130]
        require(int(val)==2568 and s["work"]==work and s["jobs"]==5 and
                min(s["entered"])>2,"incomplete split rows or grouped routes")
    else:
        units=0 if plan=="base" else 32 if task==0 else 4
        require(s["work"]==[units//width]*width+[0]*(4-width) and
                s["jobs"]==int(width>1),"incomplete state or attention work")
        if plan in ("base","swap"):
            require(not any(s["entered"]),"unexpected wide work")
    if plan!="base":
        require(all(s["work"][:width]),"missing work")
        if task=="rows" or plan!="swap":
            require(all(s["entered"][:width]),"missing SIMD")
    q.state()
    return dict(mode=plan,width=width,task=task,value=int(val),**s)


def run(out):
    out.mkdir()
    with (out/"wire.log").open("x") as f,client(90,f) as q:
        print("before",hello(q,0),flush=True)
        hz=clock(q)
        print("TSC Hz",hz,flush=True)
        rows=[]
        if q.ask("Q4 SMP")=="Q4 SMP 2":
            rows.append(probe(q,"experts",4,"pages"))
            rows.append(probe(q,"pall",4,"pages"))
            rows.append(probe(q,"fast",4,"activation"))
            rows.append(probe(q,"pfast",4,"pages"))
            print("split matrices and experts ok",flush=True)
        for plan,width in [("rows",2),("rows",4),("cached",4),("dense",4),("experts",4)]:
            v=probe(q,plan,width,"rows")
            print("rows",plan,width,v["work"],v["restored"],flush=True)
            rows.append(v)
        for size in (15,16,17,31,32,33,63,64,65,127,128,129,2047):
            rows.append(probe(q,"kv",4,size))
        print("tail tests OK",flush=True)
        for i in range(6):
            for n in LENGTHS:
                mode="kv" if n else "gdn"
                pairs=[("base",1)]+([("swap",4)] if not n else [])+[(mode,w) for w in (1,2,4)]
                for p,w in pairs[::(-1 if i%2 else 1)]:
                    result=probe(q,p,w,n)
                    result["iteration"]=i
                    rows.append(result)
            print("round",i,"ok",flush=True)
        require(q.status()==(0,1,1),"model changed")
        print("after",q.memory(0),flush=True)
    (out/"probes.json").write_text(json.dumps(dict(hz=hz,rows=rows),separators=(",",":"))+"\n")
    for n in LENGTHS:
        values={}
        for row in rows:
            if row.get("iteration",0)>0 and row["task"]==n:
                key=f'{row["mode"]}-{row["width"]}'
                values.setdefault(key,[]).append(row["value"]*1e6/hz)
        print(n,"us",[(k,round(statistics.median(v),3)) for k,v in values.items()])
    print("Q4_PROBES_OK",flush=True)


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out",type=Path)
    run(parser.parse_args().out)
