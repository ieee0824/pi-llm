"""Summarize Qwen4 evidence. Re-read all scores and timings without using the NUC."""
import argparse
import json
import math
from pathlib import Path
import re
import statistics
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from channel import COUNT, STATE, CHUNK, TOTAL, FRAME
from measure import CASES, ids_for, read_result, comparison, vocab
from layout import REVISION, require

LABELS = {"single":"s1", "next":"n1", "math":"m1", "capital":"capital", "twice":"twice"}
PREFIX = {"reference":"ref", "host":"rust", "nuc":"nuc"}


def run(folder, backend, case, ids, limit):
    item = read_result(folder)
    r = item[0]
    require((r["backend"],r["case"]) == (backend,case), f"wrong run {folder.name}")
    require((r["input"],r["limit"]) == (ids,limit), f"prompt {folder.name}")
    seq = " ".join(str(q[0]) for q in r["tokens"])
    require(vocab("decode",seq.encode()) == (folder/"answer.txt").read_bytes(), "detokenization")
    if backend == "nuc":
        mem=r["memory"]
        require(mem["chunks"]==COUNT and mem["model_bytes"]==TOTAL and mem["runtime"] and
                mem["allocated_bytes"]==(TOTAL+4095)//4096*4096, "model residency")
        lines=(folder/"wire.log").read_text().splitlines()
        check_wire(r,lines)
    return item


def check_wire(r, lines):
    require(lines[:1]==["READY pillm-nuc/1"] and lines[-2:]==["> DETACH","DETACHED"],
            "connection not released")
    require([s for s in lines if s.startswith("VSTATE ")]==[STATE]*3, "CPU state")
    require([s for s in lines if s.startswith("Q4 CHECK ")]==["Q4 CHECK 80 1"],"self-test")
    command='> Q4 ASK {} 1 {}'.format(r["limit"]," ".join(map(str,r["input"])))
    n=len(r["input"])
    expected=[command,f'Q4 START {n} {r["limit"]}']
    expected.extend(f"Q4 INPUT {i}" for i in range(n-1))
    for i,(a,b,x,y) in enumerate(r["tokens"],start=n-1):
        expected.append(f"Q4 TOKEN {i} {a} {b} {x} {y}")
    expected.extend([f'Q4 END {len(r["tokens"])} {int(r["eog"])} {r["calls"]}',"Q4 DONE"])
    require([s for s in lines if s.startswith(("> Q4 ASK","Q4 START","Q4 INPUT","Q4 TOKEN",
                                               "Q4 END","Q4 DONE","ERROR"))] == expected,
            "wire disagrees with output")
    mem=r["memory"]
    want=f'Q4 MEMORY {COUNT} {mem["allocated_bytes"]} 1 {mem["free_bytes"]} {mem["largest_bytes"]}'
    require(want in lines, "memory snapshot")


def receipt(logs):
    # A resume may repeat requests and drop the final STORED line. Accept
    # a lost acknowledgment only when next STATUS confirms the exact byte
    # boundary. A partial page never advances the receive cursor.
    count=0
    transfers=0
    at=None
    last=None
    for file in logs:
        for s in file.read_text().splitlines():
            require(not s.startswith("ERROR"),"guest error")
            m=re.fullmatch(r"Q4 STATUS 1 1 (\d+) (\d+) (\d+) (\d+) [01] 0",s)
            if m:
                n,limit,pos,total=map(int,m.groups())
                require((limit,total)==(COUNT,TOTAL) and n<=COUNT and pos==min(n*CHUNK,TOTAL),
                        "bad guest status")
                require(n==count or (n==count+1 and at in (pos,max(count*CHUNK,((pos-1)//FRAME)*FRAME))),
                        "unexplained RAM cursor")
                count=n
                last=n
                at=None
            elif s.startswith("Q4 SEND "):
                require(last is not None and count<COUNT and
                        s==f"Q4 SEND {count} {min(CHUNK,TOTAL-count*CHUNK)}","bad page start")
                at=count*CHUNK
                transfers+=1
            elif s.startswith("Q4 RECEIVED "):
                require(at is not None and at<min(TOTAL,(count+1)*CHUNK),"unexpected frame")
                at=min(at+FRAME,TOTAL)
                require(s==f"Q4 RECEIVED {at}","bad frame ACK")
            elif s.startswith("Q4 STORED "):
                require(at==min((count+1)*CHUNK,TOTAL) and s==f"Q4 STORED {count} {at}",
                        "bad page confirmation")
                count+=1
                at=None
    require(last==count==COUNT and transfers>=COUNT,"incomplete transfer")
    return {"verified_chunks":count,"send_requests":transfers,"bytes":TOTAL}


def spread(values):
    values=[v for v in values if v is not None]
    if not values:
        return None
    require(all(math.isfinite(v) and v>=0 for v in values),"timing range")
    return dict(n=len(values),min=min(values),median=statistics.median(values),max=max(values))


def collect(data,logs,development,scalar_tag=""):
    require(not scalar_tag or re.fullmatch("[A-Za-z0-9]+",scalar_tag), "invalid scalar tag")
    out={"revision":REVISION, "transfer":receipt(logs), "cases":{}}
    for case,(_,limit) in CASES.items():
        dev=case in ("single","next","math")
        if not dev and development:
            continue
        ids,_=ids_for(case)
        def get(backend,tag=None):
            version=scalar_tag+"-" if backend=="host" and scalar_tag else ""
            path=data/(PREFIX[backend]+"-"+version+(tag or LABELS[case]))
            return run(path,backend,case,ids,limit)
        ref=get("reference")
        nuc=get("nuc")
        result=dict(reference=comparison(ref,nuc),nuc=[nuc[0]],ref=ref[0])
        if dev:
            host=get("host")
            result["scalar"]=comparison(host,nuc)
            result["host"]=host[0]
        else:
            result["text"]={
                key:(data/(PREFIX[key]+"-"+LABELS[case])/"answer.txt").read_text(errors="replace")
                for key in ("nuc","reference")
            }
        if case=="math":
            result["repeat"]=[]
            for tag in ["m2","m3"]:
                item=get("nuc",tag)
                repeat=comparison(nuc,item)
                result["repeat"].append(repeat)
                result["nuc"].append(item[0])
            result["spread"]={k:spread([r[k] for r in result["nuc"]]) for k in
                              ("first_s","total_s","tps","predictions_per_s","display_tps")}
        out["cases"][case]=result
    return out


if __name__=="__main__":
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument("data",type=Path)
    ap.add_argument("logs",type=Path,nargs="+")
    ap.add_argument("--development",action="store_true",help="skip both held-out examples")
    ap.add_argument("--scalar-tag",default="",help="optional label in rust-LABEL-s1 etc.")
    a=ap.parse_args()
    results=collect(a.data,a.logs,a.development,a.scalar_tag)
    print(json.dumps(results,indent=2,ensure_ascii=False,allow_nan=False))
