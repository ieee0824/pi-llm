"""Validate the empty guest and compare Q8 pairs and groups on the NUC."""
import argparse
import json
from math import ceil
from pathlib import Path
import sys
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-q8"))
from micro import Replay, client, clock, hello, require, spread, stats

SHAPES = ((512, 2048), (2048, 512), (2048, 512), (2048, 12288), (2048, 12288))
LABELS = ("down_pair", "gate_pair", "gate_quad", "qkvz_pair", "qkvz_quad")
ORDERS = ("blocks-pq", "blocks-qp", "blocks-pq", "blocks-qp", "blocks-pq")


def accounting(bench):
    tests = [(width, n, 4) for width, n in SHAPES] if bench else [
        (width, 96, k) for width in (512, 2048, 4096) for k in (2, 4)] + [(2048, 96, 4)]
    values = jobs = tiles = guards = inputs = 0
    reps = 8 if bench else 1
    for width, rows, positions in tests:
        stride = width // 32 * 34
        capacity = (16 << 20) // stride // 32 * 32
        step = 2 if width == 4096 else positions
        limit = min(128, (128 << 10) // stride) // (8 * step)
        require(limit > 0, "unsafe group")
        inputs += positions
        for start in range(0, rows, capacity):
            n = min(rows - start, capacity)
            jobs += 1
            values += n * positions
            tiles += n // 32
            guards += ceil((n // 32) / limit) * (positions // step)
    return (values*reps, jobs*reps, [tiles*reps]*4,
            [(guards + inputs)*reps] + [guards*reps]*3)


def run_one(q, op):
    bench = op != "block4"
    cmd = f"Q4 TEST tvfast 4 {op}"
    result = q.ask(cmd)
    require(result.startswith(cmd + " "), result[:120])
    count, tail = result[len(cmd) + 1:].split(" ", 1)
    base, costs = tail.split(" shape=")
    shape, prep = costs.split(" prep=")
    shape, prep = json.loads(shape), int(prep)
    s = stats(base, 4)
    expected = accounting(bench)
    require((int(count), s["jobs"], s["work"], s["entered"]) == expected, "probe count")
    require(len(shape) == 5 and all(type(x) is int and x > 0 for x in shape[:4])
            and type(shape[4]) is int and (shape[4] > 0 if bench else shape[4] == 0)
            and s["ticks"] == [0, sum(shape), 0, 0, 0, 0, 0]
            and s["total"] >= sum(shape) > prep > 0, "probe intervals")
    q.state()
    return dict(order=op, count=int(count), ticks=shape, prep=prep)


def collect(q, live=False):
    before = hello(q, 0)
    q.ask("Q4 Q8", "Q4 Q8 1")
    q.ask("Q4 JOINT", "Q4 JOINT 1")
    q.ask("Q4 BLOCK4", "Q4 BLOCK4 1")
    hz = clock(q)
    check = run_one(q, "block4")
    rows = []
    for op in ORDERS:
        row = run_one(q, op)
        rows.append(row)
        if live:
            print(op, [round(v * 1000 / hz / 8, 4) for v in row["ticks"]],
                  file=sys.stderr, flush=True)
    require(q.status() == (0, 1, 1), "changed app state")
    after = q.memory(0)
    return dict(hz=hz, check=check, rows=rows, before=before, after=after,
                ms={name: spread(r["ticks"][i] * 1000 / hz / 8 for r in rows)
                    for i, name in enumerate(LABELS)})


def evaluate(path, live=False):
    wire = path / "wire.log"
    if live:
        path.mkdir()
        with wire.open("x") as file, client(120, file) as q:
            measured = collect(q, True)
    replay = Replay(wire)
    data = collect(replay)
    replay.end()
    summary = path / "summary.json"
    if live:
        require(measured == data, "changed probe transcript")
        with summary.open("x") as file:
            print(json.dumps(data, indent=2, allow_nan=False), file=file)
    require(json.loads(summary.read_text()) == data, "probe summary")
    return data


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("folder", type=Path)
    p.add_argument("--run", action="store_true")
    args = p.parse_args()
    print(json.dumps(evaluate(args.folder, args.run)["ms"], indent=2))
