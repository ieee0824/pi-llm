"""Run the no-model Q4_K and HC checks, or replay an existing transcript."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-q8"))
from micro import Replay, client, clock, hello, require, stats, spread

PROFILES = ("kp", "z", "b", "zb", "h", "zh", "bh", "x2", "x")
MODES = tuple(p + "-tvfast" for p in PROFILES)
SPLIT = {m: (2 if m == "x2" else 4 if m in ("b", "zb", "bh", "x") else 1)
         for m in PROFILES}


def check(q, mode, detail):
    cmd = f"Q4 TEST {mode} 4 {detail}"
    line = q.ask(cmd)
    require(line.startswith(cmd + " "), line[:160])
    n, raw = line[len(cmd)+1:].split(" ", 1)
    pages = detail == "pages"
    s = stats(raw, 4, pages=pages)
    if pages:
        require(int(n) == 2568 and s["jobs"] == 5 and s["work"] == [20]*4,
                "HC and routed page coverage")
    else:
        profile = mode.split("-")[0]
        small = detail == "decode-lite"
        hc = profile in PROFILES[4:]
        rows = 7 if small else 2048
        reps = 1 if small else 8
        gates = (32 if small else 2048) if hc else 0
        scale = SPLIT[profile]
        entries = int(hc)
        for stride in (288,1152):
            limit = min(128*scale,(128*scale << 10)//stride)
            entries += reps*((rows+limit-1)//limit)
        require(s["entered"] == [entries]*4 and s["jobs"] == 2*reps+int(hc), "guard/job count")
        require(s["work"] == [2*rows*reps + gates//32]*4, "row distribution")
        require(int(n) == 8*rows*reps + gates, "short dot/HC check")
        require(sum(s["ticks"]) == s["ticks"][4] > 0, "expert timing")
    q.state()
    return dict(mode=mode, count=int(n), **s)


def collect(q, live=False):
    before = hello(q, 0)
    for name in ("Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER", "DECODE"):
        q.ask("Q4 " + name, "Q4 " + name + " 1")
    q.ask("Q4 DECODE LAST", "ERROR Q4 no stats")
    hz = clock(q)
    checks = []
    for mode in MODES:
        for detail in ("decode-lite", "pages"):
            checks.append(check(q, mode, detail))
        if live:
            print("checked",mode,flush=True)
    rows = []
    a = MODES[:4]
    b = a[2:] + a[:2]
    for turn, order in enumerate((a,a,a[::-1],b,b[::-1])):
        for mode in order:
            s = check(q,mode,"decode")
            rows.append(dict(turn=turn, **s))
            if live:
                print(turn,mode,round(s["ticks"][4]*1000/hz,4),"ms",flush=True)
    require(q.status() == (0,1,1), "model unexpectedly loaded")
    return dict(hz=hz, checks=checks, rows=rows, before=before, after=q.memory(0))


def analyze(path, live=False):
    wire = path / "wire.log"
    if live:
        path.mkdir()
        with wire.open("x") as f, client(120, f) as q:
            data = collect(q, True)
    replay = Replay(wire)
    saved = collect(replay)
    replay.end()
    if live:
        require(data == saved, "probe replay")
    summary = {}
    for mode in MODES[:4]:
        runs = [r for r in saved["rows"] if r["turn"] and r["mode"] == mode]
        require(len(runs)==4, "repetitions")
        guards = {sum(r["entered"]) for r in runs}
        require(len(guards)==1, "inconsistent protection")
        summary[mode] = dict(ms=spread([r["ticks"][4]*1000/saved["hz"] for r in runs]),
                             guards=guards.pop())
    return dict(modes=summary,
                values=sum(r["count"] for r in saved["checks"]+saved["rows"]),
                hz=saved["hz"])


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("folder",type=Path)
    p.add_argument("--run",action="store_true")
    a = p.parse_args()
    print(json.dumps(analyze(a.folder,a.run),indent=2,sort_keys=True))
