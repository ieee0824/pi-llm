"""Qwen4 text-only cases. No training, shell evaluation or generated code execution."""
import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import re
import subprocess
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from channel import (COUNT,EOG,STATE,VOCAB,ROOT,client,transfer,as_float,
                     top_two,valid_question)
from fetch import CACHE, DISK
from layout import name, require, load, REVISION, FILES

BUILD = ROOT/"build/nuc/qwen-moe"
REFERENCE = BUILD/"reference"
HOST = BUILD/"qwen4-host"
CASES = {
    "single": (None, 1),
    "next": (None, 2),
    "math": ("1+1は？数字だけで答えてください。", 8),
    "capital": ("日本の首都はどこですか。都市名だけで答えてください。", 12),
    "twice": ("Return only Python code for a function twice(n) that returns n multiplied by two.", 32),
}


def vocab_metadata():
    # Only the pinned, tensor-free first shard is needed to talk to an
    # already-resident guest. Never redirect uploads or reference inference.
    folder = CACHE if DISK.is_mount() else BUILD / "vocabulary"
    meta = folder / name(1)
    size,sha=FILES[0]
    require(not folder.is_symlink() and not meta.is_symlink() and
            meta.is_file() and meta.stat().st_size==size,
            "missing or wrong vocabulary file")
    with meta.open("rb") as f:
        require(hashlib.file_digest(f,"sha256").hexdigest()==sha,"wrong vocabulary digest")
    return meta


def vocab(mode, text=b""):
    require(mode in ("encode","raw","decode","pieces","eog"), "vocabulary operation")
    meta = vocab_metadata()
    proc=subprocess.run([REFERENCE,meta,mode],input=text,stdout=subprocess.PIPE,
                        stderr=subprocess.PIPE,timeout=90)
    if proc.returncode:
        if mode in ("encode", "raw") and proc.stderr.rstrip().endswith(
                (b"reference: prompt length", b"reference: prompt bytes")):
            raise ValueError("question bounds")
        raise RuntimeError(proc.stderr[-1000:].decode(errors="replace"))
    return proc.stdout


def ids_for(case):
    prompt,limit=CASES[case]
    if prompt is None:
        tokens=[248045] if case=="single" else [248045, 123]
    else:
        tokens=list(map(int,vocab("encode",prompt.encode()).split()))
    valid_question(tokens,limit)
    return tokens,limit


def timing(d):
    times=d["received_s"]
    require(times and len(times)==len(d["tokens"]) and math.isfinite(d["total_s"]) and
            all(0<a<b for a,b in zip(times,times[1:]+[d["total_s"]])), "clock")
    visible=len(times)-int(d["eog"])
    dt=times[-1]-times[0]
    visible_dt=times[visible-1]-times[0] if visible>1 else 0.0
    return dict(visible=visible,first_s=times[0],decode_s=dt,
                full_tps=visible/d["total_s"],
                tps=(visible-1)/dt if visible>1 and dt else None,
                display_tps=(visible-1)/visible_dt if visible_dt else None,
                predictions_per_s=(len(times)-1)/dt if dt else None)


def local(run,backend,tokens,limit,trace):
    output=run/"first.f32"
    if backend=="reference":
        cmd=[REFERENCE,CACHE/name(1),"run"]
    else:
        require(backend=="host", "local backend")
        cmd=[HOST]
    cmd.extend([str(limit),output])
    if trace:
        cmd.append(run/"trace.bin")
    stdin=(" ".join(map(str,tokens))+"\n").encode()
    start=time.monotonic()
    with (run/"model.log").open("xb") as log, (run/"tokens.txt").open("xb") as out:
        subprocess.run(cmd,input=stdin,stdout=out,stderr=log,check=True,
                       env={**os.environ,"Q4_CACHE":str(CACHE)})
    seconds=time.monotonic()-start
    pred=[]
    for line in (run/"tokens.txt").read_text().splitlines():
        m=re.fullmatch(r"TOKEN (\d+) (\d+) (\d+) ([0-9a-f]{8}) ([0-9a-f]{8})",line)
        require(m and int(m[1])==len(pred)+len(tokens)-1,"host token position")
        pred.append((int(m[2]),int(m[3]),m[4],m[5]))
    require(pred, "missing CPU response")
    return dict(input=tokens,limit=limit,tokens=pred,eog=pred[-1][0] in EOG,process_s=seconds)


def board(run,tokens,limit,timeout):
    with (run/"wire.log").open("x") as f,client(timeout,f) as q:
        n,state,wide=q.hello()
        require(n==COUNT and state==STATE and wide==1,"not the ready NUC")
        r,scores=q.decode(tokens,limit,True)
        q.state(STATE)
        require(q.status()==(COUNT,1,1),"lost model")
        r["memory"]=q.memory(COUNT)
        require(r["memory"]["runtime"],"missing runtime")
        with (run/"first.f32").open("xb") as out:
            out.write(scores)
    r.update(timing(r))
    return r


def verify(r,score):
    ids=r["input"]
    valid_question(ids,r["limit"])
    pred=r["tokens"]
    require((len(pred)==r["limit"] or r["eog"]) and 1<=len(pred)<=r["limit"],"truncated response")
    require(all(p[0] not in EOG for p in pred[:-1]) and r["eog"]==(pred[-1][0] in EOG),"end token")
    for a,b,u,v in pred:
        x,y=as_float(u),as_float(v)
        require(math.isfinite(x) and math.isfinite(y) and 0<=min(a,b)<max(a,b)<VOCAB and
                (x>y or x==y and a<b), "invalid top two")
    require(tuple(pred[0])==top_two(score),"logit mismatch")
    require(hashlib.sha256(score).hexdigest()==r["sha256"],"score hash")
    if r["backend"]=="nuc":
        require(r["calls"]>0 and all(r[k]==v for k,v in timing(r).items()),"timing or state")
    return memoryview(score).cast("f")


def one(backend,case,run,trace,timeout):
    require(not trace or backend!="nuc","host tracing only")
    tokens,limit=ids_for(case)
    run.mkdir(parents=True,exist_ok=False)
    print(backend,case,"input",len(tokens),"limit",limit,flush=True)
    r=board(run,tokens,limit,timeout) if backend=="nuc" else local(run,backend,tokens,limit,trace)
    score=(run/"first.f32").read_bytes()
    r.update(backend=backend,case=case,revision=REVISION,sha256=hashlib.sha256(score).hexdigest())
    verify(r,score)
    seq=" ".join(str(p[0]) for p in r["tokens"])
    text=vocab("decode",seq.encode())
    (run/"answer.txt").write_bytes(text)
    r["visible_sha256"]=hashlib.sha256(text).hexdigest()
    (run/"result.json").write_text(json.dumps(r,indent=2)+"\n")
    print("ids",seq,"eog",r["eog"],"first",r["tokens"][0],flush=True)
    print("text",ascii(text.decode("utf8",errors="replace")),flush=True)
    if backend=="nuc":
        print("timing",json.dumps(timing(r)),flush=True)


def read_result(run):
    r=json.loads((run/"result.json").read_text())
    score=verify(r,(run/"first.f32").read_bytes())
    text=(run/"answer.txt").read_bytes()
    require(r["revision"]==REVISION and hashlib.sha256(text).hexdigest()==r["visible_sha256"],
            "wrong model or output hash")
    return r,score


def similarity(x,y):
    require(len(x)==len(y) and len(x)>0,"lengths")
    xx=math.fsum(v*v for v in x)
    yy=math.fsum(v*v for v in y)
    xy=math.fsum(a*b for a,b in zip(x,y,strict=True))
    if min(xx,yy)==0:
        return float(xx==yy)
    return xy/math.sqrt(xx*yy)


def comparison(left,right):
    (a,x),(b,y)=left,right
    require(a["case"]==b["case"],"different cases")
    require(a["input"]==b["input"] and a["limit"]==b["limit"],"unpaired prompt")
    common=0
    for p,q in zip(a["tokens"],b["tokens"]):
        if p[0]!=q[0]:
            break
        common+=1
    def top(d):
        t=d["tokens"][0]
        return dict(ids=t[:2],margin=as_float(t[2])-as_float(t[3]))
    cos=similarity(x,y)
    out=dict(case=a["case"],a=top(a),b=top(b),cosine=cos,
             max_abs=max(abs(m-n) for m,n in zip(x,y)),identical_logits=a["sha256"]==b["sha256"],
             same_top_two_bits=a["tokens"]==b["tokens"],common_prefix=common,
             tokens_identical=len(a["tokens"])==len(b["tokens"])==common,
             visible_identical=a["visible_sha256"]==b["visible_sha256"],eog=[a["eog"],b["eog"]],
             first_pass=cos>=0.99 and common>=1)
    return out


def compare(left,right):
    out=comparison(read_result(left),read_result(right))
    print(json.dumps(out,indent=2))
    return out


def main():
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--timeout",type=int,default=120)
    op=ap.add_subparsers(dest="op",required=True)
    op.add_parser("status")
    upload=op.add_parser("transfer")
    upload.add_argument("log",type=Path)
    test=op.add_parser("measure")
    test.add_argument("backend",choices=("nuc","host","reference"))
    test.add_argument("case",choices=CASES)
    test.add_argument("run",type=Path)
    test.add_argument("--trace",action="store_true")
    diff=op.add_parser("compare")
    diff.add_argument("left",type=Path)
    diff.add_argument("right",type=Path)
    args=ap.parse_args()
    require(1<=args.timeout<=1800,"deadline")
    if args.op=="compare":
        compare(args.left,args.right)
    elif args.op=="status":
        with client(args.timeout) as c:
            status=c.hello()
            print("page, CPU state, VNNI",status)
            print("memory",c.memory(status[0]))
    else:
        require(DISK.is_mount() and CACHE.stat().st_dev==DISK.stat().st_dev,"Cache missing")
        if args.op=="transfer":
            load(CACHE)
            with args.log.open("x") as f:
                transfer(CACHE,f,args.timeout)
        else:
            one(args.backend,args.case,args.run,args.trace,args.timeout)


if __name__=="__main__":
    main()
