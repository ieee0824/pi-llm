"""Run one isolated CPU-only comparison or replay every non-progress wire line."""
import argparse
import hashlib
import json
from pathlib import Path
from statistics import median
import sys
HERE=Path(__file__).resolve().parent
BASE=HERE.parent/"2026-12-29-nuc-3b-body-pair"
sys.path[:0]=[str(BASE),str(HERE)]
import body_run as core
from body_run import (require,connect,PROFILE,STATE,MODEL,KERNEL,numbers,keyframe,summary)

# Each entry selects a single factor on the same binary.
FLAGS={"plain":0,"head":1,"input":2,"rank":4,"head-input":3,
       "head-rank":5,"input-rank":6,"all":7}
MODES={"C":("plain",40),"H":("head",40),"Q":("input",40),"S":("rank",40),
       "U":("all",40),"M":("plain-mix",40),"P":("plain-mix",30),
       "W":("all-mix",30),"Y":("all-mix",40),"L":("head-input-mix",30),
       "R":("head-rank-mix",30),"I":("input-rank-mix",30),
       "T":("plain-mix+tx",40),"E":("plain-mix+quick",40),"F":("plain-mix+tx+quick",40),
       "B":("plain-mix+batch",40),"D":("plain-mix+decl",40),"J":("plain-mix+second",40),
       "X":("all-mix+tx+quick+batch+decl+second",40),
       "V":("all-mix+tx+quick+batch+decl+second",30),
       "A":("plain-mix+second",30),"G":("plain-mix",30),
       "K":("plain-mix+cores",40),"N":("plain-mix+sibling",40)}
FEATURES={"tx":32,"decl":64,"second":128,"batch":256,"quick":512,"cores":1024,"sibling":2048}
EXTENSION={"G":"65-80-70","A":"65-80-70","V":"65-80-70"}

STAGES=("warm","shadow","rivals","train","mix","pair","confirm","history","policy","replicate","factors","gqacheck","cores","coreconfirm")


def spec(arm):
    mode,cut=MODES[arm]
    core_name,*features=mode.split("+")
    require(len(features)==len(set(features)),"duplicate feature")
    return (FLAGS[core_name.removesuffix("-mix")]+16+8*core_name.endswith("-mix")
            +sum(FEATURES[f] for f in features),cut)


def order(stage,arms):
    require(stage in STAGES and arms and len(arms)==len(set(arms)) and all(c in MODES for c in arms),"selection")
    if stage=="cores":
        require(arms=="MKN","cores order")
        return ("MKN","KNM","NMK","NKM","KMN","MNK")
    if stage in ("shadow","warm","gqacheck"):
        return (arms,)
    if stage=="rivals":
        require(arms=="CHQS","three rivals")
        return ("CHSQ","HQCS","QSHC","SCQH")
    if stage=="train":
        require(arms=="CMP","training")
        return ("CMP","MPC","PCM","PMC","CPM","MCP")
    if stage=="mix":
        require(len(arms)==4,"mixture")
        return tuple("".join(arms[i] for i in indexes)
                     for indexes in ((0,1,3,2),(1,2,0,3),(2,3,1,0),(3,0,2,1)))
    require(len(arms)==2,"pair")
    return arms,arms[::-1],arms[::-1],arms


def inputs(stage):
    if stage=="gqacheck":
        return core.inputs("shadow")
    if stage in ("confirm","replicate","factors","coreconfirm","policy"):
        from rival_tasks import independent
        return independent(stage)
    return core.inputs(stage)


def commands(stage,arm):
    mode,cut=MODES[arm]
    ext=EXTENSION.get(arm,"80-70-70")
    items=["PORT znext",*PROFILE[1:3],f"DRAFT 3 {cut} dep-{ext}",
           "AUX "+mode,"PAIRTIME on"]
    if stage=="shadow":
        items.append("SHADOW on")
    if stage=="gqacheck":
        items[1]="ATTENTION check-soft"
    return items


def verify_aux(d,r,arm):
    version2=bool(spec(arm)[0]&2) and len(d["aux"].split())==16
    fields=numbers(d["aux"],"AUXSTATS",15 if version2 else 13)
    bits,guards,heads,converted,signature,*times=fields[:13]
    require(bits==spec(arm)[0],"wrong auxiliary mode")
    calls=times[:4]
    ticks=times[4:]
    steps=r["n"]-1-r["hits"]
    require(calls[0] in (steps-1,steps) and calls[1]==145*steps,(arm,calls,steps))
    require(calls[2]==calls[3]==r["n"]-1,(arm,calls,r["n"]))
    require(all((c>0)==(t>0) for c,t in zip(calls,ticks)),"timing missing")
    require((heads>0)==bool(bits&1) and heads%5==0,"head guards")
    require((converted>0)==(guards>0)==bool(bits&2),"input guards")
    if bits&2:
        def projections(w):
            small=(64*w+127)//128
            return 36*(3*small+(344*w+127)//128)+small
        groups=sum(19360*w*r[f"w{w}"] for w in range(1,5))
        count=sum(projections(w)*r[f"w{w}"] for w in range(1,5))
        if version2:
            require(sum(fields[13:])<converted,"no fast conversions")
            r.update(special=fields[13],overflow=fields[14])
        else:
            # In EFI 27 the counters (but not the timers) include the
            # prefill tail and first output projection.
            tail=(r["inputs"]-r["reuse"])%16
            groups+=64
            count+=1
            if 0<tail<=4:
                groups+=19296*tail
                count+=projections(tail)-(tail+1)//2
        require((guards,converted)==(count,groups),(guards,converted,count,groups))
    if bits&1:
        require(5*calls[0]<=heads<=15*calls[0],"guard count")
    r.update(signature=signature,guards=guards,head_guards=heads,converted=converted,
             aux_calls=calls,aux_time=[k/d["hz"] for k in ticks])


def verify_delivery(d,r,arm):
    values=numbers(d["delivery"],"TXSTATS",4)
    early,packets,sending,waited=values
    require(packets==r["n"]+1 and sending>waited>=0,"token and DONE timing")
    if spec(arm)[0]&FEATURES["tx"]:
        require(0<early<=r["n"] and waited>0,"no pipelined transfers")
    else:
        require(early==waited==0,"unexpected pipelining")
    a=d["arrival_ns"]
    require(len(a)==r["n"] and a[0]==d["first_ns"] and a[-1]-a[0]==d["decode_ns"]
            and 0<a[0]<a[-1]<=d["total_ns"] and all(x<y for x,y in zip(a,a[1:])),
            "receiver timestamps")
    r.update(early=early,packets=packets,sending=sending/d["hz"],waited=waited/d["hz"],
             gaps_ms=[(b-a)/1e6 for a,b in zip(a,a[1:])],tail_ms=(d["total_ns"]-a[-1])/1e6)


def needs_gqa(arms):
    return any(spec(arm)[0] & (1024|2048) for arm in arms)


def verify_gqa(d,r,arm):
    bsp,other,sibling,chosen,prefill,decode,pre_ticks,gen_ticks=numbers(d["gqa"],"GQASTATS",8)
    ids=(bsp,other,sibling)
    require(len(set(ids))==3 and max(ids)<256,"CPU identification")
    mask=spec(arm)[0] & (1024|2048)
    require(chosen=={0:bsp,1024:other,2048:sibling}[mask],"physical worker")
    n=(r["inputs"]-r["reuse"]+15)//16
    steps=sum(r[f"w{i}"] for i in range(1,5))
    require((prefill,decode)==(n*36,steps*36),"GQA clock coverage")
    pre,cont=[t/d["hz"] for t in (pre_ticks,gen_ticks)]
    require(0<pre<r["board_first"] and 0<cont<=r["board"]-sum(r["times"]),"GQA clock")
    r.update(gqa_pre=pre,gqa=cont,gqa_layers=decode,peer=chosen,ids=ids)
    return ids


def examine(raw,stage,arms,report=True):
    questions,cap,refs=inputs(stage)
    hz=None
    delivery=None
    apics=set()
    outputs={}
    drafts={}
    ids_seen={}
    results={}
    exclude=set()
    if stage in ("confirm","replicate","factors","coreconfirm"):
        from rival_tasks import excluded, known_training, fingerprint
        exclude=excluded(stage)
        train=known_training()
    for trial,seq in enumerate(order(stage,arms),1):
        for arm in seq:
            previous=[]
            block=[]
            for q,_,ids in questions:
                d=next(raw)
                require((d["stage"],d["trial"],d["arm"],d["task"])==(stage,trial,arm,q),"order")
                if hz is None:
                    hz=d["hz"]
                require(hz==d["hz"],"clock changed")
                r,previous=core.verify(d,previous,refs.setdefault(q,d["wire"]),ids,cap,"znext",stage=="shadow",
                                       attention_check=stage=="gqacheck")
                verify_aux(d,r,arm)
                if delivery is None:
                    delivery="delivery" in d
                require(delivery==("delivery" in d) and (delivery or spec(arm)[0]<32),
                        "delivery version")
                if delivery:
                    verify_delivery(d,r,arm)
                require(("gqa" in d)==needs_gqa(arms),"GQA receipts")
                if "gqa" in d:
                    apics.add(verify_gqa(d,r,arm))
                    require(len(apics)==1,"topology changed")
                same=(r["digest"],r["reuse"],r["n"])
                require(outputs.setdefault(q,same)==same,"prediction or prompt changed")
                key=(q,spec(arm)[0]&(8|64|128),spec(arm)[1],EXTENSION.get(arm,"80-70-70"))
                audit=(r["hits"],r["proposed"],r["signature"],*(r[f"w{j}"] for j in range(1,5)))
                require(drafts.setdefault(key,audit)==audit,"different proposal stream for same weights")
                key=tuple(previous)
                if exclude:
                    require(fingerprint(key) not in train,"training prompt collision")
                require(key not in exclude and ids_seen.setdefault(key,q)==q,"prompt collision")
                block.append(r)
            results[trial,arm]=block
            if report:
                s=summary(block)
                print("PASS",stage,trial,arm,s["widths"],"checked",s["checked"],"hits",s["hits"],
                      "tok/s %.4f board %.4f full %.4f TTFT %.4f"%(s["tps"],s["board_tps"],s["full"],s["ttft"]),flush=True)
    require(next(raw,None) is None,"surplus data")
    return results


def collect(stage,arms,dst,delivery=False):
    questions,cap,_=inputs(stage)
    dst.mkdir(exist_ok=False,parents=True)
    with (dst/"wire.log").open("x") as log,(dst/"observations.jsonl").open("x") as out,connect(log) as b:
        require(not b.live,"CPU-only app")
        b.ask("STATUS",f"MODEL {MODEL} {KERNEL}")
        b.ask("VSTATE",STATE)
        b.ask("REUSE","REUSE 1")
        hz=median(numbers(b.ask("CLOCK"),"CLOCK",5))*50
        require(2.95e9<hz<3.05e9,"TSC")
        for trial,seq in enumerate(order(stage,arms),1):
            for arm in seq:
                for c in commands(stage,arm):
                    b.ask(c,c)
                for q,question,_ in questions:
                    d=dict(stage=stage,arm=arm,trial=trial,task=q,hz=hz,**core.request(b,question,cap,delivery))
                    d["aux"]=b.ask("AUXSTATS")
                    if delivery:
                        d["delivery"]=b.ask("TXSTATS")
                    if needs_gqa(arms):
                        d["gqa"]=b.ask("GQASTATS")
                    print(json.dumps(d,separators=(",",":")),file=out,flush=True)
                    yield d
                b.ask("VSTATE",STATE)
        b.ask("PORT zswap","PORT zswap")
        b.ask("VSTATE",STATE)


def replay(src,stage,arms,report=False):
    with (src/"observations.jsonl").open() as f:
        return examine(map(json.loads,f),stage,arms,report)


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage",choices=STAGES)
    p.add_argument("arms")
    p.add_argument("path",type=Path)
    p.add_argument("--live",action="store_true")
    p.add_argument("--delivery",action="store_true",help="EFI29 and newer: timestamp each token and check final drain")
    a=p.parse_args()
    order(a.stage,a.arms)
    if a.live:
        examine(collect(a.stage,a.arms,a.path,a.delivery),a.stage,a.arms)
    else:
        replay(a.path,a.stage,a.arms,True)
