"""Replay synthetic profiles and separate measured phases without double counting."""
import argparse
from collections import Counter
import json
from pathlib import Path
import statistics
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import trace_nuc as trace
from layout import expected, require

NAMES = ("solo_q4", "q8", "bf16", "f32", "experts", "gdn", "attention")


def section(ticks, elapsed, prep, hz, count=1):
    require(elapsed > 0 and 0 <= prep <= ticks[1] and sum(ticks) <= elapsed and
            min(ticks) >= 0 and count > 0 and hz > 0, "invalid interval")
    scale = 1000/(hz*count)
    parts = {key: value*scale for key, value in zip(NAMES, ticks, strict=True)}
    parts.update(unclassified=(elapsed-sum(ticks))*scale, model=elapsed*scale,
                 within_q8_prepare=prep*scale)
    return parts


def breakdown(row):
    trace.validate(row)
    n = row["predictions"]-1
    t0, q0, p0, t1, q1, p1 = row["phase"]
    hz = row["hz"]
    d = row["decode"]
    first = section([a-b for a,b in zip(row["ticks"], d[:7], strict=True)], t0, p0, hz)
    first.update(first=row["first_s"]*1000, skipped_input=row["skip_span_s"]*1000,
                 other_outside_model=1000*(row["first_s"]-row["skip_span_s"])-first["model"])
    result = dict(first_ms=first, count=n, emit_per_prediction_ms=1000*row["emit"][2]/hz/(n+1),
                  total_s=row["total_s"], wall_s=row["wall_s"])
    if n:
        require(abs(sum(row["gaps_ms"])-1000*row["decode_s"]) < n*.00001, "time accounting")
        post = section(d[:7], t1-t0, p1-p0, hz, n)
        interval = row["decode_s"]*1000/n
        post.update(received=interval, outside_model=interval-post["model"])
        result.update(post_ms=post, jobs_per_step=d[7]/n, guards_per_step=d[8]/n,
                      q8_experts_fraction=(post["q8"]+post["experts"])/post["model"],
                      interval_median_ms=statistics.median(row["gaps_ms"]))
    return result


def combine(rows, weights):
    return {k: sum(r[k]*w for r,w in zip(rows, weights, strict=True)) for k in rows[0]}


def q8_bytes():
    # Matrix operands for a single generated position, excluding embedding lookup.
    groups = Counter()
    for k,(ty,dims) in expected().items():
        if ty != "Q8_0" or k == "token_embd.weight":
            continue
        if k == "output.weight":
            group = "vocabulary"
        elif k.endswith(("attn_qkv_gate.weight", "ssm_out.weight")):
            group = "linear_attention_projections"
        elif "hc_attn" in k:
            group = "hc"
        elif "shexp" in k:
            group = "shared_experts"
        elif ".ple_" in k:
            group = "ple"
        else:
            require(".attn_" in k, "unrecognized Q8 matrix")
            group = "full_attention_projections"
        cols, rows = dims
        require(cols%32 == 0, "Q8 block width")
        groups[group] += cols//32 * 34 * rows
    return dict(total=sum(groups.values()), **groups)


def analyze(doc):
    require((doc["plan"],doc["prefill"]) == (trace.PLAN, trace.METHOD), "wrong guest")
    cases, refs = trace.inputs()
    runs = {}
    original = {}
    hashes = {}
    for row, (name,ids,limit,skip) in zip(doc["rows"],cases,strict=True):
        require((row["name"],row["input_hash"],row["inputs"],row["limit"],row["skipped"]) ==
                (name,trace.digest(ids),len(ids),limit,skip), "mismatched fixture")
        require(row["entered"] == row["restored"] and all(row["entered"]), "CPU restore")
        key = row["input_hash"]
        if key in refs:
            require(row["top2_hash"] == refs[key]["predictions"], "changed reference")
        require(hashes.setdefault((key,limit),row["top2_hash"]) == row["top2_hash"], "changed output")
        original[name] = row
        runs[name] = breakdown(row)
    data = dict(requests=runs, logical_q8_bytes=q8_bytes())
    timings = {}
    for row, length in zip(doc["attention"],trace.LENGTHS+trace.LENGTHS[::-1], strict=True):
        require(row["length"] == length and min(row["restored"])>0, "probe")
        timings.setdefault(length,[]).append(row["ticks"]*1000/row["hz"])
    data["one_layer_attention_ms"] = timings

    def mean(a, b):
        return combine([runs[a]["post_ms"],runs[b]["post_ms"]],[.5,.5])

    if all(original[k]["predictions"] == original[k]["limit"] for k in original):
        short, long = mean("short1","short2"), mean("hit","repeat")
        delta = combine([long,short], [1,-1])
        data.update(short_ms=short, long_ms=long, difference_ms=delta,
                    attention_fraction_of_increase=delta["attention"]/delta["received"]
                    if delta["received"] > 0 else None)
        # Both runs prepare the index. A has ONE ranked position and B has 100.
        a, b = mean("a1","a2"), mean("b1","b2")
        data["first_100_ms"] = a
        data["next_99_estimate_ms"] = combine([b,a], [199/99,-100/99])
        data["within_request_ms"] = {
            name: [statistics.mean(original[name]["gaps_ms"][:99]),
                   statistics.mean(original[name]["gaps_ms"][99:])] for name in ("b1","b2")}
        hit = runs["hit"]
        need = (hit["wall_s"]-60)*1000/hit["count"]
        data["hit_target"] = dict(required_ms_per_step=need,
            required_ms_except_skip=(hit["wall_s"]-60-original["hit"]["skip_span_s"])*1000/hit["count"],
            q8_only_reduction=need/hit["post_ms"]["q8"],
            required_tps=hit["count"]/(60-hit["wall_s"]+original["hit"]["decode_s"]))
    return data


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("run", type=Path)
    args=p.parse_args()
    print(json.dumps(analyze(json.loads(args.run.read_text())), indent=2, allow_nan=False))
