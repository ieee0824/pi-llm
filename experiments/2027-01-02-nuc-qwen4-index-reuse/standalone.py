"""Isolate early key construction on one EFI, without session checkpoints."""
import argparse
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from bench_index import client, digest, fixtures, ready, require, save, terminal, warm
from probe import METHOD, PLAN, STATE, bench, trace


def measure(cases, out):
    out.mkdir(mode=0o700, parents=True)
    rows = []
    reference = None
    with client(timeout=30) as q:
        ready(q)
        require(q.indexed_sessions() and terminal.input_plan(q) == (16, 127), "unexpected firmware")
        require(not q.guide_state() and terminal.header_state(q) == (1, 0, 0, 0),
                "run immediately after guide cleanup")
        hz = trace.clock(q)
        try:
            for fixed, sequence in [(False, "CBBCBCCB"), (True, "CCB")]:
                terminal.header_state(q, "ON" if fixed else "OFF")
                for i, name in enumerate(sequence):
                    spec = (name, PLAN, 4, False, i)
                    r, scores = bench.measure(q, spec, cases[name], hz, prefill=METHOD)
                    prefix = terminal.header_state(q)
                    skip = 16 if fixed and i == 1 else 0
                    require(prefix[:3] == (int(fixed), int(fixed), skip), "fixed prefix")
                    q.ask("Q4 SESSION LAST", "ERROR Q4 session")
                    qsa = trace.counters(q, "Q4 QSA LAST", 4)
                    require(r["eog"] and len(r["tokens"]) == 3 and not any(qsa), "selection or early stop")
                    if reference is None:
                        reference = scores, r["tokens"]
                    require(reference == (scores, r["tokens"]), "changed score bytes or predictions")
                    row = dict(step=name, limit=r["limit"], inputs=len(r["input"]), input_hash=digest(r["input"]),
                               top2_hash=digest(r["tokens"]), first=r["sha256"], first_s=r["first_s"],
                               fixed=fixed, skipped=skip, hz=hz, qsa=qsa,
                               phase=trace.counters(q, "Q4 PHASE", 6), stats=r["stats"])
                    print(name, fixed, skip, "%.4fs" % row["first_s"], flush=True)
                    rows.append(row)
                    save(out / "run.partial", rows)
        finally:
            terminal.header_state(q, "CLEAR")
            terminal.header_state(q, "ON")
            q.state(STATE)
        warm(q, cases)
        q.ask("Q4 SESSION LAST", "ERROR Q4 session")
        q.state(STATE)
    (out / "run.partial").replace(out / "run.json")
    print("INDEX_STANDALONE_OK", len(rows))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("guide", type=Path)
    parser.add_argument("--out", type=Path)
    args = parser.parse_args()
    prompts = fixtures(args.guide)
    require(prompts["B"][0] == prompts["C"][0] and len(prompts["B"][0]) == 1029, "input")
    if args.out:
        measure(prompts, args.out)
