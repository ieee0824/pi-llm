"""Single-sequence, post-first-token measurements. Offline unless --run is set."""
import argparse
import json
from pathlib import Path
import re
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
COMBINED = HERE.parent / "2026-12-30-nuc-qwen4-combined"
sys.path[:0] = [str(HERE), str(COMBINED)]
import combined
import micro_decode
import q8study as q8
import terminal
from analyze import TICKS
from layout import require
from report import spread
from score import phase_cost

MODES = micro_decode.MODES
BASE = MODES[0]
DEV = "dedup32"
CASES = json.loads((HERE / "questions.json").read_text())
REGRESSION = ("dedup", "long2032")
EDGE = tuple(f"edge{x}" for x in (15, 16, 17, 31, 32, 33))
METHOD = "mix4"
STAGES = ("develop", "edge", *REGRESSION, *CASES)


def original(key):
    """Frozen m, all scores and routing. No CPU reevaluation on replay."""
    data = q8.read_rows(COMBINED / "results" / key)
    rows = [r for r in data if r["case"] == key and r["audit"]]
    require(len(rows) == 2 and rows[1]["mode"] == BASE, "missing baseline log")
    q8.match(*rows)
    return rows[1]


def questions(known, stage, saved=None):
    inputs = {k: (r["input"], r["limit"]) for k, r in known.items()}
    if stage == "develop":
        d = original("dedup")
        # Use the already evaluated prompt, shortening the output. Match the
        # recorded top-two sequence. The new control supplies the full digests.
        known[DEV] = dict(d, case=DEV, limit=32, tokens=d["tokens"][:32], eog=False,
                          audit=False)
        inputs[DEV] = d["input"], 32
    elif stage in REGRESSION:
        known[stage] = original(stage)
        inputs[stage] = known[stage]["input"], known[stage]["limit"]
    elif stage in CASES:
        inputs = q8.inputs_for(known, [stage], CASES, saved, limit=128)
        # Freeze the comparison corpus. A later study can reuse a question as
        # a regression without invalidating this study's original split.
        prior = (HERE / "prior_runs.txt").read_text().splitlines()
        seen = {tuple(r["input"]) for log in prior
                for r in map(json.loads, (HERE.parent/log).read_text().splitlines()) if "input" in r}
        require(len(prior) == 48 and len(seen) == 38, "prior input coverage")
        require(tuple(inputs[stage][0]) not in seen, "previously used confirmation input")
    else:
        require(stage == "edge" and all(k in inputs for k in EDGE), "edge cases")
    return inputs


def orders(modes):
    """First the audits, then four counterbalanced timed rounds."""
    require(len(modes) >= 2 and len(set(modes)) == len(modes), "unpaired modes")
    if len(modes) == 2:
        return modes, modes, modes[::-1], modes[::-1], modes
    rotate = len(modes)//2
    other = modes[rotate:] + modes[:rotate]
    return modes, modes, modes[::-1], other, other[::-1]


def schedule(stage, chosen):
    if stage == "edge":
        for key in EDGE:
            yield q8.Trial(key, (chosen, METHOD))
        return
    modes = MODES if stage == "develop" else (BASE, chosen)
    ready = None
    for turn, order in enumerate(orders(modes)):
        for mode in order:
            config = mode, METHOD
            if ready != config:
                yield q8.Trial("prime", config, 0, "cold")
                ready = config
            yield q8.Trial(DEV if stage == "develop" else stage, config, turn, "hit")


def setup(q):
    combined.mixers.setup(q)
    q.ask("Q4 DECODE", "Q4 DECODE 1")


def metrics(r):
    """Post-first cycles, including a possible final EOG prediction."""
    cost = phase_cost(r)
    v = r["decode"]
    require(len(v) == 13 and all(type(x) is int and x >= 0 for x in v), "decode counters")
    ticks, jobs, entered, peak = v[:7], v[7], v[8], v[9:]
    n, hz = cost["tail"], r["hz"]
    total = r["phase"][3] - r["phase"][0]
    require(ticks[1] == r["phase"][4] - r["phase"][1] and sum(ticks) <= total
            and all(x <= y for x,y in zip(ticks, r["stats"]["ticks"], strict=True)),
            "decode/model split")
    require(all(bool(x) == r["audit"] for x in peak), "guard timer mode")
    require(jobs == 829*n and entered < r["calls"] and jobs < r["stats"]["jobs"],
            "per-step work")
    if not n:
        require(not any(v[:9]), "unexpected decode")
    else:
        require(ticks[0] == 0 and min(ticks[1:]) > 0 and entered > 0, "incomplete profile")
    cost["peak_us"] = max(peak)*1e6/hz
    cost["calls_per_step"] = entered/n if n else None
    cost["jobs_per_step"] = jobs/n if n else None
    for key,t in zip(TICKS, [*ticks,total-sum(ticks)], strict=True):
        cost["post_"+key+"_ms"] = t*1000/(n*hz) if n else None
    return cost


def observe(q, r, replay):
    combined.mixers.observe(q, r, replay)
    line = q.ask("Q4 DECODE LAST")
    require(re.fullmatch(r"Q4 DECODE LAST(?: [0-9]+){13}", line), "decode reply")
    counters = list(map(int, line.split()[3:]))
    if replay:
        require(r["decode"] == counters, "decode counter capture")
    else:
        r["decode"] = counters
    cost = metrics(r)
    if not replay and r["audit"]:
        print(f"peak guard incl. entry and exit {cost['peak_us']:.2f} us", flush=True)


def gather(root, stage, selected, live, raw):
    trials = list(schedule(stage, selected))
    path = root / stage
    if live:
        known = q8.previous()
        inputs = questions(known, stage)
        path.mkdir()
        with (path / "wire.log").open("x") as f, q8.client(120, f) as q:
            q8.collect(q, path, trials, inputs, known, pack=stage=="develop",
                       setup=setup, observe=observe)
    known = q8.previous()
    saved = q8.read_rows(path)
    inputs = questions(known, stage, None if raw else saved)
    return q8.collect(q8.Replay(path/"wire.log"), path, trials, inputs, known, saved=saved,
                      raw=raw, pack=stage=="develop", setup=setup, observe=observe)


def summarize(rows, meta, stage, modes, *, base=BASE):
    by_mode = {}
    main = [r for r in rows if r["case"] != "prime"]
    require(len(main) == 5*len(modes) and all(r["skipped"] == 16 for r in main),
            "unexpected first/cached trials")
    require(len({tuple(r["expert"]) for r in main}) == 1, "changed expert reuse")
    require(len({r["stats"]["logits"] for r in main if r["audit"]}) == 1,
            "different full score digests")
    require(len({r["stats"]["routes"] for r in main if r["audit"]}) == 1,
            "different expert digests")
    control = [r for r in main if r["mode"] == base and not r["audit"]]
    for mode in modes:
        trials = [r for r in main if r["mode"] == mode]
        require([(r["iteration"], r["audit"]) for r in trials] ==
                [(i, not i) for i in range(5)], "missing audited control or timed round")
        costs = [metrics(r) for r in trials[1:]]
        peak = max(metrics(r)["peak_us"] for r in rows if r["mode"] == mode)
        summary = {key:spread([m[key] for m in costs]) for key in (
            "first_s", "total_s", "tps", "predictions_per_s", "tail_model_ms",
            "tail_prep_ms", "calls_per_step", "jobs_per_step",
            *("post_"+c+"_ms" for c in TICKS))}
        ok = all(r["tps"] is not None for r in control + trials[1:])
        wins = sum(b["tps"] > a["tps"] for a,b in zip(control,trials[1:],strict=True)) if ok else 0
        gain = 100*(summary["tps"]["median"]/median(r["tps"] for r in control)-1) if ok else None
        by_mode[mode] = dict(values=summary, peak_us=peak, gain_pct=gain, wins=wins,
                             improved=bool(ok and gain>=0.5 and wins>=3 and peak<500),
                             reached=bool(ok and wins>=3 and summary["tps"]["median"]>=10
                                          and peak<500))
    first = main[0]
    return dict(stage=stage, meta=meta, input=len(first["input"]), visible=first["visible"],
                eog=first["eog"], tokens=len(first["tokens"]), results=by_mode)


def choose(data):
    qualified = {k:v["values"]["tps"]["median"] for k,v in data.items()
                 if k != BASE and v["improved"]}
    if not qualified:
        return BASE
    best = max(qualified.values())
    # Among virtually tied modes favour fewer changes, then smaller guards.
    simplicity = ("h","z","b","zh","bh","zb","x2","x")
    return next(k+"-tvfast" for k in simplicity
                if qualified.get(k+"-tvfast",0) >= 0.999*best)


def run(root, stage, *, live=False, raw=False, binary=None):
    require(stage in STAGES and tuple(terminal.DECODE_PLANS) == MODES[1:], "unsupported experiment")
    require(not binary or (stage in CASES and live and raw), "unexpected external confirmation")
    previous = None
    if stage != "develop":
        previous = run(root, "develop", raw=raw)["chosen"]
        require(previous in MODES[1:], "no improvement selected")
    rows, meta = gather(root, stage, previous, live, raw)
    if stage == "edge":
        require(len(rows) == len(EDGE) and all(r["audit"] for r in rows), "boundary coverage")
        result = dict(stage=stage, meta=meta, peak_us=max(metrics(r)["peak_us"] for r in rows),
                      chosen=previous)
    else:
        modes = MODES if stage == "develop" else (BASE,previous)
        result = summarize(rows, meta, stage, modes)
        result["chosen"] = previous or choose(result["results"])
        if stage == "long2032":
            require(result["input"]+result["tokens"]-1==2048, "missing last position")
        if stage in CASES:
            # Keep a NUC-only report even if the external check fails.
            if live:
                (root/stage/"on-device").mkdir()
            q8.verify_summary(root/stage/"on-device",result,live)
            q8.compare_mac(rows,[stage],root/stage,binary,raw)
            result["reference"] = "matched"
    q8.verify_summary(root/stage,result,live)
    return result


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("root",type=Path)
    p.add_argument("stage",choices=STAGES)
    p.add_argument("--run",action="store_true")
    p.add_argument("--raw",action="store_true")
    p.add_argument("--reference",type=Path)
    a = p.parse_args()
    if a.run and (not a.raw or (a.stage in CASES and not a.reference)):
        p.error("live measurements require raw verification and a reference for new prompts")
    output = run(a.root,a.stage,live=a.run,raw=a.raw,binary=a.reference)
    for name,info in output.get("results", {}).items():
        print(name,info["values"]["tps"],info["gain_pct"],info["wins"],flush=True)
    print(a.stage,output["chosen"],output["meta"]["predictions"],flush=True)
