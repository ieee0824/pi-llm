"""Exercise two and four full-size MoE positions before installing model data."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-q8"))
from micro import Replay, client, clock, hello, require, stats

A, V, G, P, GV, PV = MODES = ("tvfast", "k-tvfast", "g-tvfast", "p-tvfast",
                               "kg-tvfast", "kp-tvfast")


def probe(q, mode, n):
    task = f"routes{n}" if n else "q8k"
    cmd = f"Q4 TEST {mode} 4 {task}"
    response = q.ask(cmd)
    require(response.startswith(cmd + " "), response[:156])
    value, fields = response[len(cmd) + 1:].split(" ", 1)
    s = stats(fields, 4)
    if not n:
        require(mode == PV and value == "52" and s["entered"] == [299, 0, 0, 0]
                and not s["jobs"] and not any(s["work"]) and not s["total"], "Q8_K check")
    else:
        jobs = n if mode in (A, V) else 1
        require(n in (2, 4) and mode in MODES and int(value) == 6144*n
                and s["jobs"] == jobs and s["work"] == [2*n]*4
                and all(s["entered"]) and s["ticks"][4] == sum(s["ticks"]) > 0,
                "group comparison")
    q.state()
    return dict(mode=mode, positions=n, count=int(value), **s)


def collect(q, modes):
    require(modes in (MODES, (A, V)), "unplanned modes")
    before = hello(q, 0)
    for op in ("Q8", "JOINT", "BLOCK4", "EXPERT"):
        q.ask("Q4 " + op, "Q4 " + op + " 1")
    q.ask("Q4 EXPERT LAST", "ERROR Q4 no stats")
    hz = clock(q)
    check = probe(q, PV, 0)
    rows = []
    for n in (2, 4):
        for mode in modes:
            r = probe(q, mode, n)
            if mode in (V, GV, PV):
                # Exactly one extra guard per position on the BSP and one
                # for each projected hidden activation on its owning worker.
                plain = {V: A, GV: G, PV: P}[mode]
                base = next(t for t in rows if t["mode"] == plain and t["positions"] == n)
                require([a - b for a, b in zip(r["entered"], base["entered"], strict=True)]
                        == [3*n, 2*n, 2*n, 2*n], "unexpected vector preparation count")
            rows.append(r)
    q.ask("Q4 EXPERT LAST", "ERROR Q4 no stats")
    require(q.status() == (0, 1, 1), "changed app state")
    return dict(check=check, rows=rows, before=before, after=q.memory(0), hz=hz)


def evaluate(path, modes, live=False):
    wire = path / "wire.log"
    if live:
        path.mkdir()
        with wire.open("x") as file, client(180, file) as q:
            measured = collect(q, modes)
    q = Replay(wire)
    result = collect(q, modes)
    q.end()
    summary = path / "summary.json"
    if live:
        require(measured == result, "changed probe transcript")
        with summary.open("x") as out:
            print(json.dumps(result, indent=2, allow_nan=False), file=out)
    require(json.loads(summary.read_text()) == result, "probe summary")
    return result


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("folder", type=Path)
    p.add_argument("--run", action="store_true")
    args = p.parse_args()
    sys.path.insert(0, str(HERE))
    from experts import configurations
    modes = tuple(m for m, _ in configurations())
    result = evaluate(args.folder, modes, args.run)
    for row in result["rows"]:
        print(row["mode"], row["positions"], row["count"], row["entered"],
              round(row["ticks"][4]*1000/result["hz"], 4))
