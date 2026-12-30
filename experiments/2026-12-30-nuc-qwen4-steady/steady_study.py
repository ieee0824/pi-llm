"""On the existing p guest, measure the paired BF16 paths under sustained load."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE), str(HERE.parent / "2026-12-30-nuc-qwen4-contiguous")]
import line_study as l
from line_study import s, d, q8, require, terminal

CASES = json.loads((HERE / "questions.json").read_text())
STAGES = ("dedup", "edge", "long2032", *CASES)
ORIGINAL = "fc-du16-tvfast"


def pair(prior):
    names = {trial["chosen"] for trial in prior.values()}
    require(set(prior) == set(l.CASES) and len(names) == 1, "prior coverage")
    proposed, = names
    require(proposed in l.options(ORIGINAL), "preceding discovery")
    a = proposed if all(t["results"][proposed]["improved"] for t in prior.values()) else ORIGINAL
    b = a.replace(ORIGINAL, "bc-du16-tvfast")
    require(a != b and b in terminal.SINGLE_PLANS and terminal.layouts(b) == terminal.layouts(a)
            and terminal.line_size(b) == terminal.line_size(a), "isolated BF16 comparison")
    return a, b


def controls():
    return pair({k: l.run(l.HERE/"results", k) for k in l.CASES})


def questions(known, stage, saved=None):
    if stage not in CASES:
        return s.questions(known, stage, saved)
    prior = (d.HERE / "prior_runs.txt").read_text().splitlines()
    logs = [d.HERE.parent/name for name in prior]
    for study in (d, s, l):
        logs.extend(study.HERE/"results"/k/"runs.jsonl" for k in study.STAGES if k != "prepare")
    seen = {tuple(r["input"]) for path in logs for r in map(json.loads,path.read_text().splitlines())
            if "input" in r}
    require(len(prior) == 48 and len(seen) == 44, "missing pre-comparison prompts")
    inputs = q8.inputs_for(known, [stage], CASES, saved, limit=128)
    require(tuple(inputs[stage][0]) not in seen, "prior input repeated")
    return inputs


def run(root, stage, *, live=False, raw=False, binary=None, defer=False):
    require(stage in STAGES, "invalid stage")
    require(not (binary or defer) or (stage in CASES and raw and not (defer and binary)),
            "unexpected external check")
    require(not live or (raw and (stage not in CASES or binary or defer)), "missing checks")
    a, b = controls()
    if stage != "dedup":
        a, b = selection(a, b, run(root, "dedup", raw=raw))
    trials = s.schedule(stage, b, base=a)
    rows, meta = s.gather(root, stage, trials, live, raw, inputs_for=questions, setup=l.ready)
    if stage in ("edge", "long2032"):
        data = s.summarize(rows, meta, stage, b)
    else:
        data = d.summarize(rows, meta, stage, (a,b), base=a)
        data["chosen"] = a if stage == "dedup" and not data["results"][b]["improved"] else b
        data["projections"] = [sum(r["stream"][i] for r in rows) for i in range(4)]
    data["base"] = a
    if stage in CASES:
        s.check_external(root/stage, stage, rows, data, live=live, raw=raw,
                         binary=binary, defer=defer)
    else:
        q8.verify_summary(root/stage, data, live)
    return data


def selection(a, b, data):
    require(data["base"] == a and data["chosen"] in (a,b), "paired result changed")
    if data["chosen"] == a:
        return s.BASE, a
    return a, b


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("root", type=Path)
    p.add_argument("stage", choices=STAGES)
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    ext = p.add_mutually_exclusive_group()
    ext.add_argument("--reference", type=Path)
    ext.add_argument("--defer-reference", action="store_true")
    a = p.parse_args()
    result = run(a.root, a.stage, live=a.run, raw=a.raw, binary=a.reference, defer=a.defer_reference)
    for k, r in result.get("results", {}).items():
        print(k, r["values"]["tps"], r["gain_pct"], r["wins"])
    print(a.stage, result["chosen"], result["meta"]["predictions"], result["projections"])
