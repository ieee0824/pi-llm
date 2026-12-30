"""Paired Q8 access order, ordered arithmetic and GDN stores. Offline by default."""
import argparse
import json
import math
from pathlib import Path
import sys
from time import perf_counter

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-stream"))
import stream_study as s
from stream_study import d, prepare, q8, require, terminal

CASES = json.loads((HERE / "questions.json").read_text())
STAGES = ("prepare", "develop", "edge", "dedup", "long2032", *CASES)
FLAGS = ("", "co", "ar", "car", "nt", "nt-co", "nt-ar", "nt-car")


def options(base):
    require(base in s.MODES[1:] and FLAGS[1:] == terminal.LINE_PREFIXES, "anchor option")
    names = tuple(k+"-"+base if k else base for k in FLAGS)
    require(all(k in terminal.LINE_PLANS for k in names[1:]), "missing options")
    return names


def ready(q):
    prepare.ready(q)
    q.ask("Q4 LINE", "Q4 LINE 1")
    q.ask("Q4 LINE INFO", f"Q4 LINE INFO {terminal.LINE_BYTES}")


def construct(q, seconds=None):
    before = q8.hello(q, q8.COUNT)
    q.ask("Q4 Q8", "Q4 Q8 1")
    prepare.ready(q)
    q.ask("Q4 PACKED", "Q4 PACKED " + q8.PANEL)
    q.ask("Q4 LINE", "Q4 LINE 1")
    q.ask("Q4 LINE INFO", "Q4 LINE INFO 0")
    q.ask("Q4 MODE co-x-tvfast 4 0", "ERROR Q4 line required")
    cmd = f"Q4 LINE PACK {terminal.LINE_BYTES}"
    start = perf_counter()
    q.ask("Q4 LINE PACK", cmd)
    elapsed = perf_counter() - start if seconds is None else seconds
    require(math.isfinite(elapsed) and elapsed > 0, "remap timing missing")
    q.state()
    after = q.memory(q8.COUNT)
    q.ask("Q4 LINE PACK", cmd)
    ready(q)
    q.state()
    require(q.status() == (q8.COUNT, 1, 1), "guest lost model")
    repeated = q.memory(q8.COUNT)
    require(after["runtime"] and repeated["free_bytes"] >= after["free_bytes"]-(1<<20),
            "unexpected second allocation")
    return dict(before=before, after=after, seconds=elapsed, repeated=repeated)


def pack(root, live=False):
    path = root / "prepare"
    wire = path / "wire.log"
    if live:
        path.mkdir(parents=True)
        with wire.open("x") as f, q8.client(180, f) as q:
            result = construct(q)
    else:
        result = json.loads((path/"summary.json").read_text())
    log = q8.Replay(wire)
    data = construct(log, result["seconds"])
    log.end()
    require(result == data, "Q8 pack replay")
    q8.verify_summary(path, data, live)
    return data


def questions(known, stage, saved=None, *, first=s.HERE/"results"):
    if stage not in CASES:
        return s.questions(known, stage, saved)
    prior = (d.HERE / "prior_runs.txt").read_text().splitlines()
    files = [*(d.HERE.parent/name for name in prior),
             *(d.HERE/"results"/k/"runs.jsonl" for k in d.STAGES),
             *(first/k/"runs.jsonl" for k in s.STAGES)]
    seen = {tuple(r["input"]) for log in files for r in map(json.loads, log.read_text().splitlines())
            if "input" in r}
    require(len(prior) == 48 and len(seen) == 42, "prior coverage")
    inputs = q8.inputs_for(known, [stage], CASES, saved, limit=128)
    require(tuple(inputs[stage][0]) not in seen, "prior input repeated")
    return inputs


def choose(stats, modes):
    eligible = [k for k in modes[1:] if stats[k]["improved"]]
    if not eligible:
        return modes[0]
    speed = {k: stats[k]["values"]["tps"]["median"] for k in eligible}
    floor = 0.999 * max(speed.values())
    cost = dict(zip(modes, (0,1,1,2,1,2,2,3), strict=True))
    return min((k for k in eligible if speed[k] >= floor),
               key=lambda k: (terminal.line_size(k), cost[k]))


def run(root, stage, *, live=False, raw=False, binary=None, defer=False):
    require(stage in STAGES, "line stage")
    require(not (defer or binary) or (stage in CASES and raw and not (defer and binary)),
            "unexpected external check")
    require(not live or stage not in CASES or binary or defer, "choose an external check policy")
    # The combined local measurement uses a /next child. Archived
    # transcripts are split across the two studies' results folders.
    first = root.parent if root.name == "next" else s.HERE/"results"
    base = s.run(first, "develop", raw=raw)["chosen"]
    modes = options(base)
    if stage == "prepare":
        return pack(root, live)
    pack(root)
    chosen = None
    if stage != "develop":
        chosen = run(root, "develop", raw=raw)["chosen"]
        require(chosen in modes, "invalid selected layout")
        base = s.comparison_base(base, chosen)
    trials = s.schedule(stage, chosen, modes=modes, base=base)
    def inputs(known, kind, saved=None):
        return questions(known, kind, saved, first=first)
    rows, meta = s.gather(root, stage, trials, live, raw, inputs_for=inputs, setup=ready)
    if stage in ("edge", "long2032"):
        result = s.summarize(rows, meta, stage, chosen)
    else:
        names = modes if stage == "develop" else (base, chosen)
        result = d.summarize(rows, meta, stage, names, base=base)
        result["chosen"] = chosen or choose(result["results"], names)
        result["projections"] = [sum(r["stream"][i] for r in rows) for i in range(4)]
    result["base"] = base
    if stage in CASES:
        s.check_external(root/stage, stage, rows, result, live=live, raw=raw,
                         binary=binary, defer=defer)
    else:
        q8.verify_summary(root/stage, result, live)
    return result


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("root", type=Path)
    p.add_argument("stage", choices=STAGES)
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    p.add_argument("--reference", type=Path)
    p.add_argument("--defer-reference", action="store_true", help="preserve board checks while Cache is disconnected")
    a = p.parse_args()
    if a.run and (not a.raw or (a.stage in CASES and not (a.reference or a.defer_reference))):
        p.error("raw checks required, select a reference policy for new prompts")
    data = run(a.root, a.stage, live=a.run, raw=a.raw, binary=a.reference, defer=a.defer_reference)
    for k, r in data.get("results", {}).items():
        print(k, r["values"]["tps"], r["gain_pct"], r["wins"])
    if a.stage == "prepare":
        print(json.dumps(data))
    else:
        print(a.stage, data["chosen"], data["meta"]["predictions"], data["projections"])
