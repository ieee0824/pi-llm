"""Replay the Q8 and PV decisions from measured timings. This needs no NUC."""
import argparse
from collections import defaultdict
import json
from pathlib import Path
from statistics import mean, median

HERE = Path(__file__).resolve().parent
GROUPS = ("vocab", "qkv_gate", "other_2048", "wide_4096", "narrow_256_512", "hc_8192")
LENGTHS = (2051, 2052, 4191, 8193, 32768)


def check(condition, reason):
    if not condition:
        raise ValueError(reason)


def limits(values):
    values = list(values)
    return dict(median=median(values), low=min(values), high=max(values))


def micro(rows):
    groups = defaultdict(dict)
    for r in rows:
        k = (r["length"], r["mode"])
        i = r["trial"]
        check(i not in groups[k] and r["hz"] > 0 and r["ticks"] > 0, "probe sample")
        check(len(r["entered"]) == 4 and all(r["entered"]) and r["entered"] == r["restored"],
              "probe CPU state")
        if not r["length"]:
            check(len(r["shape"]) == 5 and min(r["shape"]) > 0 and sum(r["shape"]) == r["ticks"],
                  "probe shape")
            check(r["jobs"] == (20 if r["mode"] == 7 else 36), "slab count")
        else:
            check(r["jobs"] == 1, "attention jobs")
        groups[k][i] = r
    result = {}
    for n in (0, *LENGTHS):
        batch = result[str(n)] = {}
        for mode in range(3 if n else 8):
            values = groups.pop((n, mode), {})
            check(set(values) == {0, 1, 2}, "incomplete probes")
            batch[str(mode)] = limits(r["ticks"]*1e6/r["hz"]/(1 if n else 4)
                                      for r in values.values())
    check(not groups, "unexpected probe")
    return result


def post(row):
    n = row["predictions"] - 1
    check(n > 0 and row["tps"] > 0 and row["hz"] > 0, "empty decode")
    scale = 1000 / (row["hz"] * n)
    times, (total, live) = row["opt"][:6], row["opt"][6:]
    decode = row["decode"]
    dt = row["phase"][3] - row["phase"][0]
    check(len(times) == 6 and sum(times) == decode[1] == row["phase"][4]-row["phase"][1]
          and 0 <= live <= total and 0 < sum(decode[:7]) <= dt, "decode counters")
    return dict(ms=[x*scale for x in times], q8_ms=decode[1]*scale,
                attention_ms=decode[6]*scale, model_ms=dt*scale, tps=row["tps"],
                first_s=row["first_s"], total_s=row["total_s"],
                skipped_tile_pct=100*(1-live/total) if total else None)


def select(data):
    # Some kernels explicitly delegate particular widths back to Twin.
    # Do not select noise on these unchanged families.
    chosen = ""
    for k in range(6):
        base = [v["ms"][k] for v in data["0"]]
        candidates = []
        # Only the 2048-wide groups contain projections over 16 MiB.
        for code in "1234" + ("567" if k <= 2 else ""):
            xs = [v["ms"][k] for v in data[code]]
            if median(xs) <= .99 * median(base) and sum(x < b for x, b in zip(xs, base, strict=True)) >= 2:
                candidates.append((median(xs), code))
        chosen += min(candidates)[1] if candidates else "0"
    if chosen == "000000":
        return min("1234567", key=lambda c: median(v["q8_ms"] for v in data[c]))
    return chosen[0] if len(set(chosen)) == 1 else chosen


def arm_key(stage, pv, q8, trial=1):
    return f"{stage}-pv{pv}-q8{q8}-t{trial}"


def arm(runs, stage, pv, q8, trial=1):
    key = arm_key(stage, pv, q8, trial)
    record = runs[key]
    check(key == arm_key(record["stage"], record["pv"], record["q8"], record["trial"]),
          "incorrect stage")
    rows = record["rows"]
    check(record["qsa"] == 7 and record["audit"] == stage.endswith("-audit"), "audit mode")
    for row in rows:
        check(row["entered"] == row["restored"] and len(row["entered"]) == 4
              and all(row["entered"]), "CPU restore")
    return rows


def tune(runs):
    data = {m: [post(arm(runs, "tune", 0, m, i)[0]) for i in range(1, 4)] for m in "01234567"}
    return dict(selected=select(data), families=list(GROUPS), modes={
        m: dict(q8_ms=limits(v["q8_ms"] for v in rows), tps=limits(v["tps"] for v in rows),
                group_ms=[median(v["ms"][k] for v in rows) for k in range(6)])
        for m, rows in data.items()})


def collect(root):
    runs = {p.stem: json.loads(p.read_text()) for p in sorted((root / "bench").glob("*-pv*-q8*-t*.json"))}
    return dict(micro=json.loads((root/"micro.json").read_text()), runs=runs)


# Pin fixture identities, including the two published session inputs.
FIXTURES = {
    "tune": (30, 48, "f049d3865cc51bef89862e39481dc08f820b9801d40e0b165b599405433bbc9d"),
    "confirm": (38, 96, "e0ecb7c66b42dc15ce0ecada2c964155bf271d0af874f1e1ac5b97fb95c46137"),
    "long": (2307, 64, "0ae68ed79d2eddf1217504573029a91487ab313f49206caf41d3e5dbcd9df668"),
    "seed": (4066, 1, "9665834825b94fa9f73c9baacf142373ca898532c919b973c094412901bec1ce"),
    "follow": (4182, 400, "7669e700298eaaefb6255a923347dd18a95d83fb9564f6feb23f43bdf31f67f5"),
}


def validate(runs):
    prior = json.loads((HERE.parent / "2026-12-31-nuc-qwen4-session-cache" /
                        "measurements.json").read_text())
    plan = prior["revision"], prior["mode"], prior["prefill"]
    checked = 0
    audited = 0
    for key, run in runs.items():
        stage = run["stage"]
        case = stage.removesuffix("-audit")
        audit = stage.endswith("-audit")
        rows = arm(runs, stage, run["pv"], run["q8"], run["trial"])
        check(key == arm_key(stage, run["pv"], run["q8"], run["trial"]) and run["case"] == case
              and (run["revision"], run["plan"], run["prefill"]) == plan
              and run["slots"] == (2 if case == "jp" else 0), "experiment configuration")
        if case in ("setup", "restore"):
            check(not rows, "configuration produced a prediction")
            continue
        if case == "jp":
            steps = [("seed", 0), ("follow", 4048)]
            if not audit:
                steps.append(("repeat", 4160))
        else:
            steps = [("direct", 0)]
        check(steps == [(r["step"], r["skipped"]) for r in rows], "session reuse")
        for row in rows:
            name = case if case != "jp" else ("seed" if row["step"] == "seed" else "follow")
            length, limit, digest = FIXTURES[name]
            ident = row["identity"]
            check(row["inputs"] == length and ident["input_hash"] == digest
                  and ident["limit"] == limit and (ident["revision"], ident["plan"], ident["method"]) == plan,
                  "wrong input")
            if case == "jp":
                ref = prior["references"][digest]
            else:
                control = arm(runs, case+"-audit", 0, "0")[0]
                check(row["predictions"] == control["predictions"], "stop count")
                ref = control["identity"]
            fields = ["predictions", "eog"]
            if audit:
                fields.extend(["first", "logits", "routes"])
            check(all(ident[k] == ref[k] for k in fields), "identity")
            count = row["predictions"]
            check(0 < count <= limit and (count == limit or ident["eog"])
                  and row["visible"] == count - int(ident["eog"]), "short stream")
            check(row["memory"]["chunks"] == 491 and row["memory"]["runtime"], "model state")
            # Only ten attention layers use the top-512 mask. The first
            # prediction is counted in prefill, never in OPT LAST.
            tiles = 10 * sum((n + 15)//16 for n in range(length+1, length+count) if n >= 2052)
            check(row["opt"][6] == (tiles if run["pv"] else 0), "PV tile count")
            if count > 1:
                post(row)
            else:
                check(not any(row["opt"]), "first token in decode counters")
            checked += count
            if audit:
                audited += count
    return dict(predictions=checked, audited=audited)


def compare(runs, winner):
    timed = {code: [post(arm(runs, "confirm", 0, code, i)[0]) for i in range(1, 5)]
             for code in ("0", winner)}
    result = {}
    for metric in ("q8_ms", "model_ms", "tps"):
        a, b = ([v[metric] for v in values] for values in timed.values())
        wins = sum(y > x if metric == "tps" else y < x for x, y in zip(a, b, strict=True))
        result[metric] = dict(control=limits(a), selected=limits(b), wins=wins,
                              change_pct=100*(median(b)/median(a)-1))
    q8 = result["q8_ms"]
    result["supports_h1"] = q8["change_pct"] < 0 and q8["wins"] >= 3
    return result


def jp_series(rows):
    data = [post(v) for v in rows[1:]]
    keys = ("first_s", "total_s", "q8_ms", "attention_ms", "model_ms", "tps", "skipped_tile_pct")
    return dict(seed_s=rows[0]["first_s"],
                **{metric: [v[metric] for v in data] for metric in keys})


def report(doc):
    runs = doc["runs"]
    counts = validate(runs)
    tuning = tune(runs)
    winner = tuning["selected"]
    for case in ("tune", "confirm"):
        arm(runs, case+"-audit", 0, winner)
    arm(runs, "long-audit", 2, winner)
    arm(runs, "jp-audit", 2, winner)
    pv_only = jp_series(arm(runs, "jp", 2, "0"))
    settings = [(0, "0"), (0, winner), (2, winner)]
    jp, reverse = [{f"{pv}/{code}": jp_series(arm(runs, "jp", pv, code, trial))
                    for pv, code in settings} for trial in (1, 2)]
    combined = {}
    for key in jp:
        metrics = combined[key] = {}
        for name in ("q8_ms", "attention_ms", "model_ms", "tps"):
            values = jp[key][name] + reverse[key][name]
            metrics[name] = dict(mean=mean(values), **limits(values))
    dense, sparse = [median(jp[f"{p}/{winner}"]["attention_ms"]) for p in (0, 2)]
    return dict(micro_us=micro(doc["micro"]), verification=counts, tuning=tuning,
                confirm=compare(runs, winner), jp=jp, attention_change_pct=100*(sparse/dense-1),
                supports_h2=sparse < dense, reverse=reverse, combined=combined,
                exploratory_pv_only=pv_only)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("--mode", choices=("collect", "micro", "tune", "report"), default="report")
    args = parser.parse_args()
    doc = collect(args.source) if args.source.is_dir() else json.loads(args.source.read_text())
    if args.mode == "collect":
        summary = doc
    elif args.mode == "micro":
        summary = micro(doc["micro"])
    elif args.mode == "tune":
        summary = tune(doc["runs"])
    else:
        summary = report(doc)
    print(json.dumps(summary, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
