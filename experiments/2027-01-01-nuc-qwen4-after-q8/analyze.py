"""Recalculate time budgets from PR #58. No network, firmware or GGUF required."""
from pathlib import Path
import json
from statistics import mean
import sys

HERE = Path(__file__).resolve().parent
DATA = HERE.parent / "2027-01-01-nuc-qwen4-q8-pv"
sys.path[:0] = [str(HERE), str(DATA)]
import analyze_opt as base
from volume import q8_bytes

COMPONENTS = ("q4_solo", "q8", "bf16", "f32", "experts", "gdn", "attention")
OPT = "770000"


def require(ok, msg):
    if not ok:
        raise ValueError(msg)


def summarize(rows):
    require(rows and all(row.keys() == rows[0].keys() for row in rows), "unequal columns")
    result = {}
    for key in rows[0]:
        values = [row[key] for row in rows]
        result[key] = dict(mean=mean(values), low=min(values), high=max(values))
    return result


def profile(row):
    """Return time to first prediction (seconds), then steady-state (ms/step)."""
    n = row["predictions"] - 1
    hz = row["hz"]
    a, b, c, d = row["qsa"]
    f, q, p, last, q_all, p_all = row["phase"]
    ticks = row["decode"]
    groups = row["opt"][:6]
    require(n >= 0 and hz > 0 and not any(ticks[9:]) and not row["identity"]["eog"]
            and row["visible"] == n+1 == row["identity"]["limit"], "not a complete timed request")
    require(0 <= a <= c and 0 <= b <= d and 0 <= p <= q and p <= p_all
            and q+a+b <= f <= last and 0 < f/hz <= row["first_s"] <= row["total_s"],
            "first phase")
    require(len(ticks) == 13 and min(ticks+groups) >= 0 and len(groups) == 6
            and sum(groups) == q_all-q == ticks[1] and p_all-p <= ticks[1],
            "Q8 partition")
    require(sum(ticks[:7]) + c-a + d-b <= last-f and (last > f) == (n > 0), "overlap")
    indexed = row["inputs"] >= 2052
    require((a > 0) == (b > 0) == indexed and (c > a) == (d > b) == (indexed and n > 0),
            "index counters")
    first = row["first_s"]
    new = row["inputs"] - row["skipped"]
    require(new > 0 and first > 0, "invalid reuse")
    prompt = dict(first_s=first, model_s=f/hz, outside_s=first-f/hz,
                  outside_pct=100*(1-f/hz/first), q8_s=q/hz, q8_pct=100*q/f,
                  score_select_s=(a+b)/hz, remaining_model_s=(f-q-a-b)/hz,
                  model_ms_per_new_position=1000*f/hz/new, new_positions=new,
                  total_s=row["total_s"])
    if n == 0:
        return prompt, None

    interval = 1000/row["tps"]
    require(row["total_s"]-first >= n*interval/1000 and
            interval >= (last-f)*1000/(n*hz), "receiver clock")
    unit = 1000/(hz*n)
    times = dict(zip(COMPONENTS, ticks[:7], strict=True))
    times.update(score=c-a, selection=d-b)
    times["other"] = last-f-sum(times.values())
    result = {k: t*unit for k, t in times.items()}
    model = (last-f)*unit
    result.update(model=model, interval=interval, outside=interval-model,
                  outside_pct=100*(1-model/interval), tps=row["tps"],
                  within_q8_prepare=(p_all-p)*unit, jobs=ticks[7]/n, guards=ticks[8]/n)
    for k, t in zip(base.GROUPS, groups, strict=True):
        result[k] = t*unit
    return prompt, result


def projection_summary(budget):
    sizes = q8_bytes()
    q = budget["q8"]["mean"]
    model = budget["model"]["mean"]
    def entry(ms, size):
        return dict(ms=ms, logical_bytes=size, logical_GB_s=size/(ms*1e6),
                    pct_q8=100*ms/q, pct_model=100*ms/model)
    detail = {name: entry(budget[name]["mean"], size)
              for name, size in zip(base.GROUPS, sizes, strict=True)}
    detail["all"] = entry(q, sum(sizes))
    detail["vocab_and_qkv"] = entry(sum(detail[k]["ms"] for k in base.GROUPS[:2]), sum(sizes[:2]))
    return detail


def analyze(doc):
    # Require agreement with the published experiment, including guards,
    # previous session reference hashes, audited scores and routing.
    replay = base.report(doc)
    require(replay == json.loads((DATA/"summary.json").read_text())
            and replay["tuning"]["selected"] == OPT, "source mismatch")
    runs = doc["runs"]
    short = [base.arm(runs, "confirm", 0, OPT, trial)[0] for trial in range(1, 5)]
    jp = [base.arm(runs, "jp", 2, OPT, trial) for trial in (1, 2)]
    require(all(r["inputs"] == 38 and r["predictions"] == 96 for r in short)
            and all([(r["inputs"], r["skipped"], r["predictions"]) for r in rows] ==
                    [(4066, 0, 1), (4182, 4048, 400), (4182, 4160, 400)] for rows in jp),
            "wrong task or reuse")
    first = {"short": summarize([profile(r)[0] for r in short])}
    for i, key in enumerate(("seed", "follow", "repeat")):
        first[key] = summarize([profile(rows[i])[0] for rows in jp])
    sources = {"short": short, "long": [r for rows in jp for r in rows[1:]]}
    decode = {k: summarize([profile(r)[1] for r in samples]) for k, samples in sources.items()}
    projections = {k: projection_summary(group) for k, group in decode.items()}
    differences = {k: decode["long"][k]["mean"]-decode["short"][k]["mean"]
                   for k in (*COMPONENTS, "score", "selection", "other", "model", "outside", "interval")}
    delta = differences["model"]
    require(delta > 0, "no slowdown")
    attention_part = 100*sum(differences[k] for k in ("attention", "score", "selection"))/delta
    fixed = {k: v["mean"] for k, v in decode["long"].items()}
    gap = fixed["interval"]-100
    require(gap > 0, "target already reached")
    costs = {"q8": fixed["q8"], "attention": fixed["attention"], "experts": fixed["experts"],
             "qkv_and_vocab": fixed["vocab"]+fixed["qkv_gate"],
             "attention_score_selection": fixed["attention"]+fixed["score"]+fixed["selection"]}
    # Each row is a separate counterfactual with every other time held fixed.
    goals = {k: dict(required_time_cut_pct=100*gap/cost,
                     tps_if_free=1000/(fixed["interval"]-cost),
                     tps_at_10pct_cut=1000/(fixed["interval"]-cost*.1))
             for k, cost in costs.items()}
    old_jobs = mean(profile(base.arm(runs, "confirm", 0, "0", i)[0])[1]["jobs"] for i in range(1, 5))
    return dict(first=first, decode=decode, projections=projections, delta_ms=differences,
                short_jobs_before=old_jobs, attention_share_of_model_delta_pct=attention_part,
                required_ms_to_10=gap, scenarios=goals,
                q8_logical_GB_s_for_10=sum(q8_bytes())/((fixed["q8"]-gap)*1e6),
                h1_time=all(d["vocab_and_qkv"]["pct_q8"] > 50 for d in projections.values()),
                h2=attention_part >= 50, h3=(first["seed"]["outside_pct"]["mean"] < 50 and
                                            first["repeat"]["outside_pct"]["mean"] >= 30))


if __name__ == "__main__":
    print(json.dumps(analyze(json.loads((DATA/"samples.json").read_text())),
                     indent=2, allow_nan=False))
