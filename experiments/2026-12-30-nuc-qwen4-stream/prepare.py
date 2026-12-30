"""Time each on-demand RAM view separately, preserving the original model."""
import argparse
import json
import math
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-decode10"))
import decode_study as d
from decode_study import q8, terminal, require

R, E, D = terminal.ROUTER_BYTES, terminal.EXPERT_BYTES, terminal.DENSE_BYTES
PACK = [
    ("PACK", q8.PANEL),
    ("STREAM ROUTERS", f"{R} 0"),
    ("STREAM EXPERTS", f"{R} {E}"),
    ("DENSE PACK", str(D)),
]


def capabilities(q):
    d.setup(q)
    for cap in ("STREAM", "DENSE"):
        q.ask("Q4 " + cap, "Q4 " + cap + " 1")


def ready(q):
    capabilities(q)
    q.ask("Q4 STREAM INFO", f"Q4 STREAM INFO {R} {E}")
    q.ask("Q4 DENSE INFO", f"Q4 DENSE INFO {D}")


def collect(q, seconds, live=False):
    mem = [q8.hello(q, q8.COUNT)]
    q.ask("Q4 Q8", "Q4 Q8 1")
    capabilities(q)
    q.ask("Q4 PACKED", "Q4 PACKED 0 0")
    q.ask("Q4 STREAM INFO", "Q4 STREAM INFO 0 0")
    q.ask("Q4 DENSE INFO", "Q4 DENSE INFO 0")
    q.ask("Q4 STREAM EXPERTS", "ERROR Q4 pack required")
    q.ask("Q4 DENSE PACK", "ERROR Q4 pack required")
    for task, value in PACK:
        cmd = "Q4 " + task
        start = time.perf_counter()
        q.ask(cmd, f"{cmd} {value}")
        if live:
            seconds[task] = time.perf_counter() - start
            print(task, round(seconds[task], 4), flush=True)
        q.state()
        mem.append(q.memory(q8.COUNT))
        require(mem[-1]["runtime"], "lost runtime")
        if task == "PACK":
            q.ask("Q4 MODE d16-tvfast 4 0", "ERROR Q4 stream required")
            q.ask("Q4 MODE fc-x-tvfast 4 0", "ERROR Q4 dense required")
        if task == "STREAM ROUTERS":
            q.ask("Q4 MODE du16-tvfast 4 0", "ERROR Q4 stream required")
    for task, value in PACK:
        if task.startswith("STREAM "):
            value = f"{R} {E}"
        q.ask("Q4 " + task, f"Q4 {task} {value}")
    q.state()
    q.ask("Q4 PACKED", "Q4 PACKED " + q8.PANEL)
    ready(q)
    end = q.memory(q8.COUNT)
    require(end["free_bytes"] >= mem[-1]["free_bytes"] - (1 << 20), "unexpected second allocation")
    require(q.status() == (q8.COUNT, 1, 1), "model lost")
    require(set(seconds) == {p[0] for p in PACK} and all(math.isfinite(v) and v > 0
            for v in seconds.values()), "packing intervals")
    return dict(seconds=seconds, memory=mem, after_repeat=end)


def run(root, live=False):
    path = root / "prepare"
    wire = path / "wire.log"
    if live:
        path.mkdir()
        with wire.open("x") as f, q8.client(300, f) as q:
            actual = collect(q, {}, True)
        seconds = actual["seconds"]
    else:
        seconds = json.loads((path/"summary.json").read_text())["seconds"]
    stream = q8.Replay(wire)
    data = collect(stream, seconds)
    stream.end()
    if live:
        require(actual == data, "packing reply mismatch")
    q8.verify_summary(path, data, live)
    return data


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("root", type=Path)
    p.add_argument("--run", action="store_true")
    a = p.parse_args()
    print(json.dumps(run(a.root, a.run), indent=2))
