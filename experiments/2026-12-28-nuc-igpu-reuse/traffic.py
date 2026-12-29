"""Count messages and logical loads for the observed speculative widths.

This is a byte trace model. There are no simulated latencies, hits or tokens/s.
"""
import csv
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent / "2026-12-28-nuc-3b-code" / "board"
WEIGHTS = 151936*1280
INPUT = 9496*64*96
LOADS = (5,5,6,6)


def counts(ns):
    calls = sum(ns)
    outputs = sum(i*n for i,n in enumerate(ns,1))
    raw = (WEIGHTS + INPUT)*outputs
    grouped = WEIGHTS*calls + INPUT*outputs
    sends = sum(a*b for a,b in zip(ns, LOADS, strict=True))*9496*64
    return (f"w={'/'.join(map(str,ns))} positions={outputs} "
            f"weights={outputs}->{calls} (-{100*(1-calls/outputs):.2f}%) "
            f"load_B={raw}->{grouped} (-{100*(1-grouped/raw):.2f}%) "
            f"load_sends={outputs*5*9496*64}->{sends}")


def workload(name):
    trials = {}
    with (ROOT/name/"answers.csv").open() as f:
        for r in csv.DictReader(f):
            if (r["port"],r["draft"],r["attention"],r["swiglu"]) != (
                    "zswap","3:40:dep-80-70-70","soft","wide"):
                continue
            task, trial = int(r["task"]), int(r["trial"])
            w = tuple(int(r[f"w{i}"]) for i in range(1,5))
            assert sum(w) + int(r["hits"]) == int(r["n"])-1
            assert sum(i*n for i,n in enumerate(w)) == int(r["proposed"])
            assert task not in trials.setdefault(trial,{})
            trials[trial][task] = (w,int(r["n"]),r["digest"])
    assert set(trials)=={1,2} and trials[1]==trials[2]
    jobs = trials[1]
    assert sorted(jobs)==list(range(1,len(jobs)+1))
    ns = [sum(x) for x in zip(*(j[0] for j in jobs.values()))]
    print(name, f"verified_trials=2 tasks={len(jobs)} predictions={sum(j[1] for j in jobs.values())}")
    print("continuation",counts(ns))
    ns[0] += len(jobs)
    print("including_first",counts(ns))


if __name__ == "__main__":
    for i in range(4):
        print("uniform",counts([int(j==i) for j in range(4)]))
    for name in ("coding","history"):
        workload(name)
