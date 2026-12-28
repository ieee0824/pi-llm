"""Recompute hardware tables offline. No firmware, model files or sockets needed."""
import argparse
import csv
from contextlib import redirect_stderr, redirect_stdout
from io import StringIO
from pathlib import Path

import ap_pilot
import compare
import micro_pairs
import ports_board as b


def verify(path, write, *data):
    stream = StringIO()
    write(*data, stream)
    assert path.read_bytes() == stream.getvalue().encode(), f"{path.name}: stale table"


def matrix(rows, out):
    csv.writer(out, lineterminator="\n").writerows(rows)


def pilot(root):
    assert "> ERROR micro vector" in (root/"bsp-refusal.log").read_text().splitlines()
    info = (root/"inspect.log").read_text().splitlines()
    assert "> ERROR pool vector" in info and "> ERROR micro vector" in info
    initial = (root/"all-ports.log").read_text()
    cases = [(p, "hot", "all") for p in b.PORTS]
    assert len(list(b.contention.parse(initial, False, cases=cases))) == len(cases)
    smt, single = ap_pilot.exercise(root, False)
    verify(root/"single.csv", matrix, single)
    verify(root/"smt.csv", matrix, smt)
    data = ap_pilot.development(root, False)
    verify(root/"dev.csv", b.report, data)
    verify(root/"summary.csv", compare.save, compare.aggregate(data))
    verify(root/"pairs.csv", compare.save, compare.pairs(data, False))
    return data


def board(root, history):
    dev, hold = b.run(root)
    verify(root/"quality.csv", compare.save, b.grades(hold))
    tables = [(root, [("dev",dev), ("confirm",hold)])]
    if history:
        tables.append((root/"history", [("history", b.history(root))]))
    for folder, stages in tables:
        for key, data in stages:
            verify(folder/(key+".csv"), b.report, data)
        for name in ("summary", "pairs", "tasks", "diagnostics"):
            verify(folder/(name+".csv"), compare.save, compare.generate(stages, name, root))
    micro = (root/"micro.log").read_text()
    verify(root/"micro.csv", matrix, b.micro.table(micro, False))
    verify(root/"micro_pairs.csv", compare.save, micro_pairs.rows(micro))
    if (root/"smt.log").exists():
        verify(root/"smt.csv", matrix, b.contention.table((root/"smt.log").read_text(), False))
    return [r for _, stages in tables for _, runs in stages for r in runs]


def summarize(data):
    return dict(answers=len(data), predictions=sum(r["n"] for r in data),
                eos=sum(r["eos"] for r in data), restores=sum(r["entered"] for r in data),
                jobs=sum(r["jobs"] for r in data), bsp_rows=sum(r["lanes"][-1] for r in data))


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", type=Path)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--pilot", action="store_true", help="AP-only exploration")
    mode.add_argument("--history", action="store_true", help="also replay the original 12 tasks")
    args = parser.parse_args()
    with redirect_stdout(StringIO()), redirect_stderr(StringIO()):
        data = pilot(args.folder) if args.pilot else board(args.folder, args.history)
    print("verified", args.folder.name, summarize(data))
