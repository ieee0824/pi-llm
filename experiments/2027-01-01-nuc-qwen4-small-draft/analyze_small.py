"""Publish scalar metrics and digests only. Never copy raw wire or score data."""
import argparse
import json
import math
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from bench_small import METHOD, OPT, PLAN, POLICIES, REVISION, board, require, spec, metrics


def report(doc):
    require((doc["revision"], doc["plan"], doc["prefill"], doc["qsa"], doc["opt"], doc["spec"]) ==
            (REVISION, PLAN, METHOD, 7, OPT, 0), "guest settings")
    out = {k: doc[k] for k in ("case", "trial", "modes", "cold", "limit", "rounds")}
    names = doc["modes"]
    schedule = [(i, POLICIES[k]) for i, k in
                spec.schedule([POLICIES.index(n) for n in names], doc["rounds"])]
    require(schedule == [(r["round"], r["policy"]) for r in doc["rows"]], "missing/reordered run")
    control = doc["control"]
    require(control["input_hash"] == doc["input_hash"] and control["limit"] == doc["limit"]
            and control["revision"] == REVISION, "input changed")
    out["identity"] = {k: control[k] for k in ("input_hash", "predictions", "eog", "first", "logits", "routes")}
    out["rows"] = []
    for r in doc["rows"]:
        require(POLICIES.index(r["policy"]) == r["mode"], "mode mismatch")
        require(r["entered"] == r["restored"] and len(r["entered"]) == 4
                and all(r["entered"]), "CPU state")
        expected = control if r["audit"] else {k: v for k, v in control.items()
                                             if k not in ("first", "logits", "routes")}
        require(r["audit"] == (r["round"] == 0) and r["identity"] == expected, "changed output")
        require(r["inputs"] == (64 if doc["case"] == "smoke" else 4182), "input length")
        require(r["visible"] > 1 and r["predictions"] == r["visible"] + int(control["eog"])
                and (control["eog"] or r["visible"] == doc["limit"]), "truncated output")
        require(r["tps"] > 0 and math.isfinite(r["tps"]) and
                r["wall_s"] >= r["total_s"] > r["first_s"] > 0, "timing")
        m = metrics(r)
        require(r["evaluated"] == m["evaluated"], "evaluation count")
        decode = r["decode"]
        first, q8, _, total, all_q8, _ = r["phase"]
        require(decode[1] == sum(r["opt"][:6]) == all_q8 - q8 and
                0 < sum(decode[:7]) <= total - first, "TSC accounting")
        _, triples, proposed, _ = r["spec"]
        if r["policy"] != "off":
            require(r["draft"]["proposed"] == proposed and r["draft"]["triples"] == triples,
                    "inconsistent proposal statistics")
        else:
            require(not proposed and not r["draft"], "missing scalar control")
        row = {k: r[k] for k in ("policy", "round", "inputs", "skipped", "visible", "tps",
                                 "wall_s", "wall_tps", "first_s", "total_s", "spec", "evaluated")}
        row.update(wait_s=r["draft"].get("wait_s", 0), q8_ms=m["q8_ms_per_committed"],
                   compute_s=(total-first)/r["hz"], free_bytes=r["memory"]["free_bytes"],
                   prefetched=r["draft"].get("prefetched", 0),
                   second=r["draft"].get("second", 0),
                   not_ready=r["draft"].get("not_ready", 0))
        out["rows"].append(row)
    out["timed"] = {}
    for mode in names:
        runs = [r for r in out["rows"] if r["round"] and r["policy"] == mode]
        if runs:
            result = {key: board.spread([r[key] for r in runs]) for key in ("tps", "wall_tps", "wait_s")}
            result["proposed"] = sum(r["spec"][2] for r in runs)
            result["accepted"] = sum(r["spec"][3] for r in runs)
            out["timed"][mode] = result
    return out


def fit_costs(runs):
    """Fit the two frozen utility coefficients using only pre-utility trials."""
    xx = yy = xy = xz = yz = 0.
    for name, doc in runs.items():
        if name not in {"jp-t1", "jp-t2", "jp-t3", "code-t1", "code-t2", "code-t3",
                        "anagrams-t1", "anagrams-t2", "csv-t1"}:
            continue
        scalar_hz = doc["timed"]["off"]["tps"]["median"]
        for row in doc["rows"]:
            if not row["round"] or row["policy"] == "off":
                continue
            x, y, _, accepted = row["spec"]
            singles = row["visible"] + int(doc["identity"]["eog"]) - 1 - x - y - accepted
            z = row["compute_s"] * scalar_hz - singles
            xx += x*x
            yy += y*y
            xy += x*y
            xz += x*z
            yz += y*z
    det = xx*yy - xy*xy
    if det > 0:
        return dict(pair=(xz*yy - yz*xy)/det, quad=(yz*xx - xz*xy)/det)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("files", type=Path, nargs="+")
    args = p.parse_args()
    runs = {f.parent.name: report(json.loads(f.read_text())) for f in args.files}
    require(len(runs) == len(args.files), "duplicate trial")
    controls = {}
    for trial in runs.values():
        c = trial["identity"]
        key = (c["input_hash"], trial["limit"])
        require(controls.setdefault(key, c) == c, "different control across trials")
    print(json.dumps(dict(revision=REVISION, plan=PLAN, method=METHOD, opt=OPT,
                          fit=fit_costs(runs), runs=runs),
                     indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
