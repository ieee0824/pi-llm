"""Development grid. Every split runs with a complete CPU oracle, outside the timed interval."""
from pathlib import Path
import argparse
import json
import re
from statistics import median
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from four_run import (DIVISIONS, STATE, connect, numbers, prompts, request, require,
                      verify)


def sweep(root):
    qs, limit, refs = prompts("coding")
    i, task, ids = qs[3]
    root.mkdir(parents=True,exist_ok=False)
    with (root/"wire.log").open("x") as log, (root/"observations.jsonl").open("x") as data, connect(log) as b:
        require(b.live,"need a verified four-column device")
        b.config()
        b.ask("VSTATE",STATE)
        hz = median(numbers(b.ask("CLOCK"),"CLOCK",5))*50
        require(2.95e9<hz<3.05e9,"TSC")
        serial = None
        for trial, order in enumerate((DIVISIONS,DIVISIONS[::-1]),1):
            for groups in order:
                response = b.ask(f"FOUR CHECK {groups}")
                match = re.fullmatch(r"FOUR check serial=([0-9]+)",response)
                require(match and (serial is None or serial == int(match[1])), response)
                serial = int(match[1])
                raw = dict(division=groups, **request(b,task,limit))
                print(json.dumps(dict(trial=trial, mode="check",stage="coding",task=i,
                                      serial=serial,hz=hz,**raw),separators=(",",":")),file=data,flush=True)
                row,_ = verify(raw,[],refs[i],ids,limit,serial,"check",hz)
                require(row["calls"]==6,"development count")
                serial = row["serial"]
                print("verified",trial,groups,"width4",row["w4"],"CPU/combined/queue/join_ms",
                      *(round(row[k]*1e3/hz/6,5) for k in ("cpu","gpu","queue","join")),flush=True)
                b.ask("VSTATE",STATE)
        b.ask("FOUR CPU", f"FOUR cpu serial={serial}")


def select(path):
    qs, limit, refs = prompts("coding")
    data = list(map(json.loads,path.read_text().splitlines()))
    rows = {i:[] for i in DIVISIONS}
    last = None
    for index,(g,d) in enumerate(zip((*DIVISIONS,*DIVISIONS[::-1]),data,strict=True)):
        require(d["stage"]=="coding" and d["task"]==4 and d["mode"]=="check"
                and d["trial"]==1+index//len(DIVISIONS) and d["division"]==g
                and (last is None or d["serial"]==last),"incorrect grid")
        r,_ = verify(d,[],refs[4],qs[3][2],limit,d["serial"],"check",d["hz"])
        require(r["calls"]==6, "development count")
        last = r["serial"]
        rows[g].append(r)

    def avg(g, field):
        return sum(r[field]*1e3/r["ticks_s"] for r in rows[g])/12
    for g in rows:
        print("gpu_rows",128*g,"cpu_rows",151936-128*g,
              "ms_1_2",*(round(r["gpu"]*1e3/r["ticks_s"]/6,5) for r in rows[g]),
              *(f"{k}_ms={avg(g,k):.5f}" for k in ("gpu","cpu","stage","queue","join","read")))
    choice = min(rows,key=lambda g:avg(g,"gpu"))
    print("selected",choice,"groups", "checked",sum(r["checked"] for group in rows.values() for r in group))
    return choice


if __name__=="__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--live",action="store_true")
    p.add_argument("root",type=Path)
    args = p.parse_args()
    if args.live:
        sweep(args.root)
    select(args.root/"observations.jsonl")
