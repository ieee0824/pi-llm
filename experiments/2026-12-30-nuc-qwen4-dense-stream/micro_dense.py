"""Measure exact BF16 variants in isolation. Replay by default."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-decode10"))
from micro_decode import Replay, client, clock, hello, require, spread, stats

NAMES = ("x", "fc-x", "bc-x")


def check(q, stem, small):
    task = "dense-lite" if small else "dense"
    cmd = f"Q4 TEST {stem}-tvfast 4 {task}"
    line = q.ask(cmd)
    require(line.startswith(cmd + " "), line[:150])
    number, raw = line[len(cmd)+1:].split(" ", 1)
    r = stats(raw, 4)
    jobs, guards, work = (3, 3, 3) if small else (24, 56, 2128)
    require(r["work"] == [work]*4 and r["entered"] == [guards]*4 and r["jobs"] == jobs
            and int(number) == work*32, "BF16 output coverage")
    require(sum(r["ticks"]) == r["ticks"][2] > 0, "BF16 timing")
    q.state()
    return dict(profile=stem, outputs=int(number), **r)


def collect(q, live=False):
    hello(q, 0)
    for cap in ("Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER", "DECODE", "STREAM", "DENSE"):
        q.ask("Q4 "+cap, "Q4 "+cap+" 1")
    q.ask("Q4 DENSE INFO", "Q4 DENSE INFO 0")
    q.ask("Q4 STREAM INFO", "Q4 STREAM INFO 0 0")
    hz = clock(q)
    checks = [check(q, s, True) for s in NAMES]
    runs = []
    rotate = NAMES[1:] + NAMES[:1]
    for turn, order in enumerate((NAMES, NAMES, NAMES[::-1], rotate, rotate[::-1])):
        for stem in order:
            r = check(q, stem, False)
            runs.append(dict(turn=turn, **r))
            if live:
                print(turn, stem, round(r["ticks"][2]*1e3/hz, 4), flush=True)
    require(q.status() == (0, 1, 1), "model not empty")
    output = {}
    for stem in NAMES:
        rows = [r for r in runs if r["turn"] and r["profile"] == stem]
        require(len(rows) == 4, "missing comparisons")
        output[stem] = dict(bf16_ms=spread([r["ticks"][2]*1e3/hz for r in rows]),
                            guards=sum(rows[0]["entered"]))
    return dict(modes=output, hz=hz, values=sum(r["outputs"] for r in checks+runs))


def analyze(path, live=False):
    wire = path / "wire.log"
    if live:
        path.mkdir()
        with wire.open("x") as f, client(120, f) as q:
            actual = collect(q, True)
    log = Replay(wire)
    data = collect(log)
    log.end()
    if live:
        require(actual == data, "probe replay")
    return data


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("folder", type=Path)
    p.add_argument("--run", action="store_true")
    a = p.parse_args()
    print(json.dumps(analyze(a.folder, a.run), indent=2, sort_keys=True))
