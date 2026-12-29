"""CPU-only NUC: collect and replay raw output, timing and state receipts.

With --live the model must already be in the directly connected board's RAM.
Only fixed prompts are sent. Generated text is treated as data throughout.
"""
import argparse
import hashlib
import json
from pathlib import Path
from statistics import median
import sys
from time import monotonic_ns

HERE = Path(__file__).resolve().parent
GPU = HERE.parent / "2026-12-29-nuc-igpu-generate"
sys.path[:0] = [str(HERE), str(GPU)]
from body_tasks import TASKS
from four_board import connect, require, PROFILE, MODEL, KERNEL
from four_run import STATE, REPLIES, keyframe, validate_wire, numbers, prompts, coding, cross

PORTS = dict(A="zswap", B="zvbmi", C="zlocal", D="zpair", T="ztable", G="zgrain", N="znext")
ORDERS = ("ABDC", "BCAD", "CDBA", "DACB")
LABELS = ("qkv", "out", "gate", "down", "head")
BODY = 36*(2560+2048+22016+2048)
HEAD = 151936
REPORTS = (*REPLIES[:6], "SHADOWSTATS", "PAIRSTATS")


def known_ids():
    known = {tuple(ids) for stage in ("coding","history") for _,_,ids in prompts(stage)[0]}
    with (GPU/"runs/held24/observations.jsonl").open() as f:
        for _ in range(8):
            known.add(tuple(map(int, json.loads(next(f))["wire"][0].split()[1:])))
    require(len(known)==28, "known input count")
    return known


def inputs(stage):
    if stage == "confirm":
        qs = [(i,q,[]) for i,q in enumerate(coding.questions(TASKS),1)]
        require(len(set(q for _,q,_ in qs)) == 8, "confirmation tasks")
        return qs,192,{}
    if stage == "history":
        return prompts(stage)
    qs,limit,refs = prompts("coding")
    if stage == "shadow":
        limit = 12
        refs = {1:refs[1][:limit+1]+["DONE limit"]}
        return qs[:1],limit,refs
    if stage == "warm":
        return qs[:1],limit,refs
    return qs,limit,refs


def schedule(stage, modes):
    require(all(m in PORTS for m in modes) and len(set(modes))==len(modes)>0,"bad selection")
    if stage in ("shadow","warm"):
        return (modes,)
    if stage=="ffn":
        require(modes=="DTGN","FFN requires root and three independent changes")
        return "DTNG","TGDN","GNTD","NDGT"
    if stage == "develop":
        require(modes=="ABCD","development requires all four conditions")
        return ORDERS
    require(len(modes)==2 and (modes[0]=="A" or stage=="explore"),"expected pair")
    return modes,modes[::-1],modes[::-1],modes


def request(b, question, limit, capture_arrivals=False):
    cmd=keyframe(question,limit)
    start=monotonic_ns()
    b.send(cmd)
    wire=[b.read()]
    prefix=b.read()
    first=last=None
    arrivals=[]
    for _ in range(limit+2048):
        line=b.read()
        end=monotonic_ns()
        if line.startswith("PROGRESS "):
            continue
        wire.append(line)
        if line.startswith("TOKEN "):
            if first is None:
                first=end
            last=end
            if capture_arrivals:
                arrivals.append(end-start)
        elif line.startswith("DONE "):
            break
        else:
            raise ValueError(line)
    require(first is not None and line.startswith("DONE "), "missing completion")
    return dict(first_ns=first-start,decode_ns=last-first,total_ns=end-start,
                wire=wire,prefix=prefix,replies=[b.ask(q) for q in REPORTS],
                **({"arrival_ns":arrivals} if capture_arrivals else {}))


def verify_generation(d, previous, expected, ids, limit, port, shadow, *, attention_check=False):
    """Validate the output and ordinary diagnostics, even with PAIRTIME off."""
    actual,n,eos = validate_wire(d["wire"],limit,ids,expected)
    common = 0
    for x,y in zip(previous,actual[:-1]):
        if x!=y:
            break
        common+=1
    reuse=common if common>=2 else 0
    require(d["prefix"]==f"PREFIX {reuse}",(d["prefix"],reuse))
    replies=d["replies"]
    require(len(replies)==len(REPORTS)-1,"diagnostic count")
    proposed,hits,jobs,fallback=numbers(replies[0],"STATS",4)
    entered,changed,restored,skipped,rows=numbers(replies[1],"AVX2",5)
    width,x,y,z,bsp,slices,overlap=numbers(replies[2],"POOL",7)
    require(replies[3].startswith("PORTS "+port+" "),"port switched")
    panels=numbers(replies[3].removeprefix("PORTS "),port,4)
    mode="check-soft" if attention_check else "soft"
    require(replies[4].startswith("ATTNSTATS "+mode+" ") and replies[5].startswith("GLUSTATS wide "),"profile")
    groups,keys,saved,ref,bad=numbers(replies[4].removeprefix("ATTNSTATS "),mode,5)
    glu,glu_saved,ref2,bad2=numbers(replies[5].removeprefix("GLUSTATS "),"wide",4)
    checked,=numbers(replies[6],"CHECKED",1)
    require(not fallback and 0<=hits<=proposed<=3*(n-1) and hits<n-1,"draft/fallback")
    require(entered==restored==3*jobs+slices and changed<=entered and not skipped,"vector restore")
    require(width==4 and x+y+z+bsp==rows and min(x,y,z,bsp)>0 and 0<overlap<=jobs,"pool")
    net=len(actual)-reuse
    heads=n-hits
    batches=(net+15)//16+heads-1
    positions=net+heads-1+proposed
    require(jobs==144*batches+heads and rows==BODY*batches+HEAD*heads,"jobs/rows")
    require(groups==saved==72*positions and glu==glu_saved==36*positions and keys>0 and
            ref==(groups*1024 if attention_check else 0) and not any((ref2,bad,bad2)),"attention/SwiGLU")
    require(checked==(BODY*positions+HEAD*(heads+proposed) if shadow else 0),"full shadow")
    shape=dict(inputs=len(actual),reuse=reuse,n=n,hits=hits,proposed=proposed)
    # Exact same 16-row layout and 4+3+2+1 tails in all four CPU arms.
    hist=cross.s.counts(shape,panels,3,"zswap")
    digest=hashlib.sha256("\n".join(d["wire"]).encode("ascii")).hexdigest()
    return dict(**shape,**hist,digest=digest,eos=int(eos),jobs=jobs,saves=entered,checked=checked),actual


def verify(d, previous, expected, ids, limit, port, shadow, *, attention_check=False):
    replies=d["replies"]
    require(len(replies)==len(REPORTS),"report count")
    hist,actual=verify_generation(dict(d,replies=replies[:-1]),previous,expected,ids,limit,port,shadow,
                                  attention_check=attention_check)
    count,first,decode,*bins=numbers(replies[7],"PAIRTIME",27)
    require(count==hist["n"] and first>0 and decode>0,"time counters")
    require(bins[:4]==[145*hist[f"w{i}"] for i in range(1,5)],("width receipts",bins[:4],hist))
    require(0<sum(bins[4:])<=decode,"projection time vs decode")
    for w in range(4):
        require(all((v>0)==(bins[w]>0) for v in bins[4+w*5:9+w*5]),"missing projection")
    hz=d["hz"]
    require(2.95e9<hz<3.05e9,"clock")
    ttft,wall,total=(d[k]*1e-9 for k in ("first_ns","decode_ns","total_ns"))
    require(0<ttft<total<180 and wall>0 and total>=ttft+wall-1e-8 and
            abs(wall-decode/hz)<0.05+wall*.02,"host vs device clocks")
    return dict(**hist,first=ttft,wall=wall,total=total,
                board=decode/hz,board_first=first/hz,
                times=[t/hz for t in bins[4:]]),actual


def summary(rows):
    def total(k):
        return sum(r[k] for r in rows)
    visible = total("n")-total("eos")
    cont = visible-len(rows)
    w = [total(f"w{i}") for i in range(1,5)]
    times = [sum(col) for col in zip(*(r["times"] for r in rows),strict=True)]
    return dict(out=cont, wall=total("wall"), total=total("total"), tps=cont/total("wall"),
                pred=(total("n")-len(rows))/total("wall"), board_tps=cont/total("board"),
                ttft=median(r["first"] for r in rows), full=visible/total("total"),
                hits=total("hits"), checked=total("checked"), widths=w,
                two=sum(times[5:10]), remainder=total("board")-sum(times), times=times)


def examine(raw, stage, modes, report=True):
    qs,limit,refs=inputs(stage)
    known=known_ids() if stage=="confirm" else set()
    seen,ids_seen,results={},{},{}
    data=iter(raw)
    hz=None
    for trial,order in enumerate(schedule(stage,modes),1):
        for arm in order:
            port=PORTS[arm]
            old=[]
            block=[]
            for i,question,ids in qs:
                d=next(data)
                require((d["stage"],d["arm"],d["trial"],d["task"])==(stage,arm,trial,i),"order")
                if hz is None:
                    hz=d["hz"]
                require(d["hz"]==hz,"clock changed")
                r,old=verify(d,old,refs.setdefault(i,d["wire"]),ids,limit,port,stage=="shadow")
                same=(r["digest"],r["reuse"],r["n"],r["hits"],r["proposed"],
                      *(r[f"w{j}"] for j in range(1,5)))
                require(seen.setdefault(i,same)==same,"output, prefix or draft changed")
                require(tuple(old) not in known and ids_seen.setdefault(tuple(old),i)==i,"reused prompt")
                block.append(r)
            results[trial,arm]=block
            if report:
                s=summary(block)
                print("PASS",stage,trial,port,s["widths"],"checked",s["checked"],
                      "tok/s %.4f board %.4f full %.4f TTFT %.4f width2 %.4fs"%(
                          s["tps"],s["board_tps"],s["full"],s["ttft"],s["two"]),flush=True)
    require(next(data,None) is None,"extra requests")
    return results


def record(stage,modes,dst):
    qs,limit,_=inputs(stage)
    dst.mkdir(exist_ok=False,parents=True)
    with (dst/"wire.log").open("x") as log,(dst/"observations.jsonl").open("x") as f,connect(log) as b:
        require(not b.live,"CPU-only firmware session required")
        b.ask("STATUS",f"MODEL {MODEL} {KERNEL}")
        b.ask("VSTATE",STATE)
        b.ask("REUSE","REUSE 1")
        hz=median(numbers(b.ask("CLOCK"),"CLOCK",5))*50
        require(2.95e9<hz<3.05e9,"TSC")
        for trial,order in enumerate(schedule(stage,modes),1):
            for arm in order:
                port=PORTS[arm]
                for cmd in ("PORT "+port,*PROFILE[1:],"PAIRTIME on"):
                    b.ask(cmd,cmd)
                if stage=="shadow":
                    b.ask("SHADOW on","SHADOW on")
                for i,question,_ in qs:
                    d=dict(stage=stage,arm=arm,trial=trial,task=i,hz=hz,**request(b,question,limit))
                    print(json.dumps(d,separators=(",",":")),file=f,flush=True)
                    yield d
                b.ask("VSTATE",STATE)
        b.ask("PORT zswap","PORT zswap")
        b.ask("VSTATE",STATE)


def replay(src,stage,modes,report=True):
    with (src/"observations.jsonl").open() as f:
        return examine(map(json.loads,f),stage,modes,report)


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("--live",action="store_true")
    p.add_argument("stage",choices=("shadow","warm","develop","confirm","history","explore","ffn"))
    p.add_argument("modes")
    p.add_argument("path",type=Path)
    args=p.parse_args()
    schedule(args.stage,args.modes)
    if args.live:
        examine(record(args.stage,args.modes,args.path),args.stage,args.modes)
    else:
        replay(args.path,args.stage,args.modes)
