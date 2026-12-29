"""Offline EFI G accounting. TSC intervals cover the entire question."""
from collections import defaultdict
import json
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
G = HERE.parent / "2026-12-29-nuc-qwen4-prefill"
LIMIT = HERE.parent / "2026-12-30-nuc-qwen4-context-limit"
sys.path[:0] = [str(HERE), str(G), str(LIMIT)]
import batch
import context
from analyze import Replay, TICKS, require


def cost(r):
    # For a prefix hit, timing() excludes the 16 restored positions.
    t = context.timing(r if "arm" in r else dict(r, arm=r["method"]))
    n, ms = t["positions"], t["ms"]
    model = sum(ms.values())
    first, last = 1000 * r["first_s"], 1000 * r["received_s"][-1]
    require(model > 0 and abs(last - first - 1000 * r["decode_s"]) < 1e-6, "clock totals")
    total = {k: v * n for k, v in ms.items()}
    total.update(model=model * n, non_q8=(model - ms["q8"]) * n, first=first,
                 decode=last - first, outside_to_last=last - model * n)
    pct = {k: 100 * ms[k] / model for k in TICKS}
    pct["q8_experts_bf16"] = pct["q8"] + pct["grouped"] + pct["bf16"]
    return dict(positions=n, total=total, per_position=dict(ms, model=model),
                percent=pct, jobs=t["jobs"], guards=r["calls"])


def comparison(a, b):
    """Positive differences are savings. Both methods must execute the same positions."""
    require([r["iteration"] for r in a] == [r["iteration"] for r in b] == [1, 2, 3, 4],
            "rounds")
    deltas = defaultdict(list)
    dispatch = set()
    for x, y in zip(a, b, strict=True):
        require(all(x[k] == y[k] for k in ("case", "input", "tokens", "skipped", "cache", "hz")),
                "mixed cohorts")
        left, right = cost(x), cost(y)
        d = {k: v - right["total"][k] for k, v in left["total"].items()}
        require(abs(d["first"] + d["decode"] - d["model"] - d["outside_to_last"]) < 1e-6,
                "first token accounting")
        for k, v in d.items():
            deltas[k].append(v)
        dispatch.add((right["jobs"] - left["jobs"], right["guards"] - left["guards"]))
    require(len(dispatch) == 1, "variable job or guard counts")
    jobs, guards = dispatch.pop()
    return dict(saved_ms={k: [median(v), min(v), max(v)] for k, v in deltas.items()},
                job_change=jobs, guard_change=guards)


def timing(rows):
    groups = defaultdict(lambda: defaultdict(list))
    for r in rows:
        if not r["audit"]:
            groups[r["case"] + "/" + r["cache"]][r["method"]].append(r)
    result = {}
    stats = batch.summarize(rows)
    for label, methods in groups.items():
        pairs = stats[label]["pairs"]
        saved = {p: comparison(*(methods[m] for m in p.split("/"))) for p in pairs}
        selected = methods["pair4"]
        costs = [cost(r) for r in selected]
        counts = {2 * r["twos"] + 4 * r["fours"] for r in selected}
        require(len(counts) == 1 and min(counts) > 0, "different grouped positions")
        count = counts.pop()
        # Scope is still the entire request, divided by the number of input
        # positions grouped in pair4. No single projection is timed directly.
        norm = {k: [v / count for v in pairs_saved]
                for k, pairs_saved in saved["off/pair4"]["saved_ms"].items() if k in ("first", "q8")}

        def mid(key):
            return {k: median(c[key][k] for c in costs) for k in costs[0][key]}

        result[label] = dict(positions=costs[0]["positions"], grouped_inputs=count,
                             saved_ms_per_grouped_input=norm, pair4_ms=mid("per_position"),
                             pair4_pct=mid("percent"), pairs=saved)
    return result


def main():
    root = G / "results"
    dev, _ = batch.replay_stage(root / "develop", "develop", "pfast", None, False)
    chosen = batch.select(batch.summarize(dev)["twice/off"])
    require(chosen["supported"] and chosen["choice"] == "pair4", "development selection")
    held, _ = batch.replay_stage(root / "confirm", "confirm", "pfast", "pair4", False)
    batch.validate_reference(held, root / "ref-confirm/result.json", False)
    checks = batch.confirm(batch.summarize(held), "pair4")
    require(all(all(v.values()) for v in checks.values()), "confirmation")
    path = LIMIT / "results/limit"
    long, _ = context.collect(Replay(path / "wire.log"), path, "pfast", "pair4", replay=True)
    context.compare_external(long, LIMIT / "results/ref-limit/result.json")
    boundary = {r["case"] + "/" + r["arm"]: cost(r) for r in long if r["case"] != "twice"}
    print(json.dumps(dict(develop=timing(dev), confirm=timing(held), limit=boundary),
                     indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
