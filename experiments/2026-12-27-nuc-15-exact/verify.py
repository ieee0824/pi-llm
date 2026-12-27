"""Replay the archived evidence without hardware, model weights or network access."""
from contextlib import redirect_stdout
from io import StringIO
import json

from audit import A, HERE, LEGACY, check, parse, records
from report import compare, summarize

WINNER = "pi-block-guide-avx2-mp"
DRAFT = "1:65"


def raw(path, reverse):
    # Independently compare the strings, even though audit.parse already
    # compares a digest of exactly these records when checking timings.
    groups = []
    for s in records(path):
        if s.startswith("INPUT "):
            groups.append([s])
        elif s.startswith(("TOKEN ", "DONE ")):
            groups[-1].append(s)
    return groups[::-1] if reverse else groups


def replay(label, fn, *args):
    with redirect_stdout(StringIO()) as buf:
        fn(*args)
    assert buf.getvalue() == (HERE / f"{label}-results.txt").read_text(), label
    print(label, "matches recorded report")


def main():
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    paths = sorted((HERE / "dev").glob("*.json"))
    assert len(paths) == 28
    reference = list(parse(HERE / "old.log", "dev", A, "", False))
    dev = []
    for path in paths:
        rows = json.loads(path.read_text())["rows"]
        check(reference, rows)
        if path.stem == "old":
            assert reference == rows
        else:
            dev.extend(rows)
    replay("development", summarize, paths)
    print("development", len(dev), "requests", sum(r["n"] for r in dev), "predictions")
    matched = calls = 0
    for stage in ("confirm", "legacy", "general"):
        directory = HERE / stage
        replay(stage, compare, directory, WINNER, DRAFT, stage)
        forward = raw(directory / "A1.log", False)
        for name in ("A1", "W1", "W2", "A2"):
            log = directory / f"{name}.log"
            reverse = name.endswith("2")
            assert forward == raw(log, reverse), log
            if stage == "legacy":
                old = LEGACY / f"large-fresh-B-{name[-1]}.log"
                assert forward == raw(old, reverse), old
            candidate = name.startswith("W")
            rows = list(parse(log, stage, WINNER if candidate else A,
                              DRAFT if candidate else "", reverse))
            if candidate:
                matched += sum(r["n"] for r in rows)
            calls += sum(r["calls"] for r in rows)
    print("matched predictions across the three paired comparisons", matched)
    print("dispatches for both sides", calls, "restored AP executions", 3 * calls)
    print("including development (excludes old EFI and boot)", calls + sum(r["calls"] for r in dev))


if __name__ == "__main__":
    main()
