"""Compare identical instructions placed before or after the task."""
import argparse
import hashlib
import json
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-27-nuc-coder-balance"))
from board import fresh, read_trials, summary, PREFIXES
import holdout

INSTRUCTION = ("Implement the requested Python 3 function. All arguments and the return value are integers. "
               "Use only arithmetic, comparisons, boolean logic, conditionals, local assignments, min, max, abs and int. "
               "Return exactly one function with the given signature. Do not import modules or use loops.")
DATASETS = {"dev": fresh, "check": holdout}
PLAN = ["dev-end-1", "dev-front-1", "check-end-1", "check-front-1", "check-front-2", "check-end-2"]


def inputs(phase, position, cli=False):
    for sig, task in DATASETS[phase].TASKS:
        q = f"{sig}\n{task}"
        if position == "end":
            q += "\n" + INSTRUCTION
        elif not cli:
            q = INSTRUCTION + "\n" + q
        yield q if cli else PREFIXES["B"] + q


def commands(name):
    phase, where, run = name.split("-")
    prompts = list(inputs(phase, where, cli=True))
    for prompt in prompts[::1 if run == "1" else -1]:
        yield "/ask " + json.dumps(prompt, ensure_ascii=False)
        yield "/stats"
        yield "/avx"
    yield "/detach"


def read(path, name):
    phase, where, run = name.split("-")
    offset = 16 * int(phase == "check") + 8 * int(where == "front")
    arr = json.loads((HERE / "input.ids.json").read_text())
    assert len(arr) == 32
    order = list(range(1, 9))[::1 if run == "1" else -1]
    return list(read_trials(path / (name+".log"), "large", DATASETS[phase],
                            arr[offset:offset+8], order))


def audit(path, names):
    data = {}
    for name in names:
        rows = data[name] = read(path, name)
        summary(name, rows)
        warm = [r.first for r in rows[1:]]
        print(name, f"first_question={rows[0].first:.5f} warm_median={median(warm):.5f}",
              f"warm_range={min(warm):.5f}..{max(warm):.5f}")
    for phase, run in (("dev", "1"), ("check", "1"), ("check", "2")):
        pair = [f"{phase}-{pos}-{run}" for pos in ("end", "front")]
        if not set(pair).issubset(data):
            continue
        left, right = (data[k] for k in pair)
        a, b = [median(r.first for r in rr[1:]) for rr in (left, right)]
        x, y = [sum(r.total for r in rr) for rr in (left, right)]
        p, q = [{r.task for r in rr if r.verdict == "pass"} for rr in (left, right)]
        print(phase, run, f"first_reduction={100*(1-b/a):.2f}% total_reduction={100*(1-y/x):.2f}%",
              "gained", sorted(q-p), "lost", sorted(p-q))
    if len(names) == len(PLAN):
        for pos in ("end", "front"):
            a, b = (data[f"check-{pos}-{i}"] for i in (1, 2))
            print(pos, "different_logits_between_runs", [x.task for x,y in zip(a, reversed(b)) if x.output != y.output])
        print("questions", sum(map(len, data.values())),
              "jobs", sum(r.jobs for rows in data.values() for r in rows))


if __name__ == "__main__":
    assert __debug__
    assert hashlib.sha256((HERE / "holdout.py").read_bytes()).hexdigest() == "89ef5e32d13e12c2ff7158dc1320b7788c670256d6bf722f49dd824e9fbc2f7b"
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["instruction", "prompts", "commands", "plan", "audit", "check"])
    parser.add_argument("--name", choices=PLAN)
    parser.add_argument("--path", type=Path, default=HERE)
    a = parser.parse_args()
    if a.action == "plan":
        print(*PLAN, sep="\n")
    if a.action == "instruction":
        print(INSTRUCTION)
    if a.action == "prompts":
        print(json.dumps([q for s in DATASETS for p in ("end", "front") for q in inputs(s, p)], ensure_ascii=False))
    if a.action == "commands":
        assert a.name
        print(*commands(a.name), sep="\n")
    if a.action == "audit":
        audit(a.path, [a.name] if a.name else PLAN)
    if a.action == "check":
        print("cases", holdout.check())
        for s in DATASETS:
            for x, y in zip(inputs(s, "end"), inputs(s, "front"), strict=True):
                assert x.removeprefix(PREFIXES["B"]).removesuffix("\n"+INSTRUCTION) == y.removeprefix(PREFIXES["B"]+INSTRUCTION+"\n")
