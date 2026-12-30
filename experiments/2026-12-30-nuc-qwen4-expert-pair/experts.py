"""Measure exact Q8_K input conversion and joint Q4_K work on the CPU."""
import argparse
from functools import lru_cache
import json
from pathlib import Path
import re
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
BLOCK = HERE.parent / "2026-12-30-nuc-qwen4-block4"
ROUTE = HERE.parent / "2026-12-30-nuc-qwen4-route-reuse"
sys.path[:0] = [str(HERE), str(BLOCK), str(ROUTE)]
import blocks
import empty_probe
from empty_probe import A, V, G, P, GV, PV, MODES
import extract
import reuse
from q8study import Trial, execute, require, verify_summary
from score import compare, describe, group, tag
from terminal import SINGLE_PLANS

HELD = {
    "is_odd": ("Write only a Python function named is_odd(n) that returns True if an integer is odd and False otherwise. Use a single return statement, consider negative numbers, and include no imports, annotations, examples or comments.",
             "5ec09e88354d4aa317d22212ac65f92f27b873194211ba8697bc9d129b344cae"),
    "pencils": ("1本80円の鉛筆を6本と、1冊150円のノートを2冊買い、1,000円を払いました。消費税は考えず、おつりの金額が分かる計算式と答えだけを日本語で書いてください。",
             "fc59417088444136121f8ae62a4e528e1289ec0c33264daca96d382b49c1702b"),
}
STAGES = ("develop", "edge", "confirm")
EFFECTS = ((A, V), (A, G), (G, P), (V, GV), (GV, PV), (G, GV), (P, PV))


def arms(method, evidence):
    require((A, method) in blocks.CONFIGS and evidence in ("supported", "uncertain", "rejected"),
            "unexpected predecessor")
    modes = MODES if method in ("share4", "both4") and evidence == "supported" else (A, V)
    return tuple((m, method) for m in modes)


def configurations():
    previous = blocks.run(BLOCK / "results", "confirm")["confirm"]
    evidence = reuse.summarize(ROUTE / "results", confirm=True)
    name, method = previous["selected"]
    require(name == A, "predecessor selection")
    return arms(method, evidence["decision"])


def schedule(stage, configs, candidate=None):
    require(tuple(m for m, _ in configs) in (MODES, (A, V))
            and len({p for _, p in configs}) == 1, "bad arms")
    if stage == "develop":
        for config in configs:
            yield Trial("twice", config)
        sequence = (0, 1, 5, 2, 4, 3) if len(configs) == 6 else (0, 1)
        for i in range(6):
            for j in sequence:
                yield Trial("twice", configs[(i+j) % len(configs)], i+1)
        return
    require(candidate in configs[1:], "missing development choice")
    if stage == "edge":
        for key in (*blocks.EDGES, "long2032"):
            yield Trial(key, candidate)
        return
    require(stage == "confirm", "unknown stage")
    for k, key in enumerate(HELD):
        ready = None
        for turn in range(7):
            order = (configs[0], candidate)
            if (k + max(0, turn - 1)) % 2:
                order = order[::-1]
            for config in order:
                if ready != config:
                    yield Trial("prime", config, 0, "cold")
                    ready = config
                yield Trial(key, config, turn, "hit")


def setup(q):
    blocks.setup(q)
    q.ask("Q4 EXPERT", "Q4 EXPERT 1")


@lru_cache(maxsize=1)
def reference_pairs():
    # This development prompt starts at position 0, including the header.
    row = extract.control("twice")
    data = json.loads((ROUTE / "results" / "twice.json").read_text())
    events = extract.verify(data, row)[:len(row["input"])-1]
    cost = reuse.cost(events, 4)
    return cost["selections"] - cost["paired_only_reads"]


def verify_counts(row, counters):
    jobs, positions, pairs = counters
    require(all(type(n) is int and n >= 0 for n in counters), "invalid expert counters")
    merged = row["mode"] in (G, P, GV, PV, *SINGLE_PLANS) and row["method"] in ("share4", "both4")
    expected = 40*(row["twos"] + row["fours"]) if merged else 0
    n = 40*(2*row["twos"] + 4*row["fours"]) if merged else 0
    require(jobs == expected and positions == n and pairs <= 4*n, "expert job accounting")
    if merged and row["case"] == "twice":
        require(row["skipped"] == 0 and pairs == reference_pairs(), "host and guest pair counts")
    old = blocks.expected_jobs(dict(row, mode=A))
    require(row["stats"]["jobs"] == old - (positions - jobs), "AP dispatch count")


def observe(q, row, replay):
    blocks.joint.observe(q, row, replay)
    line = q.ask("Q4 EXPERT LAST")
    require(re.fullmatch(r"Q4 EXPERT LAST(?: [0-9]+){3}", line), "expert report")
    measured = list(map(int, line.split()[3:]))
    verify_counts(row, measured)
    if replay:
        require(row["expert"] == measured, "counter capture")
    else:
        row["expert"] = measured


def samples(rows):
    groups = group(rows, rounds=6)
    seen = {}
    for r in rows:
        if r["expert"][0]:
            key = r["case"], r["skipped"]
            require(seen.setdefault(key, r["expert"]) == r["expert"], "route counts changed")
        if r["audit"]:
            continue
        m = r["mode"]
        out = groups[r["case"]][m, r["method"]][r["iteration"]-1]
        jobs, positions, pairs = r["expert"]
        out.update(group_jobs=jobs, group_positions=positions, matching_pairs=pairs,
                   shared_pairs=pairs if m in (P, PV) else 0,
                   expert_ms=1000*r["stats"]["ticks"][4]/(r["hz"]*out["actual"]))
    return groups


def assess(a, b):
    result = compare(a, b, "first_s", .5, wins=4, allowed=.5)
    x, y = ([r["expert_ms"] for r in rows] for rows in (a, b))
    change = dict(gain_pct=100*(1 - median(y)/median(x)),
                  wins=sum(v < u for u, v in zip(x, y, strict=True)))
    result["values"]["expert_ms"] = change
    result["passed"] &= change["gain_pct"] > 0
    back = sum(l["first_s"] < r["first_s"] for l, r in zip(a, b, strict=True))
    result["slower"] = result["values"]["first_s"]["gain_pct"] <= -.5 and back >= 4
    return result


def select(values, configs):
    base = configs[0]
    require(set(values) == set(configs), "missing expert comparisons")
    tests = {tag(c): assess(values[base], values[c]) for c in configs[1:]}
    choices = [c for c in configs[1:] if tests[tag(c)]["passed"]]
    candidate = min(choices or configs[1:], key=lambda c: median(t["first_s"] for t in values[c]))
    by_mode = {m: v for (m, _), v in values.items()}
    effects = {f"{a} -> {b}": assess(by_mode[a], by_mode[b]) for a, b in EFFECTS if b in by_mode}
    return dict(candidate=candidate, qualified=bool(choices), comparison=tests, effects=effects)


def decision(values, base, dev):
    candidate = tuple(dev["candidate"])
    require(set(values) == set(HELD) and all(set(t) == {base, candidate} for t in values.values()),
            "incomplete confirmation")
    tests = {key: assess(rows[base], rows[candidate]) for key, rows in values.items()}
    passed = dev["qualified"] and all(t["passed"] for t in tests.values())
    return dict(selected=candidate if passed else base, comparison=tests)


def evaluate(root, stage, configs, dev=None, *, live=False, raw=False, binary=None):
    trials = list(schedule(stage, configs, tuple(dev["candidate"]) if dev else None))
    path = root / stage
    keys = tuple(HELD) if stage == "confirm" else ()
    rows, meta = execute(path, trials, keys, HELD, stage == "develop", live, raw, binary,
                         setup=setup, observe=observe, limit=48)
    if stage == "edge":
        require(all(r["audit"] for r in rows) and len(rows[-1]["tokens"]) == 17,
                "full-context audit")
        result = dict(meta=meta, boundaries=[dict(case=r["case"], first_s=r["first_s"],
                      expert=r["expert"], jobs=r["stats"]["jobs"]) for r in rows])
    else:
        timed = samples(rows)
        if stage == "develop":
            require(set(timed) == {"twice"}, "development prompt")
            tests = select(timed["twice"], configs)
        else:
            tests = decision(timed, configs[0], dev)
        result = dict(meta=meta, stats=describe(timed), **tests)
    verify_summary(path, result, live or binary)
    return result


def run(root, requested, *, live=False, raw=False, binary=None):
    require(requested in STAGES and (not binary or requested == "confirm")
            and (not live or requested != "confirm" or binary), "confirmation needs --reference")
    configs = configurations()
    empty_probe.evaluate(root / "micro", tuple(m for m, _ in configs))
    results = {}
    for stage in STAGES:
        active = stage == requested
        results[stage] = evaluate(root, stage, configs, results.get("develop"), live=active and live,
                                  raw=raw, binary=binary if active else None)
        if active:
            break
    return results


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("stage", choices=STAGES)
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    p.add_argument("--reference", type=Path)
    args = p.parse_args()
    for name, data in run(args.root, args.stage, live=args.run, raw=args.raw,
                          binary=args.reference).items():
        print(name, data["meta"]["requests"], data.get("candidate", data.get("selected", "")),
              data.get("qualified", ""))
