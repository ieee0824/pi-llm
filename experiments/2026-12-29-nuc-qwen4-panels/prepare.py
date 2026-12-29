"""Build the optional immutable RAM views once. The signed guest owns the model."""
import argparse
import json
import math
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-29-nuc-qwen4-smp"))
from analyze import Replay
from probes import COUNT, client, hello, require

SIZE = 2_585_591_808
COUNT_MATRICES = 415
RECEIPT = f"{SIZE} {COUNT_MATRICES}"


def collect(q):
    before=hello(q,COUNT)
    require(before["runtime"],"warm up the base model before measuring extra RAM")
    q.ask("Q4 SMP","Q4 SMP 2")
    q.ask("Q4 PACKED","Q4 PACKED 0 0")
    require(before["free_bytes"]>SIZE+512*(1<<20),"insufficient RAM for the views")
    start=time.monotonic()
    q.ask("Q4 PACK","Q4 PACK "+RECEIPT)
    elapsed=time.monotonic()-start
    q.ask("Q4 PACKED","Q4 PACKED "+RECEIPT)
    q.state()
    after=q.memory(COUNT)
    # This client uses the same operation at terminal reconnect. It must
    # neither allocate a second copy nor lose the resident model.
    start=time.monotonic()
    q.ask("Q4 PACK","Q4 PACK "+RECEIPT)
    fast=time.monotonic()-start
    q.state()
    require(q.status()==(COUNT,1,1),"model or CPU failure")
    again=q.memory(COUNT)
    delta=before["free_bytes"]-after["free_bytes"]
    require(after["runtime"] and again["runtime"] and SIZE-8*(1<<20)<delta<SIZE+64*(1<<20)
            and abs(again["free_bytes"]-after["free_bytes"])<8*(1<<20),"unexpected guest memory")
    return dict(bytes=SIZE,matrices=COUNT_MATRICES,before=before,after=after,again=again,
                delta_bytes=delta,setup_s=elapsed,repeat_s=fast)


def check(path):
    raw=json.loads((path/"prepare.json").read_text())
    link=Replay(path/"wire.log")
    data=collect(link)
    link.end()
    for key in ("setup_s","repeat_s"):
        require(math.isfinite(raw[key]) and raw[key]>0,"expected positive setup time")
        data[key]=raw[key]
    require(data==raw,"memory or receipt mismatch")
    return data


def run(path):
    path.mkdir()
    with (path/"wire.log").open("x") as f,client(120,f) as q:
        output=collect(q)
    (path/"prepare.json").write_text(json.dumps(output,indent=2)+"\n")
    print(json.dumps(check(path),indent=2))


if __name__=="__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("path",type=Path)
    parser.add_argument("--verify",action="store_true")
    args=parser.parse_args()
    if args.verify:
        print(json.dumps(check(args.path),indent=2))
    else:
        run(args.path)
