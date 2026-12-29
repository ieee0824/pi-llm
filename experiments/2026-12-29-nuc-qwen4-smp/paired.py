"""Paired single-client follow-ups. All protocol frames can be replayed offline.

Use the CLI's --run only on the matching, fully resident direct-cable guest.
The default is local replay. First-score files remain under build/.
"""
import argparse
from collections import defaultdict
from dataclasses import dataclass
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from analyze import Replay, check_answer, pair, profile, read_stage, replay_one, spread
from bench import measure, originals, match, clear_template
from compare_reference import reference, render
from probes import COUNT, client, clock, hello, require, MODES
from measure import CASES, ids_for, verify

HEADER = [248045, 8678, 198, 24342, 286, 4879, 369, 716, 310, 974, 13, 248046, 198, 248045, 846, 198]
SNAP = 66_813_952
SEEDED = {"pfast": "sfast", "p8fast": "s8fast", "rfast": "srfast"}
FINAL = {
    "seed-confirm": {
        "week": ("一週間は何日ですか。数字のみで答えてください。", 32),
        "area": ("Return only Python code for a function area(w, h) that returns the area of a rectangle.", 32),
    },
    "prefix-confirm": {
        "currency": ("日本の通貨の単位を一語で答えてください。", 32),
        "square": ("Return only Python code for a function square(x) that returns x squared.", 32),
    },
}
STAGES = ("tie", "warm", "seed", "seed-confirm", "prefix", "prefix-confirm")


@dataclass(frozen=True)
class Trial:
    case: str
    plan: str
    arm: str
    audit: bool = True
    iteration: int = 0
    toggle: str = ""
    hit: bool = False
    width: int = 4

    def spec(self):
        return self.case, self.plan, self.width, self.audit, self.iteration


def prompt_set(stage, known, saved=None):
    out = {k: (v["input"], v["limit"]) for k, v in known.items()}
    require(out["twice"][0][:16] == HEADER, "unexpected template")
    # Only the last header ID differs. A partial match cannot be reused.
    out["near"] = (HEADER[:-1] + [199, 123], 2)
    out["short"] = (HEADER[:], 1)
    if stage in FINAL:
        logs = [HERE / "results" / phase / "runs.jsonl" for phase in ("long", "confirm")]
        if stage == "prefix-confirm":
            compute = HERE.parent / "2026-12-29-nuc-qwen4-compute"
            logs.append(compute / "results" / "seed-confirm" / "runs.jsonl")
        previous = {tuple(json.loads(row)["input"]) for p in logs for row in p.read_text().splitlines()}
        for key, (text, limit) in FINAL[stage].items():
            if saved is None:
                CASES[key] = (text, limit)
                value = ids_for(key)
            else:
                value = (next(r["input"] for r in saved if r["case"] == key), limit)
            require(value[0][:16] == HEADER and len(value[0]) > 16, "different template")
            require(tuple(value[0]) not in previous and
                    all(value[0] != ids for ids, _ in out.values()), "repeated prompt")
            out[key] = value
    return out


def orders(group):
    half = len(group) // 2
    rot = group[half:] + group[:half]
    return group, group[::-1], rot, rot[::-1]


def plan(stage, modes):
    require(modes and all(m in MODES and m != "base" for m in modes)
            and len(set(modes)) == len(modes), "invalid plans")
    if stage == "warm":
        yield Trial("single", "base", "warm", width=1)
    elif stage in ("seed", "seed-confirm", "tie"):
        require(len(modes) >= 2, "comparison requires multiple plans")
        if stage == "seed-confirm":
            require(len(modes) == 2 and SEEDED.get(modes[0]) == modes[1], "confirmation requires a pair")
        for j, case in enumerate(FINAL.get(stage, ("twice",))):
            sequence = modes[::-1] if j else modes
            for mode in sequence:
                yield Trial(case, mode, mode)
            repeats = 2 if stage == "tie" else 1
            for i, group in enumerate(orders(sequence) * repeats, 1):
                for mode in group:
                    yield Trial(case, mode, mode, False, i)
    else:
        require(len(modes) == 1, "one plan for template tests")
        mode = modes[0]
        if stage == "prefix":
            # Test an audited hit from a non-audited cold call, including
            # after a failed match and after an unrelated mode ran.
            yield Trial("twice", mode, "off", toggle="OFF")
            yield Trial("twice", mode, "cold", False, toggle="ON")
            yield Trial("twice", mode, "hit", hit=True)
            for key in ("near", "short"):
                yield Trial(key, mode, "off", toggle="OFF")
                yield Trial(key, mode, "miss", toggle="ON")
            other = "experts" if mode != "experts" else "fast"
            yield Trial("twice", other, "other")
            yield Trial("twice", mode, "hit", hit=True)
            yield Trial("twice", mode, "rebuild", toggle="CLEAR ON")
            yield Trial("twice", mode, "hit", hit=True)
        for j, key in enumerate(FINAL.get(stage, ("twice",))):
            seq = ("off", "hit") if not j else ("hit", "off")
            if stage in FINAL:
                for variant in seq:
                    hit = variant == "hit"
                    yield Trial(key, mode, variant, toggle="ON" if hit else "OFF", hit=hit)
            for i, group in enumerate(orders(seq), 1):
                for variant in group:
                    hit = variant == "hit"
                    yield Trial(key, mode, variant, False, i, "ON" if hit else "OFF", hit)

def prefix(q, cmd, enabled, ready, hit):
    line = f"Q4 PREFIX {int(enabled)} {int(ready)} {16 if hit else 0} {SNAP if ready else 0}"
    q.ask("Q4 PREFIX" + (" " + cmd if cmd else ""), line)


def collect(q, path, stage, modes, replay=False, raw=False, *, live_inputs=None):
    known = originals()
    # The initial CPU run in #46 predates route tracing. Anchor each
    # repeated input to the audited SMP guest as well as that first run.
    old, _ = read_stage(HERE / "preliminary" / "check", "check")
    for r in old:
        match(known[r["case"]], r)
        if r["audit"]:
            known[r["case"]] = r
    items = list(plan(stage, modes))
    lines = path / "runs.jsonl"
    rows = [json.loads(s) for s in lines.read_text().splitlines()] if replay else []
    require(not replay or len(rows) == len(items), "request count")
    prompts = live_inputs if live_inputs is not None else prompt_set(
        stage, known, rows if replay and not raw else None)
    mem = hello(q, COUNT)
    hz = clock(q)
    enabled = ready = hit = stage == "prefix-confirm"
    controls = stage != "tie"
    if not controls:
        clear_template(q)
    else:
        if stage == "prefix":
            prefix(q, "CLEAR", False, False, False)
        prefix(q, "", enabled, ready, hit)
    first = {}
    audited = {}
    for i, trial in enumerate(items):
        case = trial.case
        for cmd in trial.toggle.split():
            if cmd == "CLEAR":
                ready = hit = False
            enabled = cmd == "ON"
            prefix(q, cmd, enabled, ready, hit)
        prompt = prompts[case]
        fn = path / (case + ".f32")
        if replay:
            r = rows[i]
            require((r["case"], r["mode"], r["width"], r["audit"], r["iteration"]) == trial.spec()
                    and r["arm"] == trial.arm and r["skipped"] == (16 if trial.hit else 0)
                    and r["hz"] == hz and (r["input"], r["limit"]) == prompt, "schedule")
            check_answer(r)
            replay_one(q, r)
            if case not in first and raw:
                verify(r, fn.read_bytes())
        else:
            print(f"{i+1}/{len(items)} {case} {trial.plan} {trial.arm} r{trial.iteration}", flush=True)
            r, scores = measure(q, trial.spec(), prompt, hz)
            r.update(arm=trial.arm, skipped=16 if trial.hit else 0)
            rows.append(r)
            if case in first:
                require(fn.read_bytes() == scores, "first score bytes")
            else:
                with fn.open("xb") as f:
                    f.write(scores)
            with lines.open("a") as f:
                print(json.dumps(r, separators=(",", ":"), allow_nan=False), file=f)
            print("ok", round(r["first_s"], 4), round(r["tps"] or 0, 4), round(r["total_s"], 4), flush=True)
        if trial.arm in ("cold", "rebuild"):
            ready = True
        hit = trial.hit
        if controls:
            prefix(q, "", enabled, ready, hit)
        if case in known:
            match(r, known[case])
        match(r, first.setdefault(case, r))
        if trial.audit:
            match(r, audited.setdefault(case, r))
        if trial.hit:
            require(enabled and ready, "unexpected hit")
    if stage.startswith("prefix"):
        prefix(q, "ON", True, True, hit)
        for r in rows:
            if r["skipped"]:
                usual = next(x for x in rows if x["case"] == r["case"] and x["arm"] == "off")
                # Projection and stopping behaviour are identical. Fewer
                # dispatcher jobs prove that the prefix was not recomputed.
                require(r["stats"]["jobs"] < usual["stats"]["jobs"] and r["calls"] < usual["calls"],
                        "cached request did not reduce work")
    q.state()
    end = q.memory(COUNT)
    if replay:
        q.end()
    require(set(first) == set(audited), "missing audited prompt")
    covered = {(r["case"], r["mode"], r["width"], r["skipped"]) for r in rows if r["audit"]}
    for r in rows:
        require((r["case"], r["mode"], r["width"], r["skipped"]) in covered,
                "no matching audited configuration")
    return rows, dict(before=mem, after=end, n=len(rows), hz=hz,
                      predictions=sum(len(r["tokens"]) for r in rows),
                      audited_predictions=sum(len(r["tokens"]) for r in rows if r["audit"]),
                      audited_positions=sum(len(r["input"])+len(r["tokens"])-1 for r in rows if r["audit"]))


def summarize(rows):
    samples = defaultdict(lambda: defaultdict(list))
    for r in rows:
        if r["iteration"]:
            samples[r["case"]][r["arm"]].append(r)
    result = {}
    for case, by_arm in samples.items():
        data = {}
        for name, group in by_arm.items():
            info = {k: spread([r[k] for r in group])
                    for k in ("first_s", "total_s", "tps", "predictions_per_s")}
            # profile() has a logical position denominator. Do not use
            # that denominator for timings after prefix reuse.
            if not any(r["skipped"] for r in group):
                info["q8_ms"] = spread([profile(r)["q8"] for r in group])
            info["jobs"] = spread([r["stats"]["jobs"] for r in group])
            info["until_last_s"] = spread([r["received_s"][-1] for r in group])
            info["completion_ms"] = spread([1000*(r["total_s"]-r["received_s"][-1])
                                            for r in group])
            data[name] = info
        comparisons = {}
        for a in by_arm:
            for b in by_arm:
                if a != b and (b == "hit" or b == SEEDED.get(a)):
                    comparisons[f"{a}/{b}"] = pair(by_arm[a], by_arm[b])
        result[case] = dict(timing=data, comparisons=comparisons)
    return result

def compare(rows, binary, out, stage):
    require(stage in FINAL, "reference only for confirmation")
    out.mkdir()
    results = {}
    for case in FINAL[stage]:
        r = next(x for x in rows if x["case"] == case and x["audit"])
        ref = reference(r, binary, out)
        match(r, ref)
        require(ref["logits"] == r["stats"]["logits"], "Mac all logits")
        results[case] = dict(reference=ref, text=render(ref["tokens"]).decode("utf-8", errors="replace"))
    (out / "result.json").write_text(json.dumps(results, ensure_ascii=False, indent=2) + "\n")
    print("Q4_REFERENCE_OK", stage)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage", choices=STAGES)
    p.add_argument("out", type=Path)
    p.add_argument("modes", nargs="+", choices=MODES[1:])
    g = p.add_mutually_exclusive_group()
    g.add_argument("--run", action="store_true")
    g.add_argument("--reference", type=Path)
    g.add_argument("--check-reference", type=Path)
    p.add_argument("--raw", action="store_true")
    a = p.parse_args()
    list(plan(a.stage, a.modes))
    if a.run:
        live_inputs = prompt_set(a.stage, originals())
        a.out.mkdir()
        with (a.out / "wire.log").open("x") as f, client(120, f) as q:
            collect(q, a.out, a.stage, a.modes, live_inputs=live_inputs)
        print("Q4_TRIAL_OK", a.stage, flush=True)
        return
    rows, info = collect(Replay(a.out / "wire.log"), a.out, a.stage, a.modes, True, a.raw)
    if a.reference:
        return compare(rows, a.reference, a.out.with_name("ref-" + a.stage), a.stage)
    if a.check_reference:
        require(a.stage in FINAL, "confirmation only")
        mac = json.loads(a.check_reference.read_text())
        require(set(mac) == set(FINAL[a.stage]), "Mac cases")
        for r in rows:
            entry = mac[r["case"]]["reference"]
            match(r, entry)
            if r["audit"]:
                require(entry["logits"] == r["stats"]["logits"], "Mac vocabulary")
                if a.raw:
                    require(render(entry["tokens"]).decode("utf-8", errors="replace") ==
                            mac[r["case"]]["text"], "different rendered text")
    info["by_case"] = summarize(rows)
    if a.stage == "prefix":
        first = next(r for r in rows if r["arm"] == "cold")
        off = rows[0]
        info["cold"] = dict(first_s=first["first_s"], total_s=first["total_s"],
                            free_delta=off["memory"]["free_bytes"]-first["memory"]["free_bytes"])
        info["jobs_saved"] = off["stats"]["jobs"] - next(
            r["stats"]["jobs"] for r in rows if r["case"] == "twice" and r["skipped"])
    print(json.dumps(info, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
