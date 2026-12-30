"""Q8 tile candidates on an already verified r guest. Reuse the winner of the delivery study."""
from pathlib import Path
import argparse
from functools import cache
import json
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
sys.path.insert(0,str(HERE.parent / "2026-12-30-nuc-qwen4-sustained"))
import sustained as past
import emit_trials as e
from emit_trials import d, t, s, q8, terminal, require

CASES = json.loads((HERE/"stride-questions.json").read_text())
STAGES = ("dedup", "edge", "long2032", *CASES)


def options(base):
    u = terminal.EMIT_PLANS.get(base,base)
    prefix = "" if u == base else "tx-"
    names = (base, *(f"{prefix}{k}-{u}" for k in terminal.STRIDE_PREFIXES))
    for mode in names[1:]:
        require(mode in terminal.SINGLE_PLANS and
                terminal.STRIDE_PLANS[terminal.EMIT_PLANS.get(mode,mode)] == u and
                terminal.layouts(mode) == terminal.layouts(base),
                "unavailable Q8 mix")
    return names


def ready(q):
    e.ready(q)
    q.ask("Q4 LINE INFO", "Q4 LINE INFO 0")


def prior_inputs():
    prior = (d.HERE / "prior_runs.txt").read_text().splitlines()
    logs = [d.HERE.parent/name for name in prior]
    for study in (d,s,t.l,t):
        logs.extend(study.HERE/"results"/k/"runs.jsonl" for k in study.STAGES if k!="prepare")
    logs.extend(past.HERE/"results"/k/"runs.jsonl" for k in ("dedup",*past.CASES))
    seen = {tuple(r["input"]) for path in logs for r in map(json.loads,path.read_text().splitlines())
            if "input" in r}
    require(len(prior)==48 and len(seen)==48, "incomplete exclusion set")
    return seen


def questions(known, stage, saved=None):
    if stage not in CASES:
        return s.questions(known,stage,saved)
    seen = prior_inputs()
    audit = HERE.parent/"2026-12-30-nuc-qwen4-terminal-load"/"results"/"audit"
    seen.update(tuple(r["input"]) for r in q8.read_rows(audit) if r["case"] != "prime")
    require(len(seen)==50,"terminal inputs missing")
    inputs = q8.inputs_for(known,[stage],CASES,saved,limit=128)
    require(tuple(inputs[stage][0]) not in seen, "prior input")
    return inputs


@cache
def incumbent():
    old = past.HERE/"results"
    confirmed = {key:past.run(old,key) for key in past.CASES}
    choice, _, _ = past.final(*past.controls(),confirmed)
    return choice


def comparison(chosen, previous):
    return previous if chosen != previous else d.BASE


def run(root, stage, *, live=False, raw=False, binary=None, defer=False):
    require(stage in STAGES and not (binary and defer), "invalid pending test")
    require(not (binary or defer) or (stage in CASES and raw), "unexpected external check")
    require(not live or (raw and (stage not in CASES or binary or defer)), "missing external check")
    init = e.run(root,raw=raw)
    prev = init["chosen"]
    names = options(prev)
    base,chosen = prev,None
    if stage == "dedup":
        trials = e.schedule(names)
    else:
        chosen = run(root,"dedup",raw=raw)["chosen"]
        require(chosen in names, "unexpected selection")
        base = comparison(chosen,incumbent())
        trials = s.schedule(stage,chosen,base=base)
    folder = root/"stride"
    if live:
        folder.mkdir(exist_ok=True)
    rows,meta = s.gather(folder,stage,trials,live,raw,inputs_for=questions,setup=ready,
                         observer=e.observe)
    if stage in ("edge","long2032"):
        data=s.summarize(rows,meta,stage,chosen)
    else:
        modes=names if stage=="dedup" else (base,chosen)
        data=d.summarize(rows,meta,stage,modes,base=base)
        data["chosen"]=chosen or e.select(names,data["results"])
        data["projections"]=[sum(r["stream"][i] for r in rows) for i in range(4)]
        for k in modes:
            timed=[r for r in rows if r["mode"]==k and not r["audit"] and r["case"]==stage]
            data["results"][k]["values"].update(e.delivery(timed))
    data["base"]=base
    if stage in CASES:
        s.check_external(folder/stage,stage,rows,data,live=live,raw=raw,binary=binary,defer=defer)
    else:
        q8.verify_summary(folder/stage,data,live)
    return data


if __name__=="__main__":
    p=argparse.ArgumentParser(description=__doc__,allow_abbrev=False)
    p.add_argument("root",type=Path)
    p.add_argument("stage",choices=STAGES)
    p.add_argument("--raw",action="store_true")
    p.add_argument("--run",action="store_true")
    p.add_argument("--reference",type=Path)
    p.add_argument("--defer-reference",action="store_true")
    args=p.parse_args()
    data=run(args.root,args.stage,live=args.run,raw=args.raw,binary=args.reference,
             defer=args.defer_reference)
    for k,v in data.get("results",{}).items():
        print(k,v["values"]["tps"],v["gain_pct"],v["wins"])
    print(args.stage,data["chosen"],data["meta"]["predictions"],data["projections"])
