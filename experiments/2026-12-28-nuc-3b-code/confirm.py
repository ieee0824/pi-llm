"""Replay the two FK workloads with all three reference checks. Never time these as benchmarks."""
import argparse
import csv
import json
from pathlib import Path

import cross
from cross import a, gate, m, s
from integrated import checked


STAGES = ("history", "coding")
FEATURES = ("port", "draft", "attention", "swiglu")
COMMON = ("task", "inputs", "reuse", "n", "eos", "digest", "proposed", "hits",
          "w1", "w2", "w3", "w4", "groups", "key_visits", "glu_rows", "restored", "glu_restored")


def receipts(text, rows):
    """SHADOW stays on across requests. Validate one fresh count after each answer."""
    lines = m.lines(text)
    reports = [x for x in lines if x.startswith(("SHADOW ", "CHECKED "))]
    assert reports[0] == "SHADOW on" and reports[-1] == "SHADOW off"
    assert [x for x in lines if x.startswith(("NUC SHADOW ", "NUC CHECKED "))] == [
        "NUC " + message for message in reports]
    for row, message in zip(rows, reports[1:-1], strict=True):
        projected = row["n"] + row["proposed"] - row["hits"]
        body = row["inputs"] - row["reuse"] + projected - 1
        assert projected > 0 and body >= projected
        count = m.BODY * body + 151936 * projected
        assert message == f"CHECKED {count}", (row["task"], message, count)
        assert row["compared"] == body * 36 * 2048
        assert row["glu_compared"] == body * 36 * 11008
        row.update(body_positions=body, projected=projected, checked=count)


def compare(rows, expected):
    for row, ref in zip(rows, expected, strict=True):
        for k in COMMON:
            assert str(row[k]) == ref[k], (row["task"], k, row[k], ref[k])
        assert row["port"] == ref["port"] and row["draft"] == ref["draft"]
        for k in ("attention", "swiglu"):
            assert ref[k] != "ref" and row[k] == checked(ref[k])


def run(cap, stage):
    (port, attn, glu), draft = cross.locks()
    qs, limit, refs = cross.prompts(stage)
    source = cross.HERE / "board" / stage / "answers.csv"
    with source.open() as stream:
        expected = [r for r in csv.DictReader(stream) if r["trial"] == "1"
                    and tuple(r[k] for k in FEATURES) == (port, draft, attn, glu)]
    assert [int(r["task"]) for r in expected] == [q for q, _, _ in qs]
    assert [int(r["inputs"]) for r in expected] == [len(ids) for _, _, ids in qs]
    attn, glu = checked(attn), checked(glu)
    opts = ["--kernel", s.K4, "--port", port, "--draft", draft, "--attention", attn,
            "--swiglu", glu, "--reuse", "--timing", "--length", str(limit), "--code"]
    commands = ["/status", "/vstate", "/shadow on"]
    for _, question, _ in qs:
        commands.extend(["/ask " + json.dumps(question, ensure_ascii=False),
                         "/stats", "/avx", "/pool", "/ports", "/attnstats", "/glustats",
                         "/shadowstats"])
    commands.extend(["/shadow off", "/vstate"])
    text = cap.query(stage, opts, commands)
    # The original single-answer checker cannot consume several CHECKED lines.
    # Read the conversation once and validate all receipts separately below.
    rows = s.parse(text, qs, limit, refs, 1, port, draft, False)
    a.receipts(text, attn, rows, limit)
    gate.receipts(text, glu, rows)
    receipts(text, rows)
    compare(rows, expected)
    counts = ("checked", "compared", "glu_compared")
    keys = FEATURES + COMMON + ("entered", "body_positions", "projected") + counts
    cap.table(stage, ({k: r[k] for k in keys} for r in rows))
    print(stage, "requests", len(rows), "FP32", *(sum(r[k] for r in rows) for k in counts),
          flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--live", action="store_true")
    parser.add_argument("--until", choices=STAGES, default=STAGES[-1])
    parser.add_argument("--root", type=Path)
    parser.add_argument("--client", type=Path)
    args = parser.parse_args()
    capture = cross.capture(args, "confirm")
    capture.setup()
    for name in STAGES:
        run(capture, name)
        if name == args.until:
            break
