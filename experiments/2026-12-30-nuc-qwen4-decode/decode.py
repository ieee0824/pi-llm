"""Measure post-first-token latency near the context limit. Replay by default."""
import argparse
import json
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
PREFILL = HERE.parent / "2026-12-29-nuc-qwen4-prefill"
sys.path.insert(0, str(PREFILL))
from batch import Trial, prior, sizes
from analyze import Replay, check_answer, replay_one, spread
from bench import match, measure
from compare_reference import reference
from fetch import CACHE, DISK
from measure import verify
from paired import HEADER, prefix
from probes import COUNT, client, clock, hello, require

SHORT, LONG = "short40", "long2032"
CASES = (SHORT, LONG)
LIMIT = 17
METHOD = "pair4"
MODE = "pfast"


def prompts():
    short = prior()["twice"]["input"]
    require(len(short) == 40 and short[:16] == HEADER, "short input changed")
    long = HEADER + (short[16:33] * 118)[:1992] + short[16:]
    require(len(long) + LIMIT - 1 == 2048, "incorrect final position")
    earlier = HERE.parent / "2026-12-30-nuc-qwen4-context-limit/results/limit/runs.jsonl"
    seen = [json.loads(line)["input"] for line in earlier.read_text().splitlines()]
    require({len(ids) for ids in seen} == {40, 256, 2048} and short in seen
            and long not in seen, "earlier context anchors")
    return {SHORT: (short, LIMIT), LONG: (long, LIMIT), "prime": (HEADER + [123], 1)}


def mac(binary, folder):
    require(DISK.is_mount() and CACHE.stat().st_dev == DISK.stat().st_dev, "Cache missing")
    inputs = prompts()
    folder.mkdir()
    data = {}
    for key in CASES:
        ids, limit = inputs[key]
        data[key] = reference(dict(case=key, limit=limit, input=ids), binary, folder)
    (folder / "result.json").write_text(json.dumps(data, indent=2) + "\n")
    print("Q4_REFERENCE_OK decode", flush=True)


def schedule(stage):
    if stage == "check":
        return [Trial(k, "off") for k in CASES] + [Trial("prime", METHOD, "cold")] + [
            Trial(k, METHOD, "hit") for k in CASES]
    require(stage == "time", "unknown stage")
    return [Trial(key, METHOD, "hit", i)
            for i, order in enumerate((CASES, CASES[::-1], CASES[::-1], CASES), 1)
            for key in order]


def anchors():
    # The original short decode terminated at 17 even with a higher limit.
    old = prior()["twice"]
    require(old["eog"] and len(old["tokens"]) == LIMIT, "changed short generation")
    log = PREFILL / "results/confirm/runs.jsonl"
    prime = next(r for r in map(json.loads, log.read_text().splitlines())
                 if r["case"] == "prime" and r["audit"] and r["method"] == METHOD)
    return {SHORT: dict(old, case=SHORT, limit=LIMIT), "prime": prime}


def collect(q, path, stage, *, control=None, replay=False, raw=False):
    trials = schedule(stage)
    inputs = prompts()
    lines = path / "runs.jsonl"
    rows = [json.loads(s) for s in lines.read_text().splitlines()] if replay else []
    require(not replay or len(rows) == len(trials), "unexpected trial count")
    if stage == "time":
        require(control and set(control) == set(CASES), "missing verified comparisons")
    before = hello(q, COUNT)
    hz = clock(q)
    q.ask("Q4 SMP", "Q4 SMP 2")
    q.ask("Q4 PACKED", "Q4 PACKED 2585591808 415")
    if stage == "check":
        prefix(q, "CLEAR", False, False, False)
    else:
        prefix(q, "", True, True, True)
    seen = {}
    known = anchors()
    for i, trial in enumerate(trials):
        if trial.cache == "cold":
            prefix(q, "ON", True, False, False)
        key, method = trial.case, trial.method
        ids, limit = inputs[key]
        skip = 16 if trial.cache == "hit" else 0
        two, four = sizes(method, len(ids), skip)
        extra = dict(method=method, cache=trial.cache, skipped=skip, twos=two, fours=four)
        score_file = path / (key + ".f32")
        spec = trial.spec(MODE)
        if replay:
            r = rows[i]
            require((r["case"], r["mode"], r["width"], r["audit"], r["iteration"]) == spec
                    and all(r[k] == v for k, v in extra.items()) and r["hz"] == hz
                    and (r["input"], r["limit"]) == (ids, limit), "unexpected schedule")
            check_answer(r)
            replay_one(q, r, prefill=method)
            if raw and key not in seen:
                verify(r, score_file.read_bytes())
        else:
            print(f"{i+1}/{len(trials)} {key} {method} {trial.cache} r{trial.iteration}", flush=True)
            r, scores = measure(q, spec, (ids, limit), hz, prefill=method)
            r.update(extra)
            if key in seen:
                require(score_file.read_bytes() == scores, "different first scores")
            else:
                with score_file.open("xb") as f:
                    f.write(scores)
            with lines.open("a") as f:
                print(json.dumps(r, separators=(",", ":"), allow_nan=False), file=f)
            rows.append(r)
            print("ok", round(r["first_s"], 4), len(r["tokens"]), r["sha256"], flush=True)
        q.ask("Q4 PREFILL", f"Q4 PREFILL {method} {two} {four}")
        prefix(q, "", trial.cache != "off", trial.cache != "off", bool(skip))
        if key in known:
            match(r, known[key])
        if control is not None:
            match(r, control[key])
            if (raw or not replay) and key not in seen:
                require(score_file.read_bytes() == (path.parent / "check" / score_file.name).read_bytes(),
                        "different first score bytes from detailed run")
        match(r, seen.setdefault(key, r))
    cmd = f"Q4 MODE {MODE} 4 0"
    q.ask(cmd, cmd)
    q.ask(f"Q4 PREFILL {METHOD}", f"Q4 PREFILL {METHOD} 0 0")
    prefix(q, "", True, True, True)
    q.state()
    after = q.memory(COUNT)
    if replay:
        q.end()
    return rows, dict(before=before, after=after, hz=hz, n=len(rows),
                      predictions=sum(len(r["tokens"]) for r in rows),
                      audited_predictions=sum(len(r["tokens"]) for r in rows if r["audit"]),
                      audited_positions=sum(len(r["input"]) + len(r["tokens"]) - 1
                                            for r in rows if r["audit"]))


def compare(rows, ref):
    data = json.loads(ref.read_text())
    require(set(data) == set(CASES), "incorrect reference coverage")
    for row in rows:
        key = row["case"]
        if key == "prime":
            continue
        match(row, data[key])
        if row["audit"]:
            require(row["stats"]["logits"] == data[key]["logits"], "different vocabulary digest")


def replay_stage(path, stage, raw, control=None):
    return collect(Replay(path / "wire.log"), path, stage, control=control, replay=True, raw=raw)


def verified(folder, raw):
    rows, _ = replay_stage(folder / "check", "check", raw)
    compare(rows, folder / "ref/result.json")
    return {r["case"]: r for r in rows if r["cache"] == "hit"}


def run(path, stage, control):
    from followup import run as decisions
    config = decisions("prefill")
    require(config["mode"] == MODE and config["prefill"] == METHOD and config["reuse"],
            "different from verified settings")
    prompts()
    anchors()
    path.mkdir()
    with (path / "wire.log").open("x") as log, client(150, log) as q:
        collect(q, path, stage, control=control)
    print("Q4_DECODE_OK", stage)


def interval_ms(r):
    times = r["received_s"]
    if len(times) < 2:
        return None
    return 1000 * (times[-1] - times[0]) / (len(times) - 1)


def classify(differences, minimum):
    require(len(differences) == 4, "incomplete pairs")
    if minimum < 8:
        return "insufficient"
    change = median(differences)
    if change <= 0:
        return "opposite_or_zero"
    if change < 5 or change > 20:
        return "outside_range"
    if sum(t > 0 for t in differences) < 3:
        return "inconsistent"
    return "supported"


def summarize(rows):
    by_case = {}
    for key in CASES:
        reps = [r for r in rows if r["case"] == key]
        require([r["iteration"] for r in reps] == [1, 2, 3, 4], "missing repetitions")
        times = list(map(interval_ms, reps))
        info = {k: spread([r[k] for r in reps])
                for k in ("first_s", "tps", "predictions_per_s", "total_s")}
        info.update(ms=spread(times), ms_each=times, intervals=len(reps[0]["tokens"]) - 1,
                    eog=reps[0]["eog"], visible=reps[0]["visible"])
        by_case[key] = info
    differences = [b - a if a is not None and b is not None else None
                   for a, b in zip(by_case[SHORT]["ms_each"], by_case[LONG]["ms_each"], strict=True)]
    minimum = min(v["intervals"] for v in by_case.values())
    return dict(cases=by_case, differences_ms=differences, decision=classify(differences, minimum),
                median_difference_ms=median(differences) if minimum else None,
                slower_pairs=sum(t > 0 for t in differences) if minimum else None)


def main():
    cli = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    cli.add_argument("stage", choices=("ref", "check", "time"))
    cli.add_argument("out", type=Path)
    cli.add_argument("--raw", action="store_true")
    actions = cli.add_mutually_exclusive_group()
    actions.add_argument("--reference", type=Path)
    actions.add_argument("--run", action="store_true")
    actions.add_argument("--check-reference", action="store_true")
    args = cli.parse_args()
    require(bool(args.reference) == (args.stage == "ref"), "use --reference BINARY with ref only")
    if args.reference:
        return mac(args.reference, args.out)
    folder = args.out.parent
    control = verified(folder, args.raw or args.run) if args.stage == "time" else None
    if args.run:
        return run(args.out, args.stage, control)
    rows, data = replay_stage(args.out, args.stage, args.raw, control)
    if args.check_reference or control is not None:
        compare(rows, folder / "ref/result.json")
        data["reference_checked"] = True
    if control is not None:
        data.update(summarize(rows))
    print(json.dumps(data, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
