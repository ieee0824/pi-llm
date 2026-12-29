"""Compare the real Go client's usual profile and --cpu-fast, without PAIRTIME.

The direct NUC must be running the already-tested image with the pinned
model in RAM. No load, firmware, storage, or restart commands here. Do
not pass generated text to any interpreter or shell.
"""
import argparse
import csv
from hashlib import sha256
import io
import json
from pathlib import Path
import re
from statistics import median
import subprocess
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from terminal_tasks import cases,core,require,exclusions,fingerprint

ARM="ZN"
DRAFT="3:40:dep-80-70-70"
STATUS=f"MODEL {core.MODEL} {core.KERNEL}"
TOOLS=("/stats","/avx","/pool","/ports","/attnstats","/glustats","/shadowstats")
REPLIES=("STATS","AVX2","POOL","PORTS","ATTNSTATS","GLUSTATS","CHECKED")
FIXED=("--ram","--addr","10.0.2.100:24041","--peer","10.0.2.15","--resident-crc","1ef377ed",
       "--code","--timing","--trace","--reuse","--length","192","--timeout","8m")
LINE=re.compile(r"NUC timing inputs=(\d+) reused=(\d+) predictions=(\d+) first_s=([\d.]+) "
                r"decode_s=([\d.]+) predictions_per_s=([\d.]+)")
SENT=re.compile(r"NUC request first_s=([\d.]+) total_s=([\d.]+)")
INCOMING={"READY","PONG","RAM","REUSE","MODEL","PORT","ATTENTION","SWIGLU","DRAFT","AUX",
          "VSTATE","INPUT","PREFIX","TOKEN","DONE","DETACHED",*REPLIES}


def locked():
    # Fail even before listening if someone changed the wrapper contract.
    values=(HERE/"profile.json").read_bytes()
    d=json.loads(values)
    require(set(d)=={"aux","draft","sha256"},"profile")
    require(re.fullmatch("[a-z0-9+\\-]+",d["aux"]) and re.fullmatch(r"3:\d+:dep-\d+-\d+-\d+",d["draft"]),
            "profile labels")
    require(re.fullmatch("[0-9a-f]{64}",d["sha256"]),"client hash")
    return d


def order(suite):
    return ("ZN",) if suite=="warm" else ("ZN","NZ","NZ","ZN")


def arguments(arm):
    if arm=="Z":
        return [*FIXED,"--kernel",core.KERNEL,"--port","zswap","--attention","soft",
                "--swiglu","wide","--draft",DRAFT]
    require(arm=="N","unknown profile")
    return [*FIXED,"--cpu-fast"]


def commands(questions):
    lines=["/vstate"]
    for _,q,_ in questions:
        lines.extend(("/ask "+json.dumps(q,ensure_ascii=False),*TOOLS))
    lines.extend(("/vstate","/detach"))
    return ("\n".join(lines)+"\n").encode()


def take(receipts,expected):
    row=next(receipts)
    require(row==expected,(expected,row[:90]))


def records(log):
    for line in log.decode("utf8").splitlines():
        line=line.removeprefix("> ")
        if line.startswith("ERROR"):
            raise ValueError(line)
        if line.startswith(("NUC timing ","NUC request ")) or line.partition(" ")[0] in INCOMING:
            yield line


def parse(log,arm,questions,profile):
    replies=iter(records(log))
    port,draft=("zswap",DRAFT) if arm=="Z" else ("znext",profile["draft"])
    setup=["READY pillm-nuc/1","PONG","RAM 1","REUSE 1",STATUS,"PORT "+port,
           "ATTENTION soft","SWIGLU wide","DRAFT "+draft.replace(":"," ")]
    if arm=="N":
        setup.append("AUX "+profile["aux"])
    setup.extend((STATUS,core.STATE))
    for line in setup:
        take(replies,line)
    for q,_,_ in questions:
        first=next(replies)
        require(first.startswith("INPUT "),"missing input")
        prefix=next(replies)
        wire=[first]
        for token in replies:
            wire.append(token)
            if token.startswith("DONE "):
                break
            require(token.startswith("TOKEN ") and len(wire)<=193,"token sequence")
        timing=LINE.fullmatch(next(replies))
        clock=SENT.fullmatch(next(replies))
        require(timing and clock,"missing client timestamps")
        total,reused,n=map(int,timing.groups()[:3])
        legacy,wall,rate=map(float,timing.groups()[3:])
        first_s,total_s=map(float,clock.groups())
        require(0<legacy<=first_s and first_s+wall<=total_s+2e-6 and total_s<180,"elapsed times")
        require(0<wall and abs(rate*wall-(n-1))<=rate*5.1e-7+wall*5.1e-5,"rate vs time")
        require((total,reused,n)==(len(first.split())-1,int(prefix.split()[1]),len(wire)-2),
                "reported counts")
        reports=[next(replies) for _ in REPLIES]
        require(tuple(s.split()[0] for s in reports)==REPLIES,"missing diagnostic")
        yield dict(q=q,wire=wire,prefix=prefix,replies=reports,port=port,first=first_s,wall=wall,total=total_s)
    take(replies,core.STATE)
    take(replies,"DETACHED")
    require(next(replies,None) is None,"extra responses")


def request(client,arm,stdin,directory,stem):
    # stderr includes every incoming record. Only discard progress and
    # redundant CLI display strings after the client has validated them.
    raw=directory/(stem+".trace")
    with raw.open("xb") as f:
        result=subprocess.run([str(client.resolve()),"nuc","listen",*arguments(arm)],input=stdin,
                              stdout=subprocess.PIPE,stderr=f,timeout=520)
    require(result.returncode==0,("client failed; inspect local trace",raw))
    log=("\n".join(records(raw.read_bytes()))+"\n").encode()
    return log,result.stdout


def digest(data):
    return sha256(data).hexdigest()


def statistics(block):
    seq=sum(r["n"] for r in block)
    count=len(block)
    shown=seq-sum(r["eos"] for r in block)
    wall=sum(r["wall"] for r in block)
    total=sum(r["total"] for r in block)
    return dict(displayed=shown-count, wall=wall, total=total, tps=(shown-count)/wall,
                predictions=(seq-count)/wall,full=shown/total,first=median(r["first"] for r in block),
                hits=sum(r["hits"] for r in block),proposed=sum(r["proposed"] for r in block),
                steps=seq-sum(r["hits"] for r in block),saves=sum(r["saves"] for r in block))


def csv_text(rows):
    s=io.StringIO()
    w=csv.DictWriter(s,fieldnames=list(rows[0]),lineterminator="\n")
    w.writeheader()
    w.writerows(rows)
    return s.getvalue()


def summaries(blocks):
    table=[]
    report=[]
    keyed={}
    for arm in ARM:
        groups=[b for (j,m),b in blocks.items() if m==arm]
        for trial,block in enumerate([sum(groups,[]),*groups]):
            r=dict(arm=arm,trial=trial,**statistics(block))
            table.append(r)
            keyed[arm,trial]=r
            if not trial:
                report.append("{arm} {displayed} displayed / {wall:.5f}s = {tps:.5f} tok/s | {predictions:.5f} predictions/s | "
                              "full {full:.5f} | TTFT {first:.5f}s | {hits}/{proposed} | steps {steps}".format(**r))
    for k in ("tps","full","total","first"):
        def diff(index):
            ratio=keyed["N",index][k]/keyed["Z",index][k]
            return (1-ratio if k in ("total","first") else ratio-1)*100
        diffs=[diff(i) for i in range(1,len(groups)+1)]
        report.append(f"{k} gain {diff(0):+.4f}% | median {median(diffs):+.4f}% | "
                      f"{sum(d>0 for d in diffs)}/{len(diffs)} | "+" ".join(f"{v:+.4f}" for v in diffs))
    task=[]
    for q in (r["q"] for r in blocks[1,"Z"]):
        x,y=(statistics([r for (j,arm),b in blocks.items() if arm==m for r in b if r["q"]==q]) for m in ARM)
        task.append(dict(q=q,before=x["tps"],after=y["tps"],pct=100*(y["tps"]/x["tps"]-1),
                         old_steps=x["steps"],new_steps=y["steps"],displayed=x["displayed"]))
    report.append("Improved questions %d/%d"%(sum(r["pct"]>0 for r in task),len(task)))
    return {"passes.csv":csv_text(table),"questions.csv":csv_text(task),"report.txt":"\n".join(report)+"\n"}


def final_ids(root):
    return {tuple(map(int,s.split()[1:])) for s in (root/"final/1Z.log").read_text().splitlines()
            if s.startswith("INPUT ")}


def evaluate(suite,root,local=None,client=None):
    questions,cap,expected=cases(suite)
    profile=locked()
    require(cap==192,"unexpected limit")
    if client:
        require(digest(client.read_bytes())==profile["sha256"],"CLI changed")
        require(not (root/suite).exists(),"archived result already exists")
        local=local/suite
        local.mkdir(parents=True,exist_ok=False)
    novel=suite in ("final","free")
    if novel:
        exposed,training=exclusions(suite, final_ids(root) if suite=="free" else None)
    receipts={}
    blocks={}
    proposals={}
    unique={}
    renders={}
    references={}
    directory=root/suite
    stdin=commands(questions)
    logs={}
    for trial,sequence in enumerate(order(suite),1):
        for arm in sequence:
            stem=f"{trial}{arm}"
            if client:
                log,printed=request(client,arm,stdin,local,stem)
                stdout=digest(printed)
                (local/(stem+".log")).write_bytes(log)
            else:
                log=(directory/(stem+".log")).read_bytes()
                stdout=json.loads((directory/"control.json").read_text())[stem]["printed"]
            require(re.fullmatch("[0-9a-f]{64}",stdout) and renders.setdefault("display",stdout)==stdout,
                    "rendered output differs")
            require(log==("\n".join(records(log))+"\n").encode(),"uncanonical transcript")
            receipts[stem]={"stdin":digest(stdin),"received":digest(log),"printed":stdout,"args":arguments(arm),
                            "profile":profile}
            logs[stem]=log
            previous=[]
            block=[]
            for (q,_,ids),d in zip(questions,parse(log,arm,questions,profile),strict=True):
                reference=expected.get(q)
                if reference is None:
                    reference=references.setdefault(q,d["wire"])
                r,previous=core.verify_generation(d,previous,reference,ids,cap,d["port"],False)
                key=tuple(previous)
                require(unique.setdefault(key,q)==q and q==d["q"],"duplicate task")
                if novel:
                    require(key not in exposed and fingerprint(key) not in training,"input collision")
                fixed=(r["hits"],r["proposed"],*(r[f"w{i}"] for i in range(1,5)))
                require(proposals.setdefault((arm,q),fixed)==fixed,"nondeterministic proposal")
                r.update(q=q,wall=d["wall"],total=d["total"],first=d["first"])
                block.append(r)
            require(len(block)==len(questions),"truncated pass")
            blocks[trial,arm]=block
            if client:
                print(suite,stem,"{tps:.5f} tok/s | full {full:.5f} | steps {steps}".format(**statistics(block)),flush=True)
    require(len(unique)==len(questions),"inconsistent inputs")
    summary=summaries(blocks)
    summary["control.json"]=json.dumps(receipts,indent=2,sort_keys=True)+"\n"
    if client:
        directory.mkdir(parents=True,exist_ok=False)
        for stem,body in logs.items():
            (directory/(stem+".log")).write_bytes(body)
        for name,body in summary.items():
            (directory/name).write_text(body)
    else:
        for name,body in summary.items():
            require((directory/name).read_bytes()==body.encode(),(suite,name,"archived mismatch"))
    print(summary["report.txt"],end="")


if __name__=="__main__":
    if not __debug__:
        raise SystemExit("enable assertions")
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("suite",choices=["warm","coding","final","free"])
    p.add_argument("--live",action="store_true")
    p.add_argument("--client",type=Path)
    p.add_argument("--local",type=Path)
    a=p.parse_args()
    require(a.live==(a.client is not None)==(a.local is not None),"supply both local directory and client with --live")
    evaluate(a.suite,HERE/"runs",a.local,a.client)
