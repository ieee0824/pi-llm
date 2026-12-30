"""Four-position prefill. A physical measurement always requires --run."""
import argparse
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
Q8 = HERE.parent / "2026-12-30-nuc-qwen4-q8"
JOINT = HERE.parent / "2026-12-30-nuc-qwen4-joint"
SERVING = HERE.parent / "2026-12-30-nuc-qwen4-serving"
sys.path[:0] = [str(HERE), str(Q8), str(JOINT), str(SERVING)]
import serving
from serving import joint
import block_probe
from q8study import Trial, execute, require, verify_summary
from score import compare, describe, group, tag

P, S, Q, B = CONFIGS = tuple(("tvfast", op) for op in ("proj4", "share4", "quad4", "both4"))
EDGES = ("edge15", "edge16", "edge17", "edge31", "edge32", "edge33")
STAGES = ("develop", "edge", "confirm")
HELD = {
    "boxes": ("倉庫に赤い箱が18個、青い箱が27個あります。赤い箱を6個出荷して、青い箱を3個追加しました。残っている箱の合計を、計算式と個数が分かるように日本語の一文で答えてください。",
              "5a98ebd25fed42bfd75625b3d6a18832dd0b60b0537cc2891630e09c4558bb82"),
    "midpoint": ("Write only Python code. Define a function midpoint(a, b) taking two real numbers and returning their arithmetic mean. The order of the arguments must not matter. Use a single return statement, without importing any modules or adding comments or examples.",
                 "ef21af20a959f97d32bb6bbeed969461f1b737d5fb566cadeb6d220f3b9ed32c"),
}


def schedule(stage, candidate=None):
    if stage == "develop":
        orders = (CONFIGS, (P, S, B, Q), (S, Q, P, B), (Q, B, S, P), (B, P, Q, S))
        for turn, order in enumerate(orders):
            for config in order:
                yield Trial("twice", config, turn)
        return
    require(candidate in CONFIGS[1:], "missing candidate")
    if stage == "edge":
        for config in CONFIGS:
            for key in EDGES:
                yield Trial(key, config)
        for config in (P, candidate):
            yield Trial("long2032", config)
        return
    require(stage == "confirm", "unknown stage")
    for index, key in enumerate(HELD):
        a = [P, candidate] if not index else [candidate, P]
        ready = None
        for turn, order in enumerate((a, a, a[::-1], a[::-1], a)):
            for config in order:
                if ready != config:
                    yield Trial("prime", config, 0, "cold")
                    ready = config
                yield Trial(key, config, turn, "hit")


def setup(q):
    joint.setup(q)
    q.ask("Q4 BLOCK4", "Q4 BLOCK4 1")


def expected_jobs(row):
    # A slab is an independently scheduled section of the packed weights.
    # The common FFN matrices each fit a single slab in all 40 layers.
    require((row["mode"], row["method"]) in CONFIGS, "unknown kernel")
    positions = len(row["input"]) - row["skipped"] + len(row["tokens"]) - 1
    original = 793*positions + 36*len(row["tokens"])
    slabs = 140 + (120 if row["method"] in ("share4", "both4") else 0)
    return original - slabs*(row["twos"] + 3*row["fours"])


def observe(q, row, replay):
    joint.observe(q, row, replay)
    require(row["stats"]["jobs"] == expected_jobs(row), "unexpected block job count")


def assess(a, b):
    check = compare(a, b, "first_s", 1)
    check["passed"] &= check["values"]["all_q8_ms"]["gain_pct"] > 0
    return check


def select(samples):
    require(set(samples) == set(CONFIGS), "incomplete development set")
    tests = {tag(c): assess(samples[P], samples[c]) for c in CONFIGS[1:]}
    qualified = [c for c in CONFIGS[1:] if tests[tag(c)]["passed"]]
    candidate = min(qualified or CONFIGS[1:],
                    key=lambda c: median(r["first_s"] for r in samples[c]))
    # Keep descriptive pairwise effects separate from the selection rule.
    interactions = {tag(a) + " -> " + tag(b): assess(samples[a], samples[b])
                    for a, b in ((S, B), (Q, B))}
    return dict(candidate=candidate, qualified=bool(qualified),
                comparison=tests, conditional=interactions)


def decision(samples, dev):
    candidate = tuple(dev["candidate"])
    require(set(samples) == set(HELD) and all(set(v) == {P, candidate} for v in samples.values()),
            "confirmation conditions")
    tests = {key: assess(values[P], values[candidate]) for key, values in samples.items()}
    keep = dev["qualified"] and all(t["passed"] for t in tests.values())
    return dict(selected=candidate if keep else P, comparison=tests)


def evaluate(root, stage, dev=None, *, live=False, raw=False, binary=None):
    trial = list(schedule(stage, tuple(dev["candidate"]) if dev else None))
    path = root / stage
    cases = tuple(HELD) if stage == "confirm" else ()
    rows, meta = execute(path, trial, cases, HELD, stage == "develop", live, raw, binary,
                         setup=setup, observe=observe)
    if stage == "edge":
        require(all(r["audit"] for r in rows) and all(len(r["tokens"]) == 17 for r in rows
                                                     if r["case"] == "long2032"), "context check")
        result = dict(meta=meta, boundaries=[dict(case=r["case"], method=r["method"],
                      first_s=r["first_s"], jobs=r["stats"]["jobs"], positions=len(r["input"])+
                      len(r["tokens"])-1) for r in rows])
    else:
        measured = group(rows)
        if stage == "develop":
            require(set(measured) == {"twice"}, "development input")
            tests = select(measured["twice"])
        else:
            tests = decision(measured, dev)
        result = dict(meta=meta, stats=describe(measured), **tests)
    verify_summary(path, result, live or binary)
    return result


def run(root, requested, *, live=False, raw=False, binary=None):
    require(requested in STAGES and (not binary or requested == "confirm")
            and (not live or requested != "confirm" or binary), "confirmation needs --reference")
    require(serving.configurations()[-1] == P, "predecessor selection changed")
    block_probe.evaluate(root / "micro")
    results = {}
    for stage in STAGES:
        active = stage == requested
        results[stage] = evaluate(root, stage, results.get("develop"), live=active and live,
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
