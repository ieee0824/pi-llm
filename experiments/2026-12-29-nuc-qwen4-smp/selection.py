"""Rank development timings only. Confirmatory prompts never enter this script."""
import argparse
import json
from pathlib import Path
import sys
from statistics import median

HERE=Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from analyze import Replay, read_stage
from bench import match
from paired import collect


def candidates(path):
    latest = {}
    target = None
    for stage in ("speed","panels","gates"):
        rows,_ = read_stage(path/stage,stage)
        grouped = {}
        for r in rows:
            if target is None and r["audit"]:
                target = r
            if target is not None:
                match(r,target)
            if not r["audit"] and r["width"]==4:
                grouped.setdefault(r["mode"], []).append(r)
        latest.update(grouped)
    rank = sorted((median(r["total_s"] for r in rows), mode) for mode,rows in latest.items())
    return rank, [mode for t,mode in rank if t<=rank[0][0]*1.015], target


def choose(path, tiebreak=None):
    rank, group, target=candidates(path)
    result={"seconds":rank, "candidates":group, "winner":None}
    if len(group)==1:
        result["winner"]=group[0]
    elif tiebreak:
        data,_=collect(Replay(tiebreak/"wire.log"), tiebreak, "tie", group, replay=True)
        for r in data:
            match(r,target)
        series={name:[r["total_s"] for r in data if r["mode"]==name and r["iteration"]] for name in group}
        fast=min(group,key=lambda name: median(series[name]))
        def test(name):
            s=series[name]
            diff=1-median(series[fast])/median(s)
            wins=sum(a<b for a,b in zip(series[fast],s,strict=True))
            return dict(fraction=diff, wins=wins, decisive=diff>=.005 and wins>=5)
        tests={name:test(name) for name in group if name!=fast}
        equal=[fast]+[k for k in tests if not tests[k]["decisive"]]
        def cost(mode):
            extra=(2_233_794_560 if mode.startswith("p8") else
                   351_797_248 if mode.startswith("p16") else
                   2_585_591_808 if mode.startswith("p") or mode=="rfast" else 0)
            return extra, min(r["stats"]["jobs"] for r in data if r["mode"]==mode), median(series[mode])
        result.update(tie_seconds=series, tests=tests, winner=min(equal,key=cost))
    return result


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("path",type=Path)
    p.add_argument("--tie",type=Path)
    args=p.parse_args()
    print(json.dumps(choose(args.path,args.tie),indent=2))
