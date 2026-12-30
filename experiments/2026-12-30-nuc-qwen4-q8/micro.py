"""Exercise the synthetic projections on the direct NUC or replay their wire log."""
import argparse
import json
import math
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from bochs_q8 import MODES
from analyze import Replay, spread
from probes import client, hello, clock, require, stats

SHAPES = ((256, 2048), (512, 2048), (2048, 12288), (4096, 2048), (8192, 256))


def accounting(large, vector):
    if not large:
        # Single 96-row probes, 2 and 4 positions on 2048/4096 columns
        # and 99 activation checks (including the error paths).
        return 1632, 9, 27, 20, 116 if vector else 0
    rows = jobs = guards = 0
    for cols, count in SHAPES:
        stride = cols // 32 * 34
        capacity = (16 << 20) // stride // 32 * 32
        limit = min(128, (128 << 10) // stride) // 8 * 8
        for start in range(0, count, capacity):
            n = min(capacity, count - start)
            jobs += 1
            rows += n
            guards += math.ceil(n / (4 * limit))
    return 8 * rows, 8 * jobs, rows // 4, 8 * guards, 40 if vector else 0


def probe(q, mode, large):
    name = "q8bench" if large else "q8"
    cmd = f"Q4 TEST {mode} 4 {name}"
    result = q.ask(cmd)
    require(result.startswith(cmd + " "), result[:130])
    count, body = result[len(cmd) + 1:].split(" ", 1)
    base, tail = body.split(" shape=")
    shape, prep = tail.split(" prep=")
    shape, prep = json.loads(shape), int(prep)
    s = stats(base, 4)
    expected, jobs, units, guards, extra = accounting(large, "v" in mode)
    require(int(count) == expected and s["jobs"] == jobs and s["work"] == [units] * 4,
            "unexpected projection count")
    require(s["entered"] == [guards + extra, guards, guards, guards],
            "unexpected guard count")
    require(len(shape) == 5 and all(type(v) is int and v > 0 for v in shape)
            and s["ticks"] == [0, sum(shape), 0, 0, 0, 0, 0]
            and prep > 0 and (not large or prep < sum(shape)), "Q8 interval mismatch")
    q.state()
    return dict(mode=mode, count=expected, shape=shape, prep=prep, **s)


def collect(q, live=False):
    before = hello(q, 0)
    q.ask("Q4 Q8", "Q4 Q8 1")
    q.ask("Q4 PHASE", "ERROR Q4 no stats")
    hz = clock(q)
    checks = [probe(q, mode, False) for mode in MODES]
    if live:
        print("validated", sum(r["count"] for r in checks), "projections", flush=True)
    rows = []
    for turn in range(7):
        n = max(turn - 1, 0)
        for mode in MODES[n:] + MODES[:n]:
            row = probe(q, mode, True)
            rows.append(dict(turn=turn, **row))
            if live:
                print(turn, mode, round(sum(row["shape"]) * 1e3 / hz / 8, 4), "ms", flush=True)
    require(q.status() == (0, 1, 1), "application changed")
    after = q.memory(0)
    return dict(hz=hz, checks=checks, rows=rows, before=before, after=after)


def summarize(data):
    modes = {}
    mul = 1e3 / data["hz"] / 8
    for mode in MODES:
        rows = [r for r in data["rows"] if r["mode"] == mode and r["turn"]]
        require(len(rows) == 6, "trial count")
        modes[mode] = dict(
            ms=spread(sum(r["shape"]) * mul for r in rows),
            prep_us=spread(r["prep"] * mul * 1e3 for r in rows),
            by_cols_ms={str(cols): spread(r["shape"][i] * mul for r in rows)
                        for i, (cols, _) in enumerate(SHAPES)})
    return modes


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("path", type=Path)
    p.add_argument("--run", action="store_true")
    a = p.parse_args()
    wire = a.path / "wire.log"
    if a.run:
        a.path.mkdir()
        with wire.open("x") as f, client(90, f) as q:
            data = collect(q, True)
    replay = Replay(wire)
    saved = collect(replay)
    replay.end()
    if a.run:
        require(saved == data, "inconsistent replay")
    print(json.dumps(summarize(saved), indent=2, sort_keys=True), flush=True)


if __name__ == "__main__":
    main()
