"""Predeclared selection. Timings exclude all detailed audits and checkpoint builds."""
from collections import defaultdict
from statistics import median
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-29-nuc-qwen4-smp"))
from analyze import spread
from layout import require


def phase_cost(r):
    begin, end = r["phase"][:3], r["phase"][3:]
    s = r["stats"]
    require(len(begin) == len(end) == 3 and all(type(x) is int for x in begin + end),
            "phase boundaries")
    require(end[:2] == [s["total"], s["ticks"][1]], "inconsistent cycle totals")
    diff = [b - a for a, b in zip(begin, end)]
    n = len(r["input"]) - r["skipped"]
    m = len(r["tokens"]) - 1
    require(n > 0 and m >= 0, "missing positions")
    out = {"actual": n + m, "tail": m, "jobs": s["jobs"], "guards": r["calls"]}
    for key in ("first_s", "total_s", "tps", "display_tps", "predictions_per_s"):
        out[key] = r[key]
    for stage, values, steps in (("first", begin, n), ("tail", diff, m), ("all", end, n + m)):
        if not steps:
            require(values == [0, 0, 0], "unexpected decode ticks")
        else:
            require(values[0] > values[1] > values[2] > 0, "overlapping phase counters")
        for name, cycles in zip(("model", "q8", "prep", "q8_ex_prep"),
                                [*values, values[1] - values[2]]):
            out[f"{stage}_{name}_ms"] = 1000 * cycles / (r["hz"] * steps) if steps else None
    return out


def tag(config):
    return "/".join(config)


def group(rows, rounds=4):
    groups = defaultdict(lambda: defaultdict(list))
    for r in rows:
        costs = phase_cost(r)
        if not r["audit"]:
            key = r["mode"], r["method"]
            target = groups[r["case"]][key]
            require(len(target) + 1 == r["iteration"], "pairing or order")
            target.append(costs)
    for candidates in groups.values():
        require(all(len(t) == rounds for t in candidates.values()), "missing timed rounds")
    return groups


def compare(a, b, metric, minimum, *, wins=3, allowed=1):
    stats = {}
    for key in ("all_q8_ms", "first_s", "tail_q8_ms", "tps",
                "predictions_per_s", "all_model_ms", "total_s", "all_prep_ms"):
        left, right = ([p[key] for p in samples] for samples in (a, b))
        if None in left or None in right:
            stats[key] = None
            continue
        direction = 1 if key in ("tps", "predictions_per_s") else -1
        stats[key] = dict(
            gain_pct=100 * direction * (median(right) / median(left) - 1),
            wins=sum(direction * (y - x) > 0 for x, y in zip(left, right, strict=True)))
    main, tail = stats[metric], stats["tps"]
    passed = bool(main and tail and main["gain_pct"] >= minimum and main["wins"] >= wins
                  and tail["gain_pct"] >= -allowed)
    if metric == "tail_q8_ms":
        passed &= all(x["tail"] >= 2 for x in a + b)
    return dict(values=stats, passed=passed)


def develop(candidates, configs, metric, minimum):
    require(set(configs) == set(candidates), "incomplete development comparison")
    control = candidates[configs[0]]
    comparison = {}
    qualified = []
    for conf in configs[1:]:
        test = compare(control, candidates[conf], metric, minimum)
        if metric == "first_s":
            test["passed"] &= test["values"]["all_q8_ms"]["gain_pct"] > 0
        comparison[tag(conf)] = test
        if test["passed"]:
            qualified.append((conf, median(r[metric] for r in candidates[conf])))
    if not qualified:
        return configs[0], comparison
    cutoff = 1.005 * min(t for _, t in qualified)
    return next(conf for conf, t in qualified if t <= cutoff), comparison


def describe(groups):
    return {case: {tag(key): {metric: spread(r[metric] for r in values)
                              for metric in values[0]}
                   for key, values in arms.items()} for case, arms in groups.items()}


def decide(stage, groups, configs):
    result = dict(stats=describe(groups))
    if stage in ("kernel", "input"):
        require(set(groups) == {"twice"}, "development set")
        metric, threshold = ("all_q8_ms", 1) if stage == "kernel" else ("first_s", 2)
        winner, table = develop(groups["twice"], configs, metric, threshold)
        result.update(selected=winner, comparison=table)
    elif stage in ("confirm", "recheck"):
        require(len(groups) == 2, "two distinct confirmation prompts")
        a, b, c = configs
        ok_b = ok_c = True
        result["comparison"] = {}
        for case, arms in groups.items():
            require(set(arms) == set(configs), "incomplete confirmation")
            tests = {}
            if a != b:
                tests["kernel"] = compare(arms[a], arms[b], "tail_q8_ms", 1)
                ok_b &= tests["kernel"]["passed"]
            if b != c:
                tests["input"] = compare(arms[b], arms[c], "first_s", 2)
                ok_c &= tests["input"]["passed"]
            if a != c:
                tests["combined"] = compare(arms[a], arms[c], "first_s", 0)
            result["comparison"][case] = tests
        result["recheck"] = bool(not ok_b and ok_c and b != c)
        result["selected"] = a if not ok_b else c if ok_c else b
    return result
