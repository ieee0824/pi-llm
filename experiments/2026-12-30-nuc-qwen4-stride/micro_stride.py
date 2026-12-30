"""End-to-end verification and paired timings on original-layout Q8 panels."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-30-nuc-qwen4-contiguous"))
import micro_line as m
from micro_line import Replay, client, clock, hello, require, spread
from line_study import terminal

NAMES = ("x", "q3-x", "q4-x", "qs-x", "qp-x")


def rounds():
    yield NAMES
    for start in (0, 2, 4):
        order = NAMES[start:] + NAMES[:start]
        yield order
        yield order[::-1]


def collect(q, live=False):
    hello(q, 0)
    for tag in ("Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER", "DECODE",
                "STREAM", "DENSE", "LINE", "STRIDE"):
        q.ask("Q4 "+tag, "Q4 "+tag+" 1")
    q.ask("Q4 LINE INFO", "Q4 LINE INFO 0")
    hz = clock(q)
    require(tuple(tag+"-x" for tag in terminal.STRIDE_PREFIXES) == NAMES[1:], "stride list")
    def run(name, large):
        return m.check(q, (name, "line"), large, lite_rows=64 if name == "x" else 192,
                       seeded=name=="qs-x")
    checks = [run(name, False) for name in NAMES]
    timed = []
    for turn, order in enumerate(rounds()):
        for name in order:
            r = run(name, True)
            timed.append(dict(turn=turn, name=name, **r))
            if live:
                print(turn, name, round(sum(r["shape"])*250/hz, 5), flush=True)
    require(q.status() == (0, 1, 1), "model must be empty")
    table = {}
    for name in NAMES:
        rows = [r for r in timed if r["turn"] and r["name"] == name]
        require(len(rows) == 6, "repetition count")
        # Each large shape is run four times per invocation.
        table[name] = dict(total_ms=spread([sum(r["shape"])*250/hz for r in rows]),
                           guards=sum(rows[0]["entered"]),
                           per_shape_ms={str(cols): spread([r["shape"][j]*250/hz for r in rows])
                                         for j,(cols,_) in enumerate(m.SHAPES)})
    return dict(hz=hz, rows=sum(r["rows"] for r in checks+timed), modes=table)


def analyze(path, live=False):
    log = path/"wire.log"
    if live:
        path.mkdir()
        with log.open("x") as f, client(180, f) as q:
            actual = collect(q, True)
    wire = Replay(log)
    data = collect(wire)
    wire.end()
    if live:
        require(actual == data, "stride replay")
    return data


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("folder", type=Path)
    p.add_argument("--run", action="store_true")
    a = p.parse_args()
    print(json.dumps(analyze(a.folder, a.run), indent=2, sort_keys=True))
