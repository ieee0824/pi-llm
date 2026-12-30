"""Report checked dot products and matched streaming reads. No model needed."""
import argparse
import json
import math
from pathlib import Path
import sys
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-30-nuc-qwen4-decode10"))
from micro_decode import Replay, client, clock, hello, require, spread, stats

SHAPES = ((256,8192), (512,2048), (2048,32768), (4096,2048), (8192,256))
PLANS = ("x", "co-x")
CASES = tuple((s, op) for op in ("line", "walk") for s in PLANS)


def accounting(stem, op, large, *, lite_rows=64, seeded=False):
    rows = jobs = guards = 0
    unit = 16 if stem == "co-x" else 8
    rep = 4 if large else 1
    for cols, full in SHAPES:
        stride = cols // 32 * 34
        capacity = (16 << 20) // stride // 32 * 32
        limit = min(512, (512 << 10)//stride)//unit*unit
        count = full if large else lite_rows
        for i in range(0, count, capacity):
            n = min(count-i, capacity)
            require(n % 64 == 0 and limit > 0, "split pair")
            rows += n
            jobs += 1
            guards += math.ceil(n/(4*limit))
    extra = len(SHAPES) * (1 + int(seeded)) if op == "line" else 0
    return rep*rows, rep*jobs, rep*rows//32, rep*guards, rep*extra


def check(q, config, large, *, lite_rows=64, seeded=False):
    stem, op = config
    mode = stem + "-tvfast"
    task = op if large else op + "-lite"
    cmd = f"Q4 TEST {mode} 4 {task}"
    line = q.ask(cmd)
    require(line.startswith(cmd + " "), line[:140])
    count, body = line[len(cmd)+1:].split(" ", 1)
    base, tail = body.split(" shape=")
    shape, prep = tail.split(" prep=")
    shape, prep = json.loads(shape), int(prep)
    s = stats(base, 4)
    n, jobs, units, guards, extra = accounting(stem, op, large, lite_rows=lite_rows, seeded=seeded)
    require(int(count) == n and s["jobs"] == jobs and s["work"] == [units]*4,
            "matrix coverage")
    require(s["entered"] == [guards+extra, guards, guards, guards], "guard counts")
    require(len(shape) == 5 and all(type(v) is int and v > 0 for v in shape)
            and s["ticks"] == [0, sum(shape), 0, 0, 0, 0, 0]
            and ((0 < prep < sum(shape)) if op == "line" else (prep == 0)),
            "unexpected timing")
    q.state()
    return dict(series=stem+"/"+op, rows=n, shape=shape, prep=prep, **s)


def gdn(q, flag):
    mode = "nt-x-tvfast" if flag else "x-tvfast"
    cmd = f"Q4 TEST {mode} 4 0"
    line = q.ask(cmd)
    require(line.startswith(cmd + " "), line[:120])
    ticks, raw = line[len(cmd)+1:].split(" ", 1)
    s = stats(raw, 4)
    require(int(ticks) > 0 and s["jobs"] == 1 and s["work"] == s["entered"] == [8]*4
            and not s["total"] and not any(s["ticks"]), "GDN recurrence")
    q.state()
    return int(ticks)


def collect(q, live=False):
    hello(q, 0)
    for cap in ("Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER", "DECODE", "STREAM", "DENSE", "LINE"):
        q.ask("Q4 "+cap, "Q4 "+cap+" 1")
    q.ask("Q4 LINE INFO", "Q4 LINE INFO 0")
    hz = clock(q)
    checks = [check(q, cfg, False) for cfg in CASES]
    samples = []
    rot = CASES[2:] + CASES[:2]
    for turn, order in enumerate((CASES, CASES, CASES[::-1], rot, rot[::-1])):
        for cfg in order:
            r = check(q, cfg, True)
            samples.append(dict(turn=turn, **r))
            if live:
                print(turn, *cfg, round(sum(r["shape"])*250/hz, 4), flush=True)
    g = {"x": [], "nt-x": []}
    for turn, order in enumerate(("AB","AB","BA","BA","AB")):
        for cfg in order:
            value = gdn(q, cfg == "B")
            if turn:
                g["x" if cfg == "A" else "nt-x"].append(value*1e6/hz)
    require(q.status() == (0,1,1), "model not empty")
    table = {}
    for stem, op in CASES:
        k = stem + "/" + op
        rows = [r for r in samples if r["turn"] and r["series"] == k]
        require(len(rows) == 4, "sample count")
        table[k] = dict(total_ms=spread([sum(r["shape"])*250/hz for r in rows]),
                        coverage=rows[0]["rows"], guards=sum(rows[0]["entered"]),
                        by_shape_ms={str(n): spread([r["shape"][i]*250/hz for r in rows])
                                     for i, (n, _) in enumerate(SHAPES)})
    return dict(hz=hz, modes=table, gdn_us={k:spread(v) for k,v in g.items()},
                read_bytes=sum(c//32*34*h for c, h in SHAPES),
                rows=sum(row["rows"] for row in checks+samples))


def analyze(path, live=False):
    wire = path / "wire.log"
    if live:
        path.mkdir()
        with wire.open("x") as f, client(180, f) as q:
            real = collect(q, True)
    replay = Replay(wire)
    data = collect(replay)
    replay.end()
    if live:
        require(real == data, "synthetic replay")
    return data


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("folder", type=Path)
    p.add_argument("--run", action="store_true")
    a = p.parse_args()
    print(json.dumps(analyze(a.folder, a.run), indent=2, sort_keys=True))
