"""Prepare or verify P1–P3 runs on a NUC booted with the new EFI.

The CLI must already have QW41 active. This script never starts a listener,
changes a disk or sends commands directly to a device.
"""
from pathlib import Path
import json
from statistics import median
import sys
from compare import read, matched

KERNELS = ("fast", "pi", "pi-mp", "pi-twin")


def trials():
    prompts = json.loads(Path(__file__).with_name("holdout.json").read_text())
    assert len(prompts) == 3
    for repeat in range(3):
        for i, prompt in enumerate(prompts):
            j = (i + repeat) % len(KERNELS)
            for kernel in KERNELS[j:] + KERNELS[:j]:
                yield repeat * 3 + i, "QW41", kernel, prompt


def commands():
    for _, _, kernel, question in trials():
        yield "/kernel " + kernel
        yield "/status"
        yield "/ask " + json.dumps(question, ensure_ascii=False)
        yield "/stats"
    yield "/kernel tile"
    yield "/detach"


def report(path):
    rows = list(read(path, trials()))
    stats = []
    selections = []
    for line in path.read_text().splitlines():
        body = line.split(" ", 1)[1].removeprefix("> ")
        if body.startswith("STATS "):
            stats.append(tuple(map(int, body.split()[1:])))
        elif body.startswith("NUC kernel "):
            _, _, name, _, seconds, _ = body.split()
            selections.append((name, float(seconds)))
    assert len(rows) == len(stats) == 36
    assert [name for name, _ in selections] == [key[2] for key, *_ in rows] + ["tile"]
    first_pi = next(s for name, s in selections if name == "pi")
    warm = [s for name, s in selections if name == "pi"][1:]
    print(f"first_pi_selection_s={first_pi:.6f} warm_pi_selection_median_s={median(warm):.6f}")
    per_query = {}
    for ((run, _, kernel), inputs, tokens, first, span, _), counters in zip(rows, stats):
        proposed, accepted, dispatches, fallbacks = counters
        if fallbacks or (dispatches > 0) != (kernel == "pi-mp"):
            raise ValueError(f"unexpected dispatch counters, run {run} {kernel}: {counters}")
        assert 0 <= accepted <= proposed
        assert kernel == "pi-twin" or proposed == 0
        assert len(tokens) > 1
        key = run % 3, kernel
        if key not in per_query:
            per_query[key] = inputs, tokens, [], []
        ids, ref, speeds, firsts = per_query[key]
        if ids != inputs or ref != tokens:
            raise ValueError(f"non-repeatable output for {key} at run {run}")
        speeds.append((len(tokens)-1) / span)
        firsts.append(first)
        print(run // 3 + 1, run % 3 + 1, kernel, len(tokens), first, speeds[-1], *counters)
    proposed = sum(row[0] for row in stats)
    accepted = sum(row[1] for row in stats)
    print(f"pi-twin accepted={accepted}/{proposed}")
    for name in KERNELS[1:]:
        baseline = "fast" if name == "pi" else "pi"
        ratios, latency_ratios = [], []
        for q in range(3):
            a, b = per_query[q, baseline], per_query[q, name]
            assert a[0] == b[0]
            same, exact, prefix = matched(a[1], b[1])
            width = max(len(a[1]), len(b[1]))
            ratios.append(median(b[2]) / median(a[2]))
            latency_ratios.append(median(a[3]) / median(b[3]))
            print(q+1, name, f"id={same}/{width} bits={exact}/{width} prefix={prefix}",
                  f"first={median(b[3]):.5f} speed={median(b[2]):.5f} range={min(b[2]):.5f}..{max(b[2]):.5f}")
            if name != "pi" and exact != width:
                raise ValueError(f"result changed for {name}, question {q+1}")
        print(name, "vs", baseline, f"median_ratio={median(ratios):.5f}",
              f"median_first_ratio={median(latency_ratios):.5f}")


if __name__ == "__main__":
    if len(sys.argv) == 2 and sys.argv[1] == "--commands":
        print(*commands(), sep="\n")
    elif len(sys.argv) == 2:
        report(Path(sys.argv[1]))
    else:
        raise SystemExit("usage: board.py --commands | board.py TIMESTAMPED_TRACE")
