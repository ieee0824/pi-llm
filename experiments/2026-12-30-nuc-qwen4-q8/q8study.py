"""Whole-model Q8 study. A live stage requires --run. Replay its predecessors first."""
import argparse
from dataclasses import dataclass
import hashlib
import json
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
PREFILL = HERE.parent / "2026-12-29-nuc-qwen4-prefill"
DECODE = HERE.parent / "2026-12-30-nuc-qwen4-decode"
sys.path[:0] = [str(HERE), str(PREFILL)]
from batch import prior, sizes
from analyze import Replay, check_answer, replay_one
from bench import match, measure
from channel import VOCAB
from compare_reference import reference, render
from fetch import CACHE, DISK
from measure import CASES, ids_for, verify
from paired import HEADER, prefix, orders
from probes import COUNT, client, clock, hello, require
from score import decide, group, phase_cost, tag

STAGES = ("kernel", "input", "edge", "confirm", "recheck")
KERNELS = ("pfast", "vfast", "tfast", "ffast", "tvfast", "fvfast")
METHODS = ("pair4", "qkv4", "proj4")
BASE = ("pfast", "pair4")
PANEL = "2585591808 415"
HELD = {
    "circle": ("直径が8 cmの円の面積を、円周率をπとして求めてください。計算式と答えだけを返してください。",
        "c51f858faedb740b48b720bd69cce528dd95ee8ab9499b4a172141798690f5b3"),
    "first_item": ("Write only a Python function first_or_none(items) returning the first element of a list or None for an empty list.",
        "5e3168ac2c99a413a69e4f9a0b9e2e2a7b0f818399a9a9bbd9af3d9581953bb6"),
    "square8": ("一辺が7 cmの正方形の面積を、計算式と答えだけで示してください。",
        "13594d62e0c9b0c0e7fa53b9f104a6c84794929dce8533f444f5820254483762"),
    "is_positive": ("Write only a Python function positive(x) returning True if x is greater than zero and False otherwise.",
        "40dca0af9ec899bb2bf770465ad9af3cf770fcb04b10c492e962870bffc898fb"),
}
QUESTIONS = {"confirm": ("circle", "first_item"), "recheck": ("square8", "is_positive")}


def read_rows(path):
    return [json.loads(line) for line in (path / "runs.jsonl").read_text().splitlines()]


@dataclass(frozen=True)
class Trial:
    case: str
    config: tuple
    turn: int = 0
    cache: str = "off"

    @property
    def spec(self):
        return self.case, self.config[0], 4, self.turn == 0, self.turn


def configs_for(stage, chosen):
    if stage == "kernel":
        return [(name, "off") for name in KERNELS]
    kernel = chosen["kernel"]["selected"][0]
    if stage == "input":
        return [(kernel, method) for method in METHODS]
    method = chosen["input"]["selected"][1]
    if stage == "edge":
        return [(kernel, m) for m in METHODS]
    if stage == "recheck":
        require(chosen["confirm"]["recheck"], "no input-only retest indicated")
        return [BASE, BASE, ("pfast", method)]
    require(stage == "confirm", "unknown phase")
    return [BASE, (kernel, "pair4"), (kernel, method)]


def trials_for(stage, configs, cases):
    if stage in ("kernel", "input"):
        for turn, order in enumerate((configs, *orders(configs))):
            for conf in order:
                yield Trial("twice", conf, turn)
    elif stage == "edge":
        # Every new input projection on the prefix boundaries. The original
        # records include scalar anchors for the same exact token sequences.
        for conf in configs:
            for n in (15, 16, 17, 31, 32, 33):
                yield Trial(f"edge{n}", conf)
            yield Trial("long2032", conf)
    else:
        unique = list(dict.fromkeys(configs))
        for index, case in enumerate(cases):
            group = unique if not index else unique[::-1]
            ready = None
            for turn, order in enumerate((group, *orders(group))):
                for conf in order:
                    if ready != conf:
                        yield Trial("prime", conf, 0, "cold")
                        ready = conf
                    yield Trial(case, conf, turn, "hit")


def previous():
    known = prior()
    for root in (PREFILL / "results/edge", DECODE / "results/check"):
        for r in read_rows(root):
            if r["audit"]:
                match(known.setdefault(r["case"], r), r)
    require("prime" in known and len(known["long2032"]["input"]) == 2032, "anchors missing")
    require(len(known["twice"]["input"]) == 40 and known["twice"]["limit"] == 32,
            "changed development input")
    return known


def inputs_for(known, cases, held, saved=None, *, limit=32):
    inputs = {key: (r["input"], r["limit"]) for key, r in known.items()}
    if not cases:
        return inputs
    seen = {tuple(ids) for ids, _ in inputs.values()}
    # Freeze the pre-study exclusion set. Later measurements must not
    # disqualify an input when replaying an earlier experiment.
    old_folders = [*HERE.parent.glob("2026-12-29-nuc-qwen*"), DECODE,
                   HERE.parent / "2026-12-30-nuc-qwen4-context-limit"]
    for folder in old_folders:
        for log in folder.rglob("runs.jsonl"):
            seen.update(tuple(r["input"]) for r in map(json.loads, log.read_text().splitlines())
                        if "input" in r)
    for key in cases:
        prompt, digest = held[key]
        if saved is not None:
            tokens = next(r["input"] for r in saved if r["case"] == key)
        else:
            CASES[key] = (prompt, limit)
            tokens, _ = ids_for(key)
        require(tokens[:16] == HEADER and len(tokens) > 18 and tuple(tokens) not in seen,
                "duplicate or foreign prompt")
        require(hashlib.sha256(" ".join(map(str, tokens)).encode()).hexdigest() == digest,
                "held-out input changed")
        seen.add(tuple(tokens))
        inputs[key] = (tokens, limit)
    return inputs


def phase(q, r, replay):
    line = q.ask("Q4 PHASE")
    require(re.fullmatch(r"Q4 PHASE(?: [0-9]+){6}", line), "phase format")
    boundaries = list(map(int, line.split()[2:]))
    if replay:
        require(r["phase"] == boundaries, "phase capture")
    else:
        r["phase"] = boundaries
    return phase_cost(r)


def run_trial(q, trial, path, inputs, hz, row, first, raw):
    case, (_, method) = trial.case, trial.config
    ids, limit = inputs[case]
    skipped = 16 if trial.cache == "hit" else 0
    same_schedule = method in (*METHODS, "share4", "quad4", "both4", "mixq4", "mixb4", "mix4")
    twos, fours = sizes("pair4" if same_schedule else method, len(ids), skipped)
    extra = dict(method=method, skipped=skipped, cache=trial.cache, twos=twos, fours=fours)
    filename = path / (case + ".f32")
    if row is not None:
        r = row
        require((r["case"], r["mode"], r["width"], r["audit"], r["iteration"]) == trial.spec
                and all(r[k] == v for k, v in extra.items()) and r["hz"] == hz
                and (r["input"], r["limit"]) == (ids, limit), "unpaired question or order")
        check_answer(r)
        replay_one(q, r, prefill=method)
        if raw and case not in first:
            verify(r, filename.read_bytes())
    else:
        r, scores = measure(q, trial.spec, (ids, limit), hz, prefill=method)
        r.update(extra)
        if case not in first:
            with filename.open("xb") as file:
                file.write(scores)
        else:
            require(filename.read_bytes() == scores, "first entire vocabulary mismatch")
    costs = phase(q, r, row is not None)
    q.ask("Q4 PREFILL", f"Q4 PREFILL {method} {twos} {fours}")
    if row is None:
        print(f"first {r['first_s']:.4f}s, {r['tps'] or 0:.4f} tok/s, "
              f"Q8 {costs['all_q8_ms']:.4f} ms, post-first {costs['tail_q8_ms'] or 0:.4f}",
              flush=True)
    return r


def collect(q, path, trials, inputs, known, *, saved=None, raw=False, pack=False, setup=None, observe=None):
    replay = saved is not None
    if replay:
        require(len(saved) == len(trials), "trial count")
    before = hello(q, COUNT)
    q.ask("Q4 SMP", "Q4 SMP 2")
    q.ask("Q4 Q8", "Q4 Q8 1")
    if setup:
        setup(q)
    if pack:
        q.ask("Q4 PACK", "Q4 PACK " + PANEL)
        q.state()
    q.ask("Q4 PACKED", "Q4 PACKED " + PANEL)
    prefix(q, "CLEAR", False, False, False)
    hz = clock(q)
    ready = None
    first, audited = {}, set()
    rows = []
    for i, trial in enumerate(trials):
        if trial.cache == "cold":
            prefix(q, "CLEAR", False, False, False)
            prefix(q, "ON", True, False, False)
        elif trial.cache == "hit":
            require(ready == trial.config, "checkpoint mismatch")
        else:
            require(ready is None and trial.cache == "off", "prefix should be off")
        key = trial.case, trial.config, trial.cache
        if trial.turn:
            require(key in audited, "untested timing")
        if not replay:
            print(f"{i+1}/{len(trials)} {trial.case} {tag(trial.config)} "
                  f"{trial.cache} r{trial.turn}", flush=True)
        r = run_trial(q, trial, path, inputs, hz, saved[i] if replay else None, first, raw)
        if observe:
            observe(q, r, replay)
        if trial.cache == "cold":
            ready = trial.config
        prefix(q, "", trial.cache != "off", ready is not None, trial.cache == "hit")
        if trial.case in known:
            match(r, known[trial.case])
        match(r, first.setdefault(trial.case, r))
        if trial.turn == 0:
            audited.add(key)
        if not replay:
            with (path / "runs.jsonl").open("a") as output:
                print(json.dumps(r, separators=(",", ":"), allow_nan=False), file=output)
        rows.append(r)
    prefix(q, "CLEAR", False, False, False)
    q.ask("Q4 MODE pfast 4 0", "Q4 MODE pfast 4 0")
    q.ask("Q4 PREFILL", "Q4 PREFILL off 0 0")
    q.state()
    after = q.memory(COUNT)
    if replay:
        q.end()
    audited_rows = [r for r in rows if r["audit"]]
    meta = dict(hz=hz, before=before, after=after, requests=len(rows),
                predictions=sum(len(r["tokens"]) for r in rows),
                detailed=len(audited_rows),
                full_predictions=sum(len(r["tokens"]) for r in audited_rows),
                full_positions=sum(len(r["tokens"]) - 1 + len(r["input"]) for r in audited_rows))
    return rows, meta


def compare_mac(rows, cases, path, binary, raw):
    if not cases:
        return
    result = path / "reference.json"
    if binary:
        require(DISK.is_mount() and CACHE.stat().st_dev == DISK.stat().st_dev, "Cache missing")
        checks = {}
        for key in cases:
            r = next(r for r in rows if r["case"] == key and r["audit"])
            checks[key] = reference(r, binary, path)
            try:
                match(r, checks[key])
                require(checks[key]["logits"] == r["stats"]["logits"], "Mac full scores")
            except ValueError:
                # Retain evidence on the first discrepancy without creating
                # a passing reference or permitting another measurement.
                with (path / "reference-failed.json").open("x") as output:
                    print(json.dumps(checks, indent=2, ensure_ascii=False), file=output)
                raise
            checks[key]["text"] = render(r["tokens"]).decode("utf-8", errors="replace")
        with result.open("x") as output:
            print(json.dumps(checks, indent=2, ensure_ascii=False), file=output)
    checks = json.loads(result.read_text())
    require(set(checks) == set(cases), "reference coverage")
    for r in rows:
        if r["case"] == "prime":
            continue
        data = checks[r["case"]]
        match(r, data)
        if r["audit"]:
            require(data["logits"] == r["stats"]["logits"], "different Mac score digest")
            if raw:
                require(data["text"] == render(r["tokens"]).decode("utf-8", errors="replace"),
                        "reference text")


def execute(folder, trials, cases, held, pack, live, raw, binary, *,
            setup=None, observe=None, limit=32, control=None):
    known = previous()
    if control is not None:
        require(not cases and binary is None and control["case"] not in known
                and control["audit"] and all(t.case in ("prime", control["case"]) for t in trials),
                "unexpected regression control")
        known[control["case"]] = control
    if live:
        inputs = inputs_for(known, cases, held, limit=limit)
        folder.mkdir()
        with (folder / "wire.log").open("x") as f, client(120, f) as q:
            collect(q, folder, trials, inputs, known, pack=pack, setup=setup, observe=observe)
    saved = read_rows(folder)
    inputs = inputs_for(known, cases, held, None if raw else saved, limit=limit)
    rows, meta = collect(Replay(folder / "wire.log"), folder, trials, inputs, known, saved=saved,
                         raw=raw, pack=pack, setup=setup, observe=observe)
    compare_mac(rows, cases, folder, binary, raw)
    return rows, meta


def verify_summary(folder, result, create):
    # Selection keys are tuples during scheduling, arrays on disk.
    path = folder / "summary.json"
    expected = json.dumps(result, indent=2, allow_nan=False) + "\n"
    if create:
        with path.open("x") as out:
            out.write(expected)
    require(json.loads(path.read_text()) == json.loads(expected), "summary mismatch")


def stage_run(stage, chosen, root, *, live=False, raw=False, binary=None):
    cases = QUESTIONS.get(stage, ())
    configs = configs_for(stage, chosen)
    trials = list(trials_for(stage, configs, cases))
    folder = root / stage
    rows, meta = execute(folder, trials, cases, HELD, stage == "kernel", live, raw, binary)
    result = dict(meta=meta, **decide(stage, group(rows), configs))
    if stage == "edge":
        require(all(r["audit"] for r in rows) and
                all(len(r["tokens"]) == 17 for r in rows if r["case"] == "long2032"),
                "incomplete boundary check")
    verify_summary(folder, result, live or binary)
    return result


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("stage", choices=STAGES)
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    p.add_argument("--reference", type=Path, help="create the arm64 result for the target stage")
    args = p.parse_args()
    require((not args.reference or args.stage in QUESTIONS)
            and (not args.run or args.stage not in QUESTIONS or args.reference),
            "confirmation stage requires the pinned reference executable")
    chosen = {}
    for stage in STAGES:
        current = stage == args.stage
        result = stage_run(stage, chosen, args.root, live=current and args.run, raw=args.raw,
                           binary=args.reference if current else None)
        chosen[stage] = result
        print(stage, result.get("selected"), "recheck", result.get("recheck", False),
              "measured", result["meta"]["requests"], "full scores",
              result["meta"]["full_predictions"] * VOCAB, flush=True)
        if current:
            break


if __name__ == "__main__":
    main()
