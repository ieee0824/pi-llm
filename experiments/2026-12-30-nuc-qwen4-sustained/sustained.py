"""Direct comparison with kp on the same p guest. Offline unless --run."""
import argparse
from functools import cache
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-steady"))
import steady_study as t
from steady_study import d, l, s, q8, require, terminal

CASES = json.loads((HERE / "questions.json").read_text())
BOUNDS = ("edge", "long2032")
STAGES = ("dedup", *BOUNDS, *CASES)


def confirmed(a, b, prior):
    require(set(prior) == set(t.CASES) and a == "nt-ar-fc-du16-tvfast"
            and b == "nt-ar-bc-du16-tvfast", "unverified previous conditions")
    wins = []
    for run in prior.values():
        if (run["base"],run["chosen"]) == (s.BASE,a):
            wins.append(False)
        else:
            require((run["base"],run["chosen"]) == (a,b), "unexpected previous comparison")
            wins.append(run["results"][b]["improved"])
    choice = b if all(wins) else a
    word = choice.replace("-du16-", "-wu16-")
    require(word in terminal.LINE_PLANS and terminal.layouts(choice) == terminal.layouts(word)
            and not terminal.line_size(word), "unexpected storage")
    return choice, word


@cache
def controls():
    return confirmed(*t.controls(), {k:t.run(t.HERE/"results",k) for k in t.CASES})


def questions(known, stage, saved=None):
    if stage not in CASES:
        return s.questions(known,stage,saved)
    older = (d.HERE / "prior_runs.txt").read_text().splitlines()
    logs = [d.HERE.parent/name for name in older]
    for study in (d,s,l,t):
        logs.extend(study.HERE/"results"/k/"runs.jsonl" for k in study.STAGES if k != "prepare")
    seen = {tuple(r["input"]) for path in logs for r in map(json.loads,path.read_text().splitlines())
            if "input" in r}
    require(len(older)==48 and len(seen)==46, "prior prompt coverage")
    inputs = q8.inputs_for(known,[stage],CASES,saved,limit=128)
    require(tuple(inputs[stage][0]) not in seen, "prior input repeated")
    return inputs


def choose(a, w, results):
    def grouped(mode):
        return results[mode]["values"]["post_grouped_ms"]["median"]
    return w if results[w]["improved"] and grouped(w) < grouped(a) else a


def schedule(case, names):
    active = None
    for turn, group in enumerate(d.orders(names)):
        for mode in group:
            config = mode, d.METHOD
            if config != active:
                yield q8.Trial("prime", config, 0, "cold")
                active = config
            yield q8.Trial(case, config, turn, "hit")


def run(root, stage, *, live=False, raw=False, binary=None, defer=False):
    require(stage in STAGES, "stage")
    require(not (binary or defer) or (stage in CASES and raw and not (binary and defer)),
            "unexpected reference")
    require(not live or (raw and (stage not in CASES or binary or defer)), "missing check")
    a,w = controls()
    if stage == "dedup":
        names = (a,w)
    else:
        choice = run(root,"dedup",raw=raw)["chosen"]
        require(choice in (a,w), "unknown candidate")
        if stage in BOUNDS:
            require(choice == w, "no alternate kernel to qualify")
        elif choice == w:
            for check in BOUNDS:
                require(run(root,check,raw=raw)["peak_us"] < 500, "guard limit")
        names = (d.BASE,a,w) if choice == w else (d.BASE,a)
    trials = s.schedule(stage,w,base=a) if stage in BOUNDS else schedule(stage,names)
    rows,meta = s.gather(root,stage,trials,live,raw,inputs_for=questions,setup=l.ready)
    if stage in BOUNDS:
        data = s.summarize(rows,meta,stage,w)
        data["base"] = a
    else:
        data = d.summarize(rows,meta,stage,names,base=names[0])
        data["projections"] = [sum(r["stream"][i] for r in rows) for i in range(4)]
        data["base"] = names[0]
        data["chosen"] = choose(a,w,data["results"]) if stage=="dedup" else choice
        if stage in CASES and choice == w:
            pair = [r for r in rows if r["mode"] != d.BASE]
            data["relative_to_a"] = d.summarize(pair,meta,stage,(a,w),base=a)["results"][w]
    if stage in CASES:
        s.check_external(root/stage,stage,rows,data,live=live,raw=raw,binary=binary,defer=defer)
    else:
        q8.verify_summary(root/stage,data,live)
    return data


def final(a, w, records):
    require(set(records)==set(CASES), "need both fresh cases")
    eligible = all(data["chosen"] == w and data["relative_to_a"]["improved"]
                   for data in records.values())
    choice = w if eligible else a
    actual = [data["results"][choice] for data in records.values()]
    compare = [data["results"][a] for data in records.values()]
    return (choice, all(x["reached"] for x in actual),
            all(x["gain_pct"]>=10 and x["wins"]>=3 for x in compare))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("root", type=Path)
    p.add_argument("stage", choices=STAGES)
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    group = p.add_mutually_exclusive_group()
    group.add_argument("--reference", type=Path)
    group.add_argument("--defer-reference", action="store_true")
    a = p.parse_args()
    data = run(a.root,a.stage,live=a.run,raw=a.raw,binary=a.reference,defer=a.defer_reference)
    for name,values in data.get("results",{}).items():
        print(name,values["values"]["tps"],values["gain_pct"],values["wins"])
    print(a.stage,data["chosen"],data["meta"]["predictions"], data["projections"])
