"""Prepare and audit code generation requests using the frozen task definitions."""
import argparse
import hashlib
import json
from pathlib import Path
import statistics
import sys
from collections import Counter

HERE = Path(__file__).resolve().parent
PREV = HERE.parent / "2026-12-27-nuc-model-selection"
sys.path.insert(0, str(PREV))
from check_functions import verify, self_test, functions, embedded

PREFIXES = {"plain": "", **json.loads((HERE / "prefixes.json").read_text())}


def datasets(phase):
    if phase == "dev":
        return (functions, embedded)
    import confirmation
    return (confirmation,)


def requests(phase, modes):
    for mode in modes:
        for ds in datasets(phase):
            for i, q in enumerate(ds.questions(), 1):
                yield mode, ds, i, PREFIXES[mode] + q


def baseline():
    for prefix in ("func", "emb"):
        for s in (PREV / f"{prefix}-qwen-1.5b.jsonl").read_text().splitlines():
            yield json.loads(s)


def common(left, right):
    return next((i for i, (a, b) in enumerate(zip(left, right)) if a != b), min(len(left), len(right)))


def report(phase, modes, data):
    if phase == "dev":
        assert modes == ["A", "B"]
        modes = ["plain"] + modes
        data = list(baseline()) + data
    items = list(requests(phase, modes))
    assert len(items) == len(data)
    results = {}
    for (mode, ds, i, prompt), row in zip(items, data):
        assert prompt == row["Prompt"]
        ids = row["InputIDs"]
        assert ids and len(ids) + 128 <= 4096
        n = len(row["Tokens"])
        assert 0 < n <= 128 and (row["EOS"] or n == 128)
        assert all((t["ID"] in (151643, 151645)) == (j == n and row["EOS"])
                   for j, t in enumerate(row["Tokens"], 1))
        verdict, why = verify(i, row["Text"], row["EOS"], ds)
        print(mode, ds.__name__, i, len(ids), n, verdict, why)
        results.setdefault(mode, []).append((ds.__name__, i, ids, n, verdict))
    winners = {}
    for mode, rows in results.items():
        passed = [k for k, row in enumerate(rows, 1) if row[-1] == "pass"]
        winners[mode] = set(passed)
        ins = [len(r[2]) for r in rows]
        out = [r[3] for r in rows]
        shared = [common(a[2], b[2]) for a, b in zip(rows, rows[1:])]
        print(mode, "pass", len(passed), "of", len(rows),
              "ja", sum(i%2 for i in passed), "en", sum(1-i%2 for i in passed),
              "per_set", dict(Counter(r[0] for r in rows if r[-1] == "pass")),
              "outcomes", dict(Counter(r[-1] for r in rows)))
        print(mode, "inputs", sum(ins), "predictions", sum(out), "median", statistics.median(out),
              "range", min(out), max(out), "adjacent_common_min", min(shared),
              "adjacent_common_sum", sum(shared))
        print(mode, "pass", passed, "gain", sorted(winners[mode]-winners["plain"]),
              "loss", sorted(winners["plain"]-winners[mode]))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("phase", choices=("dev", "confirm"))
    parser.add_argument("modes", nargs="+", choices=PREFIXES)
    parser.add_argument("--audit", type=Path)
    a = parser.parse_args()
    assert __debug__
    assert hashlib.sha256((PREV / "functions.py").read_bytes()).hexdigest() == "eca1a218fb5a1a1791dd69f7ec6acaec0f3f81432cdaab83e4b999c5fdab4345"
    assert hashlib.sha256((PREV / "embedded.py").read_bytes()).hexdigest() == "9f5ef9c66f2b7979d1057f6bf4e723a0849f384513d592519f27bdc429a1b928"
    if a.audit:
        self_test()
        report(a.phase, a.modes, [json.loads(s) for s in a.audit.read_text().splitlines()])
    else:
        print(json.dumps([r[-1] for r in requests(a.phase, a.modes)], indent=2, ensure_ascii=False))
