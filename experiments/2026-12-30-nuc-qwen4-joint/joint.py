"""Shared quantization vs a single four-thread job for multiple Q8 matrices."""
import argparse
import json
from pathlib import Path
import re
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
Q8 = HERE.parent / "2026-12-30-nuc-qwen4-q8"
sys.path.insert(0, str(Q8))
from q8study import (HELD as PRIOR_HELD, KERNELS, METHODS, STAGES, Trial, execute, require,
                     stage_run, verify_summary, VOCAB)
from score import compare, describe, group, tag

HELD = {
    "cities": ("京都、札幌、名古屋を北から南の順に並べてください。都市名を読点で区切って答えてください。",
        "e687cf78436b498475fc84ca99b0b9a381c8cb538a71829c9c4c15774fa98dd9"),
    "tail_item": ("Write only a Python function last_or_zero(xs) returning the last item of a list or 0 when the list is empty.",
        "c457ba6b185787dd6dc5ffd9183f3abb1874a2cd7685231bb56f10ee8f69aa84"),
}


def baseline(root):
    chosen = {}
    for stage in STAGES:
        chosen[stage] = stage_run(stage, chosen, root)
        if stage == "confirm" and not chosen[stage]["recheck"]:
            break
    mode, method = chosen[stage]["selected"]
    require(mode in KERNELS and method in METHODS, "invalid control")
    return mode, method


def arms(control):
    mode, method = control
    return [(p + mode, method) for p in ("", "r-", "j-")]


def plan(configs, cases):
    if not cases:
        for conf in configs:
            yield Trial("twice", conf)
        for i in range(3):
            order = configs[i:] + configs[:i]
            for turn, tests in enumerate((order, order[::-1]), 2*i+1):
                for conf in tests:
                    yield Trial("twice", conf, turn)
        return
    for j, case in enumerate(cases):
        ready = None
        for i in range(7):
            for conf in (configs if (i+j) % 2 == 0 else configs[::-1]):
                if ready != conf:
                    yield Trial("prime", conf, 0, "cold")
                    ready = conf
                yield Trial(case, conf, i, "hit")


def setup(q):
    q.ask("Q4 JOINT", "Q4 JOINT 1")


def counts(row):
    # Every position uses two Q8 HC projections, three shared-expert ones,
    # two (linear) or four (full attention), and two from PLE. The output
    # vocabulary is evaluated once per prediction, not per prompt token.
    n = len(row["input"]) - row["skipped"] + len(row["tokens"]) - 1
    all_inputs = (40*5 + 30*2 + 10*4 + 2) * n + len(row["tokens"])
    if not row["mode"].startswith(("r-", "j-")):
        return [all_inputs, 0, 0], 0
    paired = row["twos"]*2 + row["fours"]*4
    grouped = ("share4", "both4", "mixq4", "mixb4", "mix4")
    singles = n - paired if row["method"] in ("qkv4", "proj4", "quad4", *grouped) else n
    # A batched common FFN uses separate projections across positions.
    # Only leftover positions can share gate/up input preparation here.
    common = n - paired if row["method"] in grouped else n
    bundles = n + 40*common + 10*singles
    saved = n + 40*common + 20*singles
    # Q and PLE key each span two 16 MiB slabs. One joint dispatch
    # replaces four and three dispatches respectively for these sets.
    jobs = 2*n + 40*common + 30*singles if row["mode"].startswith("j-") else 0
    return [all_inputs - saved, bundles, saved], jobs


def observe(q, row, replay):
    line = q.ask("Q4 JOINT LAST")
    require(re.fullmatch(r"Q4 JOINT LAST(?: [0-9]+){3}", line), "invalid counters")
    measured = list(map(int, line.split()[3:]))
    expected, jobs = counts(row)
    require(measured == expected, f"Q8 inputs, bundles, saved {measured} != {expected}")
    if replay:
        require(row["joint"] == measured and row["avoided_jobs"] == jobs, "counter capture")
    else:
        row.update(joint=measured, avoided_jobs=jobs)


def check_jobs(rows):
    original = {}
    for r in rows:
        n = r["stats"]["jobs"] + r["avoided_jobs"]
        require(original.setdefault(r["case"], n) == n, "different work count")


def comparison(a, b):
    result = compare(a, b, "tail_q8_ms", 0.5, wins=4, allowed=0.5)
    result["passed"] &= result["values"]["first_s"]["gain_pct"] >= -1
    return result


def decide(groups, configs, *, prior_passed=None):
    base = configs[0]
    result = {"stats": describe(groups)}
    if prior_passed is None:
        require(set(groups) == {"twice"}, "unknown development input")
        candidates = groups["twice"]
        tests = {tag(c): comparison(candidates[base], candidates[c]) for c in configs[1:]}
        result["comparison"] = tests
        passed = [c for c in configs[1:] if tests[tag(c)]["passed"]]
        allowed = passed or configs[1:]
        times = {c: median(v["tail_q8_ms"] for v in candidates[c]) for c in allowed}
        fastest = min(times.values())
        cutoff = fastest * (1.0025 if passed else 1)
        selected = next(c for c in allowed if times[c] <= cutoff)
        result.update(qualified=bool(passed), candidate=selected)
    else:
        require(set(groups) == set(HELD), "unknown confirmation input")
        candidate = configs[1]
        tests = {k: comparison(arms[base], arms[candidate]) for k, arms in groups.items()}
        ok = prior_passed and all(t["passed"] for t in tests.values())
        result.update(qualified=ok, selected=candidate if ok else base,
                      exploratory=not prior_passed, comparison=tests)
    return result


def contrasts(groups, configs):
    """Within one input preparation mode, compare adjacent steps in paired rounds."""
    require(set(groups) == {"twice"} and set(groups["twice"]) == set(configs),
            "matched development arms")
    series = groups["twice"]
    effects = {}
    for a, b in zip(configs, configs[1:]):
        detail = {}
        for metric in ("tail_prep_ms", "tail_q8_ex_prep_ms", "tail_q8_ms", "tps", "first_s"):
            lhs = [s[metric] for s in series[a]]
            rhs = [s[metric] for s in series[b]]
            require(len(lhs) == len(rhs) == 6 and None not in lhs + rhs, "missing timed pair")
            sign = 1 if metric == "tps" else -1
            diffs = [sign*(y-x) for x, y in zip(lhs, rhs)]
            detail[metric] = dict(median=median(diffs), low=min(diffs), high=max(diffs),
                                  wins=sum(v > 0 for v in diffs))
        effects[tag(a) + " to " + tag(b)] = detail
    return effects


def study(root, stage, configs, *, live=False, raw=False, binary=None, prior_passed=None):
    cases = tuple(HELD) if stage == "confirm" else ()
    require(not {v[1] for v in HELD.values()}.intersection(v[1] for v in PRIOR_HELD.values()),
            "prior question")
    folder = root / stage
    rows, meta = execute(folder, list(plan(configs, cases)), cases, HELD, stage == "develop",
                         live, raw, binary, setup=setup, observe=observe)
    check_jobs(rows)
    groups = group(rows, rounds=6)
    if stage == "scalar":
        require(configs == arms(("pfast", "proj4")), "scalar control changed")
        result = dict(meta=meta, stats=describe(groups), exploratory=True)
    else:
        result = dict(meta=meta, **decide(groups, configs, prior_passed=prior_passed))
    if not cases:
        result["contrasts"] = contrasts(groups, configs)
    verify_summary(folder, result, live or binary)
    print(stage, result.get("candidate", result.get("selected")), "qualified", result.get("qualified", "not applicable"),
          "requests", meta["requests"], "full scores", meta["full_predictions"] * VOCAB,
          flush=True)
    return result


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("stage", choices=("develop", "confirm", "scalar"))
    p.add_argument("--previous", type=Path, default=Q8 / "results")
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    p.add_argument("--reference", type=Path)
    args = p.parse_args()
    require((not args.run or args.stage != "confirm" or args.reference)
            and (not args.reference or args.stage == "confirm"),
            "use a reference executable only on the confirmation stage")
    ctrl = baseline(args.previous)
    dev = study(args.root, "develop", arms(ctrl), live=args.run and args.stage == "develop",
                raw=args.raw)
    if args.stage != "develop":
        study(args.root, "confirm", [ctrl, tuple(dev["candidate"])],
              live=args.run and args.stage == "confirm", raw=args.raw,
              binary=args.reference, prior_passed=dev["qualified"])
    if args.stage == "scalar":
        study(args.root, "scalar", arms(("pfast", "proj4")), live=args.run, raw=args.raw)


if __name__ == "__main__":
    main()
