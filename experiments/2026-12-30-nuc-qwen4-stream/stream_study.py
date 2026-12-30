"""Whole-model lossless layout study. Each live stage is opt-in, ordered and local."""
import argparse
import json
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE), str(HERE.parent / "2026-12-30-nuc-qwen4-decode10")]
import prepare
import decode_study as d
from decode_study import q8, require, terminal, METHOD

BASE = "x-tvfast"
MODES = (d.BASE, BASE, *terminal.STREAM_PLANS, *terminal.DENSE_PLANS)
CASES = json.loads((HERE / "questions.json").read_text())
STAGES = ("develop", "edge", "dedup", "long2032", *CASES)


def verify_counts(r, counts):
    require(len(counts) == 4 and all(type(n) is int and n >= 0 for n in counts),
            "invalid projection counters")
    router, expert, dense = terminal.layouts(r["mode"])
    predictions = len(r["tokens"])
    actual = len(r["input"]) - r["skipped"] + predictions - 1
    scalar = actual - 2*r["twos"] - 4*r["fours"]
    # One projection per layer for the router, three per selected expert in
    # non-batched layers. In mix4 the 80 HC matrices share batched positions,
    # beta/alpha uses single vectors everywhere, and the head runs per answer.
    require(r["method"] == METHOD and actual >= scalar >= predictions, "batch projection scope")
    expected = [960*scalar if expert else 0, 40*actual if router else 0,
                (30*actual + 80*scalar + 2*predictions) if dense else 0]
    require([*counts[:2], sum(counts[2:])] == expected,
            f'projection counts {counts} vs {expected} in {r["mode"]}')


def observe(q, r, replay):
    d.observe(q, r, replay)
    line = q.ask("Q4 STREAM LAST")
    require(re.fullmatch(r"Q4 STREAM LAST(?: [0-9]+){4}", line), "projection reply")
    counts = list(map(int, line.split()[3:]))
    verify_counts(r, counts)
    if replay:
        require(r["stream"] == counts, "projection capture")
    else:
        r["stream"] = counts
        if counts[-1]:
            print("BF16 outside range, exact fallback", counts[-1], flush=True)


def control(key):
    stage = "develop" if key == d.DEV else key
    data = q8.read_rows(d.HERE / "results" / stage)
    audits = [r for r in data if r["case"] == key and r["audit"]]
    reference, = [r for r in audits if r["mode"] == BASE]
    require(len(audits) >= 2, "missing audited anchor")
    for r in audits:
        q8.match(reference, r)
    return reference


def questions(known, stage, saved=None):
    if stage == "edge":
        return d.questions(known, stage)
    if stage not in CASES:
        key = d.DEV if stage == "develop" else stage
        known[key] = control(key)
        return {k: (r["input"], r["limit"]) for k, r in known.items()}
    # Freeze exclusions at the end of n. The development stage also
    # contains ID sequences from dedup with a shorter prediction budget.
    prior = (d.HERE / "prior_runs.txt").read_text().splitlines()
    new = [d.HERE/"results"/s/"runs.jsonl" for s in d.STAGES]
    seen = {tuple(r["input"]) for path in [*(HERE.parent/name for name in prior), *new]
            for r in map(json.loads, path.read_text().splitlines()) if "input" in r}
    require(len(prior) == 48 and len(seen) == 40, "missing pre-stream prompts")
    inputs = q8.inputs_for(known, [stage], CASES, saved, limit=128)
    require(tuple(inputs[stage][0]) not in seen, "already used input")
    return inputs


def schedule(stage, chosen, *, modes=MODES, base=BASE):
    if stage == "edge":
        yield from d.schedule(stage, chosen)
        return
    modes = modes if stage == "develop" else (base, chosen)
    orders = d.orders(modes)
    if stage == "long2032":
        orders = orders[:1]
    ready = None
    for turn, order in enumerate(orders):
        for mode in order:
            cfg = mode, METHOD
            if ready != cfg:
                yield q8.Trial("prime", cfg, 0, "cold")
                ready = cfg
            yield q8.Trial(d.DEV if stage == "develop" else stage, cfg, turn, "hit")


def select(results):
    eligible = [k for k in MODES[2:] if results[k]["improved"]]
    if not eligible:
        return BASE
    speed = {k: results[k]["values"]["tps"]["median"] for k in eligible}
    cutoff = 0.999 * max(speed.values())
    return min((k for k in eligible if speed[k] >= cutoff),
               key=lambda k: sum(terminal.layouts(k)))


def gather(root, stage, trials, live, raw, *, inputs_for=questions, setup=prepare.ready,
           observer=observe):
    path = root / stage
    trials = list(trials)
    kwargs = dict(setup=setup, observe=observer)
    if live:
        known = q8.previous()
        inputs = inputs_for(known, stage)
        path.mkdir()
        with (path/"wire.log").open("x") as f, q8.client(180, f) as q:
            q8.collect(q, path, trials, inputs, known, **kwargs)
    saved = q8.read_rows(path)
    known = q8.previous()
    inputs = inputs_for(known, stage, None if raw else saved)
    return q8.collect(q8.Replay(path/"wire.log"), path, trials, inputs, known,
                      saved=saved, raw=raw, **kwargs)


def comparison_base(base, chosen):
    # With no eligible challenger, repeat the incumbent on fresh cases
    # against the preceding control. Never time a mode against itself.
    if chosen != base:
        return base
    return BASE if base != BASE else d.BASE


def summarize(rows, meta, stage, chosen):
    if stage in ("edge", "long2032"):
        require(all(r["audit"] for r in rows), "unverified boundary")
        if stage == "long2032":
            main = [r for r in rows if r["case"] == stage]
            require(len(main) == 2 and all(len(r["input"])+len(r["tokens"])-1 == 2048
                                          for r in main), "missing last position")
        result = dict(stage=stage, meta=meta, chosen=chosen,
                      peak_us=max(d.metrics(r)["peak_us"] for r in rows))
    else:
        base = comparison_base(BASE, chosen)
        modes = MODES if stage == "develop" else (base, chosen)
        result = d.summarize(rows, meta, stage, modes, base=base)
        result["chosen"] = chosen or select(result["results"])
    result["base"] = comparison_base(BASE, chosen)
    result["projections"] = [sum(r["stream"][i] for r in rows) for i in range(4)]
    return result


def check_external(path, stage, rows, data, *, live, raw, binary, defer=False):
    """Never manufacture a Mac result. Preserve the original on-board trials.

    An explicit deferred check also recovers a completed, detached board run
    that stopped before its raw replay. The caller has just replayed the full
    wire and checked the IDs, profile, scores, routes and raw first logits.
    """
    board = path/"on-device"
    marker = path/"reference-deferred.json"
    pending = dict(stage=stage, status="deferred", reason="Cache disconnected")
    if defer:
        require(raw and binary is None and not marker.exists(), "unexpected deferred check")
        require(not q8.DISK.is_mount(), "use the external reference when Cache is mounted")
        require(not any((path/file).exists() for file in
                        ("reference-failed.json", "reference.json", "summary.json")),
                "a reference already exists")
    if live or defer:
        board.mkdir(exist_ok=True)
    create = (live or defer) and not (board/"summary.json").exists()
    q8.verify_summary(board, data, create)
    if defer:
        with marker.open("x") as f:
            json.dump(pending, f, indent=2)
            f.write("\n")
    if marker.exists():
        require(json.loads(marker.read_text()) == pending, "wrong deferred stage")
        require(not (path/"reference-failed.json").exists(), "failed external verification")
        if not binary and not (path/"reference.json").exists():
            require(not (path/"summary.json").exists(), "missing completed reference")
            data["reference"] = "deferred"
            return
    if not live and binary:
        require(raw and marker.is_file(), "only resume explicitly deferred checks")
        require(not (path/"summary.json").exists() and not (path/"reference.json").exists(),
                "do not repeat a finished check")
    q8.compare_mac(rows, [stage], path, binary, raw)
    data["reference"] = "matched"
    q8.verify_summary(path, data, live or bool(binary))


def run(root, stage, *, live=False, raw=False, binary=None, defer=False):
    require(stage in STAGES and len(set(MODES)) == 15, "stream scope")
    require(not (defer or binary) or (stage in CASES and raw and not (defer and binary)),
            "unexpected external check")
    require(not live or stage not in CASES or binary or defer, "choose an external check policy")
    prepare.run(root)
    chosen = None
    if stage != "develop":
        chosen = run(root, "develop", raw=raw)["chosen"]
        require(chosen in MODES[1:], "invalid selected mode")
    trials = schedule(stage, chosen, base=comparison_base(BASE, chosen))
    rows, meta = gather(root, stage, trials, live, raw)
    data = summarize(rows, meta, stage, chosen)
    if stage in CASES:
        check_external(root/stage, stage, rows, data, live=live, raw=raw,
                         binary=binary, defer=defer)
    else:
        q8.verify_summary(root/stage, data, live)
    return data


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
    print(a.stage, data["chosen"], data["meta"]["predictions"], data["projections"])
