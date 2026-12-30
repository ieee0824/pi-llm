"""Measure 2/4-position HC projections, holding expert dispatch fixed."""
import argparse
from pathlib import Path
import re
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
EXPERT = HERE.parent / "2026-12-30-nuc-qwen4-expert-pair"
sys.path[:0] = [str(HERE), str(EXPERT)]
import experts
import empty_mixer
from q8study import Trial, execute, require, verify_summary
from score import compare, describe, group, tag

HELD = {
    "books": ("書店で1冊350円の本を4冊と、1本120円のペンを3本買いました。2,000円を出したときのおつりを求めてください。計算式と答えを日本語で一文だけ書いてください。",
             "1e99999b5c43874f8841673a34555c2d51682afdff3934b0014c5f4b9ecd003b"),
    "last": ("Return only Python code. Define a function last_or_none(values) which takes a Python list and returns the final element if present and None otherwise. Use one return statement. Do not include comments, examples or imports.",
             "9036779910fbb717db1a30a38e2b48763902925091e179d7b53db649bd2e4b4c"),
}
STAGES = ("develop", "edge", "confirm")
METHODS = ("both4", "mixq4", "mixb4", "mix4")
EFFECTS = (("mixq4", "mix4"), ("mixb4", "mix4"))


def configurations():
    previous = experts.run(EXPERT / "results", "confirm")["confirm"]
    mode, method = previous["selected"]
    require(method == METHODS[0] and mode in experts.MODES, "unexpected predecessor")
    return tuple((mode, m) for m in METHODS)


def schedule(stage, configs, candidate=None):
    require(tuple(m for _, m in configs) == METHODS and len({v for v, _ in configs}) == 1
            and configs[0][0] in experts.MODES, "unknown kernels")
    p, q, f, m = configs
    if stage == "develop":
        orders = (configs, (p, q, m, f), (q, f, p, m), (f, m, q, p), (m, p, f, q))
        for turn, order in enumerate(orders):
            for config in order:
                yield Trial("twice", config, turn)
        return
    require(candidate in configs[1:], "missing development choice")
    if stage == "edge":
        for key in (*experts.blocks.EDGES, "long2032"):
            yield Trial(key, candidate)
        return
    require(stage == "confirm", "unknown stage")
    for index, key in enumerate(HELD):
        a = [p, candidate] if not index else [candidate, p]
        ready = None
        for turn, order in enumerate((a, a, a[::-1], a[::-1], a)):
            for config in order:
                if ready != config:
                    yield Trial("prime", config, 0, "cold")
                    ready = config
                yield Trial(key, config, turn, "hit")


def setup(q):
    experts.setup(q)
    q.ask("Q4 MIXER", "Q4 MIXER 1")


def verify_counts(row, expert, mixer):
    method = row["method"]
    require(method in METHODS and len(mixer) == 4 and all(type(n) is int for n in mixer),
            "unknown HC counters")
    jobs = 80*(row["twos"] + row["fours"])
    positions = 80*(2*row["twos"] + 4*row["fours"])
    expected = [jobs, positions] if method in ("mixq4", "mix4") else [0, 0]
    expected += [jobs, positions] if method in ("mixb4", "mix4") else [0, 0]
    require(mixer == expected, f"HC counters {mixer} != {expected}")
    # Same grouping of shared and routed experts as both4. Restore one
    # AP job per position for each HC matrix, excluding its grouped job.
    savings = mixer[1] - mixer[0] + mixer[3] - mixer[2]
    # A j- mode can additionally coalesce single-position projection jobs.
    stats = dict(row["stats"], jobs=row["stats"]["jobs"] + savings + row.get("avoided_jobs", 0))
    experts.verify_counts(dict(row, method="both4", stats=stats), expert)


def observe(q, row, replay):
    experts.blocks.joint.observe(q, row, replay)
    measured = {}
    for name, count in (("EXPERT", 3), ("MIXER", 4)):
        cmd = f"Q4 {name} LAST"
        line = q.ask(cmd)
        require(re.fullmatch(cmd + r"(?: [0-9]+){" + str(count) + "}", line), "counter format")
        measured[name.lower()] = list(map(int, line.split()[3:]))
    verify_counts(row, **measured)
    if replay:
        require(all(row[k] == v for k, v in measured.items()), "counter capture")
    else:
        row.update(measured)


def samples(rows):
    groups = group(rows)
    seen = {}
    for r in rows:
        key = r["case"], r["skipped"]
        require(seen.setdefault(key, r["expert"]) == r["expert"], "route counts changed")
        if r["audit"]:
            continue
        out = groups[r["case"]][r["mode"], r["method"]][r["iteration"]-1]
        bf16 = 1000*r["stats"]["ticks"][2]/(r["hz"]*out["actual"])
        out.update(bf16_ms=bf16, combined_ms=bf16+out["all_q8_ms"],
                   hc_saved=r["mixer"][1]-r["mixer"][0]+r["mixer"][3]-r["mixer"][2])
    return groups


def assess(a, b):
    result = compare(a, b, "first_s", 1)
    for key in ("bf16_ms", "combined_ms"):
        x, y = ([r[key] for r in rows] for rows in (a, b))
        result["values"][key] = dict(gain_pct=100*(1 - median(y)/median(x)),
                                     wins=sum(v < u for u, v in zip(x, y, strict=True)))
    result["passed"] &= result["values"]["combined_ms"]["gain_pct"] > 0
    back = sum(l["first_s"] < r["first_s"] for l, r in zip(a, b, strict=True))
    result["slower"] = result["values"]["first_s"]["gain_pct"] <= -1 and back >= 3
    return result


def select(values, configs):
    base = configs[0]
    require(set(values) == set(configs), "missing HC comparisons")
    tests = {tag(c): assess(values[base], values[c]) for c in configs[1:]}
    choices = [c for c in configs[1:] if tests[tag(c)]["passed"]]
    candidate = min(choices or configs[1:], key=lambda c: median(t["first_s"] for t in values[c]))
    by_mode = {m: v for (_, m), v in values.items()}
    effects = {f"{a} -> {b}": assess(by_mode[a], by_mode[b]) for a, b in EFFECTS}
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
                      mixer=r["mixer"], jobs=r["stats"]["jobs"]) for r in rows])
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
    empty_mixer.evaluate(root / "micro")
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
