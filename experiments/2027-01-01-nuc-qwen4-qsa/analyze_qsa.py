"""Recompute medians from synthetic requests. No live NUC or vocabulary needed."""
import argparse
from collections import defaultdict
import json
from pathlib import Path
import statistics

HERE = Path(__file__).resolve().parent
STAGES = ("parity-7", "timing-0", "timing-7", "heldout-0", "heldout-7")
LENGTHS = (2051, 2052, 4191, 8193, 32768)
INPUTS = {
    4066: "9665834825b94fa9f73c9baacf142373ca898532c919b973c094412901bec1ce",
    4182: "7669e700298eaaefb6255a923347dd18a95d83fb9564f6feb23f43bdf31f67f5",
    2305: "c613706ec3f6ddbd52bd9f76000e4a61a3840b9148ae80a9e528f425cdbe1831",
}


def check(valid, name):
    if not valid:
        raise ValueError(name)


def spread(xs):
    return dict(median=statistics.median(xs), low=min(xs), high=max(xs))


def micro(rows):
    groups = defaultdict(dict)
    for r in rows:
        key = r["op"], r["length"], r["flags"]
        trial = r["trial"]
        check(trial not in groups[key] and r["ticks"] > 0 and r["hz"] > 0,
              "duplicate or invalid sample")
        check(len(r["entered"]) == 4 and r["restored"] == r["entered"], "restore")
        if r["op"] == "index" and not r["flags"]:
            check(not any(r["entered"]), "expected scalar index")
        else:
            check(all(r["entered"]), "idle CPU")
        groups[key][trial] = 1e6 * r["ticks"] / r["hz"]
    result = {}
    for op, lengths, modes in (("index", (4191, 32768), (0, 1)), ("attention", LENGTHS, (0, 2, 4, 6))):
        data = result[op] = {}
        for n in lengths:
            samples = data[str(n)] = {}
            for mode in modes:
                times = groups.pop((op, n, mode), {})
                check(set(times) == {0, 1, 2}, "incomplete trial")
                samples[str(mode)] = spread(times.values())
    check(not groups, "unexpected sample")
    return result


def decode(r):
    n = r["predictions"] - 1
    check(n == 399 and r["visible"] == 400 and r["tps"] > 0, "output length")
    a, b, c, d = r["qsa"]
    first, q8, _, total, all_q8, _ = r["phase"]
    ticks = r["decode"][:7]
    other = total - first - sum(ticks) - (c-a) - (d-b)
    check(0 < a < c and 0 < b < d and 0 < all_q8-q8 == ticks[1] and
          other >= 0 and all(t >= 0 for t in ticks), "interval overlap")
    scale = 1000 / (n * r["hz"])
    return dict(tps=r["tps"], score_ms=scale*(c-a), select_ms=scale*(d-b),
                attention_ms=scale*ticks[6], experts_ms=scale*ticks[4],
                q8_ms=scale*ticks[1], model_ms=scale*(total-first),
                interval_ms=1000/r["tps"], other_unclassified_ms=scale*other)


def analyze(doc):
    prior = json.loads((HERE.parent / "2026-12-31-nuc-qwen4-session-cache" /
                        "measurements.json").read_text())
    published = prior["references"]
    check(set(doc["runs"]) == set(STAGES), "stage list")
    held = doc["runs"]["heldout-0"][0]["identity"]
    check(held["input_hash"] not in published and held["limit"] == 64, "heldout")
    summary = {"micro_us": micro(doc["micro"]), "timing": {}}
    for name in STAGES:
        rows = doc["runs"][name]
        timing = name.startswith("timing")
        unseen = name.startswith("heldout")
        expected = [(2305, 0)] if unseen else [(4066, 0), (4182, 4048)]
        if timing:
            expected.extend([(4182, 4160)] * 2)
        check([(r["inputs"], r["skipped"]) for r in rows] == expected, "history")
        for row in rows:
            identity = row["identity"]
            key = INPUTS[row["inputs"]]
            check(identity["input_hash"] == key and identity["revision"] == prior["revision"]
                  and identity["plan"] == prior["mode"] and identity["method"] == prior["prefill"],
                  "wrong request")
            ref = held if unseen else published[key]
            fields = ["predictions", "eog", "limit"]
            if not timing:
                fields += ["logits", "routes", "first"]
            check(all(identity[k] == ref[k] for k in fields), "identity")
            check(row["restored"] == row["entered"] and len(row["entered"]) == 4
                  and all(row["entered"]), "processor state")
            n = row["predictions"]
            check(0 < n <= identity["limit"] and (n == identity["limit"] or identity["eog"]),
                  "truncated")
            if unseen:
                check(n == doc["runs"]["heldout-0"][0]["predictions"], "different stop")
        if timing:
            timed = [decode(r) for r in rows[1:]]
            summary["timing"][name[-1]] = dict(
                seed_s=rows[0]["first_s"], follow_s=rows[1]["total_s"],
                follow_first_s=rows[1]["first_s"], post={k: spread([v[k] for v in timed])
                                                        for k in timed[0]})
    before, after = (summary["timing"][k] for k in ("0", "7"))
    summary["decode_gain_pct"] = 100*(after["post"]["tps"]["median"] /
                                       before["post"]["tps"]["median"]-1)
    summary["follow_saved_s"] = before["follow_s"] - after["follow_s"]
    return summary


def collect(directory):
    doc = dict(micro=json.loads((directory/"micro.json").read_text()), runs={})
    for name in STAGES:
        arm = json.loads((directory/"bench"/(name+".json")).read_text())
        check(name == f'{arm["stage"]}-{arm["flags"]}' and
              arm["audit"] == (arm["stage"] != "timing"), "arm identity")
        doc["runs"][name] = arm["rows"]
    analyze(doc)
    return doc


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--collect", action="store_true")
    mode.add_argument("--micro", action="store_true")
    args = parser.parse_args()
    if args.collect:
        data = collect(args.source)
    else:
        data = (micro if args.micro else analyze)(json.loads(args.source.read_text()))
    print(json.dumps(data, indent=2, allow_nan=False))
