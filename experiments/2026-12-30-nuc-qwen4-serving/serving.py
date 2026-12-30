"""Measure an independently selected Q8 configuration on code and a 2048-position replay."""
import argparse
from collections import defaultdict
from math import ceil
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
Q8 = HERE.parent / "2026-12-30-nuc-qwen4-q8"
JOINT = HERE.parent / "2026-12-30-nuc-qwen4-joint"
sys.path[:0] = [str(Q8), str(JOINT)]
import joint
from q8study import (BASE, HELD, Trial, execute, require, verify_summary)
from reproduce import replay_h, replay_j
from score import describe, phase_cost, tag

CODE, LONG = CASES = "intervals", "long2032"
PROMPT = ("Write only Python code. Implement merge_intervals(intervals) for a list of integer "
          "(start, end) pairs. Merge touching intervals, support an empty list, and leave the "
          "argument unchanged. Include three assert statements covering a disjoint pair, an "
          "overlap and an empty list.")
DIGEST = "3349591e62cfe22aebe39a8f7ad7f468ed9843633d0705dd22e78e3d5f067e8e"


def configurations():
    _, control = replay_h(Q8 / "results")
    _, selected = replay_j(JOINT / "results", control)
    require(DIGEST not in {value[1] for value in (*HELD.values(), *joint.HELD.values())},
            "shared evaluation question")
    return list(dict.fromkeys((BASE, selected)))


def schedule(case, configs):
    first = configs if case == CODE else configs[::-1]
    second = first[::-1]
    ready = None
    for turn, order in enumerate((first, first, second, second, first)):
        for conf in order:
            if ready != conf:
                yield Trial("prime", conf, 0, "cold")
                ready = conf
            yield Trial(case, conf, turn, "hit")


def observed(q, r, replay):
    joint.observe(q, r, replay)
    # Cross-check against g's short and long single-position records:
    # 793 base jobs/position, plus 36 jobs when predicting. A group
    # avoids another dispatch per extra position for each eligible slab.
    n = len(r["input"]) - r["skipped"] + len(r["tokens"]) - 1
    base = 793*n + 36*len(r["tokens"])
    slabs = {"pair4": 60, "qkv4": 100, "proj4": 140}[r["method"]]
    base -= slabs*(r["twos"] + 3*r["fours"])
    require(r["stats"]["jobs"] == base - r["avoided_jobs"], "unexpected total jobs")


def intervals(times):
    steps = sorted(1000*(b-a) for a, b in zip(times, times[1:]))
    require(len(steps) > 0 and steps[0] > 0, "missing positive token intervals")
    return dict(step_ms=median(steps), p95_ms=steps[ceil(0.95*len(steps))-1], worst_ms=steps[-1])


def decision(a, b):
    require(len(a) == len(b) == 4 and min(*a, *b) > 0, "missing repeated rates")
    gain = 100*(median(b)/median(a)-1)
    wins = sum(x < y for x, y in zip(a, b))
    losses = sum(x > y for x, y in zip(a, b))
    result = ("supported" if gain >= 1 and wins >= 3 else
              "slower" if gain <= -1 and losses >= 3 else "uncertain")
    return dict(gain_pct=gain, wins=wins, losses=losses, result=result)


def summarize(rows, case, configs):
    timed = defaultdict(list)
    for r in rows:
        if r["case"] != case or r["audit"]:
            continue
        key = r["mode"], r["method"]
        require(r["skipped"] == 16 and r["iteration"] == len(timed[key]) + 1,
                "warm pair order")
        metrics = phase_cost(r)
        metrics.update(intervals(r["received_s"]), full_tps=r["full_tps"])
        timed[key].append(metrics)
    require(set(timed) == set(configs) and all(len(t) == 4 for t in timed.values()), "rounds")
    anchor = next(r for r in rows if r["case"] == case)
    n, m = len(anchor["input"]), len(anchor["tokens"])
    require((n, anchor["limit"]) == ((77, 128) if case == CODE else (2032, 17)),
            "input or output cap changed")
    require(case != LONG or m == 17, "shorter boundary test")
    result = dict(case=case, configs=[tag(c) for c in configs], inputs=n, visible=anchor["visible"],
                  eog=anchor["eog"], predictions=m, stats=describe({case: timed}))
    if len(configs) == 2 and all(p["tps"] for series in timed.values() for p in series):
        result["comparison"] = decision(*([p["tps"] for p in timed[c]] for c in configs))
        if case == CODE and anchor["visible"] < 64:
            result["comparison"]["result"] = "too short"
    return result


def evaluate(root, case, configs, *, live=False, raw=False, binary=None):
    path = root / case
    rows, meta = execute(path, list(schedule(case, configs)), (CODE,) if case == CODE else (),
                         {CODE: (PROMPT, DIGEST)}, False, live, raw, binary,
                         setup=joint.setup, observe=observed, limit=128)
    result = dict(meta=meta, **summarize(rows, case, configs))
    verify_summary(path, result, live or binary)
    return result


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("case", choices=CASES)
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    p.add_argument("--reference", type=Path)
    a = p.parse_args()
    require((not a.reference or a.case == CODE) and
            (not a.run or a.case != CODE or a.reference), "provide the code reference executable")
    configs = configurations()
    for case in CASES:
        current = case == a.case
        result = evaluate(a.root, case, configs, live=current and a.run, raw=a.raw,
                          binary=a.reference if current else None)
        print(case, result["visible"], "displayed, EOG", result["eog"],
              result.get("comparison", "single configuration"), flush=True)
        if current:
            break


if __name__ == "__main__":
    main()
