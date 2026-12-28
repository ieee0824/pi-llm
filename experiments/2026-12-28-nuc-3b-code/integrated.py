"""Simultaneous per-layer verification of the locked configuration, outside timings."""
import argparse
import csv
import json
from pathlib import Path

import cross
from cross import a, gate, s


def checked(method):
    return "ref" if method == "ref" else "check-" + method


def compare(work, ref):
    assert work["reuse"] == 0
    for k in ("n", "inputs", "proposed", "hits", "digest", "eos", "w1", "w2", "w3", "w4"):
        assert str(work[k]) == ref[k], (k, work[k], ref[k])
    assert min(work[f"w{i}"] for i in range(1, 5)) > 0
    assert work["checked"] > 0
    assert work["compared"] > 0 or work["attention"] == "ref"
    assert work["glu_compared"] > 0 or work["swiglu"] == "ref"


def run(cap):
    (port, attn, glu), draft = cross.locks()
    attn, glu = checked(attn), checked(glu)
    qs, limit, refs = s.prompts("policy")
    opts = ["--kernel", s.K4, "--port", port, "--draft", draft, "--attention", attn,
            "--swiglu", glu, "--reuse", "--timing", "--length", str(limit), "--code"]
    with (s.HERE / "board/policy/answers.csv").open() as stream:
        expected = {int(r["task"]): r for r in csv.DictReader(stream)
                    if (r["port"], r["draft"], r["trial"]) == (port, draft, "1")}
    summary = []
    for task in (1, 8):
        q, = [item for item in qs if item[0] == task]
        commands = ["/status", "/vstate", "/shadow on",
                    "/ask " + json.dumps(q[1], ensure_ascii=False),
                    "/stats", "/avx", "/pool", "/ports", "/attnstats", "/glustats",
                    "/shadowstats", "/shadow off", "/vstate"]
        text = cap.query(f"verify-{task}", opts, commands)
        assert task in refs
        rows = s.parse(text, [q], limit, refs, 1, port, draft, True)
        a.receipts(text, attn, rows, limit)
        gate.receipts(text, glu, rows)
        row, = rows
        compare(row, expected[task])
        assert row["eos"] == (task == 1)
        fields = ("task", "port", "draft", "attention", "swiglu", "inputs", "reuse",
                  "n", "eos", "digest", "proposed", "hits", "w1", "w2", "w3", "w4",
                  "entered", "restored", "glu_restored", "checked", "compared", "glu_compared")
        summary.append({k: row[k] for k in fields})
        print(task, row["n"], row["checked"], row["compared"], row["glu_compared"], flush=True)
    cap.table("elements", summary)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--live", action="store_true")
    parser.add_argument("--root", type=Path)
    parser.add_argument("--client", type=Path, help="use a new build in a separate live run")
    args = parser.parse_args()
    cap = cross.capture(args, "integrated")
    cap.setup()
    run(cap)
