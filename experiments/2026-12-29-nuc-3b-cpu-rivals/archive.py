"""Check mode changes, true prompt bytes, VSTATE receipts and the entire wire.
Store the measurements plus control lines. Repeated progress markers stay local.
"""
import argparse
import hashlib
import json
from pathlib import Path
from statistics import median
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from rivals import (replay, inputs, order, commands, STATE, MODEL, KERNEL,
                    require, keyframe, numbers)
from body_run import REPORTS


def stream(src,stage,modes):
    with (src/"observations.jsonl").open() as f:
        data=iter(map(json.loads,f))
        questions,cap,_=inputs(stage)
        yield "READY pillm-nuc/1"
        for cmd,reply in (("PING","PONG"),("CAPS","RAM 1"),("IGPU SESSION","SESSION id=0 max=24 ready=0"),
                          ("STATUS",f"MODEL {MODEL} {KERNEL}"),("VSTATE",STATE),("REUSE","REUSE 1")):
            yield "> "+cmd
            yield reply
        yield "> CLOCK"
        yield None
        for seq in order(stage,modes):
            for arm in seq:
                for cmd in commands(stage,arm):
                    yield "> "+cmd
                    yield cmd
                for i,q,_ in questions:
                    row=next(data)
                    yield "> "+keyframe(q,cap)
                    yield row["wire"][0]
                    yield row["prefix"]
                    yield from row["wire"][1:]
                    for cmd,line in zip((*REPORTS,"AUXSTATS"),(*row["replies"],row["aux"]),strict=True):
                        yield "> "+cmd
                        yield line
                    if "delivery" in row:
                        yield "> TXSTATS"
                        yield row["delivery"]
                    if "gqa" in row:
                        yield "> GQASTATS"
                        yield row["gqa"]
                yield "> VSTATE"
                yield STATE
        yield from ("> PORT zswap","PORT zswap","> VSTATE",STATE,"> DETACH","DETACHED")
        require(next(data,None) is None,"extra records")


def archive(src,stage,modes,dst=None):
    groups=replay(src,stage,modes,report=False)
    lines=stream(src,stage,modes)
    if dst:
        raw=(src/"wire.log").read_bytes()
        wire=(s for s in raw.decode("ascii").splitlines() if not s.startswith("PROGRESS "))
        for expected,actual in zip(lines,wire,strict=True):
            if expected is None:
                clock=actual
            else:
                require(expected==actual,"raw wire vs observation mismatch")
    else:
        controls=json.loads((src/"control.json").read_text())
        clock=controls["clock"]
    hz=median(numbers(clock,"CLOCK",5))*50
    records=(src/"observations.jsonl").read_bytes()
    require(all(json.loads(row)["hz"]==hz for row in records.splitlines()),"uncalibrated clock")
    canonical="".join((clock if s is None else s)+"\n" for s in stream(src,stage,modes))
    info=dict(stage=stage,modes=modes,clock=clock,lines=canonical.count("\n"),
              wire_without_progress=hashlib.sha256(canonical.encode()).hexdigest(),
              observations=hashlib.sha256(records).hexdigest())
    if dst:
        dst.mkdir(parents=True,exist_ok=False)
        (dst/"observations.jsonl").write_bytes(records)
        (dst/"control.json").write_text(json.dumps(info,indent=2)+"\n")
    else:
        require(info==controls,"receipt hash or order changed")
    print("PASS",stage,modes,len(groups),"passes",sum(len(block) for block in groups.values()),"answers")


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage")
    p.add_argument("modes")
    p.add_argument("path",type=Path)
    p.add_argument("--copy",type=Path)
    a=p.parse_args()
    archive(a.path,a.stage,a.modes,a.copy)
