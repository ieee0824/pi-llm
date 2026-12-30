"""Paired, single-client CPU comparisons on a fully resident Qwen4 guest.

Each output directory is new. Raw first logits stay in the build directory.
Full-model execution is never retried after an unexpected response.
"""
import argparse
import hashlib
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from probes import COUNT, MODES, client, clock, hello, stats
from channel import valid_question
from terminal import SINGLE_PLANS
from layout import REVISION, require
from measure import CASES, ids_for, timing, verify

OLD = HERE.parent / "2026-12-29-nuc-qwen-moe" / "report.json"
UNSEEN = {
    "spring": ("日本の春の花を三つ、読点で区切って答えてください。", 48),
    "clamp": ("Write a Python function clamp(x, lo, hi) that returns x constrained "
              "to the inclusive interval. Code only.", 48),
}
BASE = ("base", 1)
FULL = ("experts", 4)
WITHOUT = ("no-kv", 4)
CONFIGS = (BASE, ("rows", 2), ("rows", 4), ("cached", 4), ("dense", 4),
           ("swap", 4), ("gdn", 4), ("kv", 4), ("quant", 4), FULL,
           ("experts", 1), ("experts", 2), WITHOUT, ("no-gdn", 4))
PANELS = (FULL, ("p8", 4), ("p16", 4), ("pall", 4), ("quant", 4), ("prows", 4))
GATES = (FULL, ("hc",4), ("silu",4), ("gates",4), ("fast",4), ("pall",4),
         ("pgates",4), ("pfast",4), ("p8fast",4), ("p16fast",4), ("rfast",4))
HELD = ("confirm", "serving")
SELECTED = ("scale", "long-final", *HELD)
STAGES = ("check", "equiv", "speed", "long", "panels", "gates", *SELECTED)
# These fields are compared across images and also across measured and audited runs.
IDENTITY = ("revision", "case", "input", "limit", "tokens", "eog", "sha256")


def originals():
    data = json.loads(OLD.read_text())
    require(data["revision"] == REVISION, "wrong baseline model")
    answers = {}
    for key in ("single", "next", "math", "capital", "twice"):
        entry = data["cases"][key]
        r = entry["nuc"][0]
        require(r["case"] == key and r["revision"] == REVISION, "wrong question")
        match(r, entry["ref"])
        answers[key] = r
    return answers


def match(left, right):
    for field in IDENTITY:
        require(left[field] == right[field], f"prediction discrepancy in {field}")
    if left.get("audit") and right.get("audit"):
        for field in ("routes", "logits"):
            require(left["stats"][field] == right["stats"][field], f"different {field}")


def questions(stage, known):
    if stage in HELD:
        CASES.update(UNSEEN)
        return {key: ids_for(key) for key in UNSEEN}
    if stage in ("long", "long-final"):
        ids = known["twice"]["input"]
        require(len(ids) == 40, "twice length")
        return {"long": (ids[:16] + (ids[16:33] * 13)[:216] + ids[16:], 8)}
    keys = known if stage == "check" else ("twice",)
    return {key: (known[key]["input"], known[key]["limit"]) for key in keys}


def schedule(stage, winner="experts"):
    """Yield case, mode, width, audit, round. Round zero is never timed."""
    if stage in SELECTED:
        require(winner in MODES and winner != "base", "invalid chosen plan")
    if stage == "check":
        for case in ("single", "next", "math", "capital", "twice"):
            for config in CONFIGS if case == "next" else (BASE, FULL):
                yield case, *config, True, 0
    elif stage == "equiv":
        for c in CONFIGS:
            yield "twice", *c, True, 0
    elif stage in ("speed", "panels", "gates", "scale"):
        group = CONFIGS
        if stage == "panels":
            group = PANELS
        elif stage == "gates":
            group = GATES
        elif stage == "scale":
            group = (BASE,) + tuple((winner, width) for width in (1, 2, 4))
        if stage != "speed":
            for c in (group if BASE in group else (BASE, *group)):
                yield "twice", *c, True, 0
        half = len(group) // 2
        rotated = group[half:] + group[:half]
        order = (group, group[::-1], rotated, rotated[::-1])
        for i, group in enumerate(order, 1):
            for c in group:
                yield "twice", *c, False, i
    elif stage == "long":
        for c in (BASE, FULL, WITHOUT):
            yield "long", *c, True, 0
        pair = (WITHOUT, FULL)
        for i, group in enumerate((pair, pair[::-1], pair[::-1], pair), 1):
            for c in group:
                yield "long", *c, False, i
    elif stage == "long-final":
        yield "long", winner, 4, True, 0
        for i in range(1, 5):
            yield "long", winner, 4, False, i
    elif stage in HELD:
        for j, case in enumerate(UNSEEN):
            pair = (BASE, (winner, 4))
            if j:
                pair = pair[::-1]
            if stage == "confirm":
                for c in pair:
                    yield case, *c, True, 0
            else:
                for i, group in enumerate((pair, pair[::-1], pair[::-1], pair), 1):
                    for c in group:
                        yield case, *c, False, i
    else:
        raise ValueError("unknown stage")


def validate_stats(r):
    s, width = r["stats"], r["width"]
    require(s["total"] > 0 and sum(s["entered"]) == r["calls"], "missing elapsed time or calls")
    require(all(s["entered"][:width]), "missing SIMD work")
    require((s["jobs"] > 0) == (width > 1), "AP dispatch count")
    if r["mode"] == "base":
        require(width == 1 and not any(s["work"]), "legacy scheduler")
    else:
        require(all(s["work"][:width]), "idle lane")
    require(all(s["ticks"][i] > 0 for i in (1, 2, 3, 5, 6)), "missing model timing")
    mode = r["mode"]
    if mode.startswith(("r-", "j-")):
        require(width == 4 and mode[2:] in ("pfast","vfast","tfast","ffast","tvfast","fvfast"),
                "invalid grouped projection")
        mode = mode[2:]
    elif mode in ("k-tvfast", "g-tvfast", "p-tvfast", "kg-tvfast", "kp-tvfast", *SINGLE_PLANS):
        require(width == 4, "invalid expert projection")
        mode = "tvfast"
    grouped = mode in ("experts", "no-gdn", "no-kv", "p8", "p16", "pall",
                            "hc", "silu", "gates", "fast", "pgates", "pfast", "p8fast", "p16fast",
                            "sfast", "s8fast", "vfast", "tfast", "ffast", "tvfast", "fvfast")
    # The only Q4_K tensors here are the 24 routed matrices per layer.
    require((s["ticks"][0] > 0) != grouped, "standalone Q4 work")
    require((s["ticks"][4] > 0) == grouped, "routed work")
    if r["audit"] and len(r["tokens"]) == 1:
        require(s["logits"] == r["sha256"], "single prediction digest")


def measure(q, spec, prompt, hz, *, prefill=None):
    case, mode, width, audit, iteration = spec
    ids, limit = prompt
    valid_question(ids, limit)
    cmd = f"Q4 MODE {mode} {width} {int(audit)}"
    q.ask(cmd, cmd)
    q.ask("Q4 MODE", cmd)
    if prefill is not None:
        q.ask(f"Q4 PREFILL {prefill}", f"Q4 PREFILL {prefill} 0 0")
    r, scores = q.decode(ids, limit, True)
    q.state()
    require(q.status() == (COUNT, 1, 1), "NUC lost resident data")
    prefix = f"Q4 LAST {mode} {width} "
    tail = q.ask("Q4 LAST")
    require(tail.startswith(prefix), tail[:160])
    info = stats(tail[len(prefix):], width, audit)
    mem = q.memory(COUNT)
    require(mem["runtime"], "runtime lost")
    r["tokens"] = [list(x) for x in r["tokens"]]
    r.update(backend="nuc", case=case, revision=REVISION,
             sha256=hashlib.sha256(scores).hexdigest(), memory=mem, mode=mode,
             width=width, audit=audit, iteration=iteration, stats=info, hz=hz, **timing(r))
    verify(r, scores)
    validate_stats(r)
    return r, scores


def clear_template(q):
    # Explicitly disable warm prefixes before full-compute comparisons.
    # Only the pre-template images do not know the command.
    require(q.ask("Q4 PREFIX CLEAR") in ("Q4 PREFIX 0 0 0 0", "ERROR Q4 command"),
            "cannot disable prefix reuse")


def run(out, stage, winner):
    known = originals()
    prompts = questions(stage, known)
    plan = list(schedule(stage, winner))
    out.mkdir()
    print("stage", stage, "requests", len(plan), flush=True)
    reference = {}
    with (out / "wire.log").open("x") as wire, (out / "runs.jsonl").open("x") as data, \
            client(120, wire) as q:
        initial = hello(q, COUNT)
        clear_template(q)
        hz = clock(q)
        print("start", initial, hz, flush=True)
        for index, spec in enumerate(plan, 1):
            key, name, width, audit, it = spec
            print(f"{index}/{len(plan)} {key} {name}-{width} r{it}", flush=True)
            r, scores = measure(q, spec, prompts[key], hz)
            print(json.dumps(r, separators=(",", ":"), allow_nan=False), file=data, flush=True)
            raw = out / (key + ".f32")
            if key in reference:
                require(raw.read_bytes() == scores, "first score payload changed")
                match(r, reference[key])
            else:
                with raw.open("xb") as f:
                    f.write(scores)
                reference[key] = r
            if key in known:
                match(r, known[key])
            v = r["tps"]
            speed = f"{v:.4f}" if v is not None else "-"
            print(f"ok {len(r['input'])} -> {r['visible']} "
                  f"first={r['first_s']:.4f} tps={speed} total={r['total_s']:.4f} "
                  f"calls={r['calls']} jobs={r['stats']['jobs']}", flush=True)
        if stage in HELD:
            # Leave the verified serving mode resident, with audit off.
            cmd = f"Q4 MODE {winner} 4 0"
            q.ask(cmd, cmd)
            q.ask("Q4 MODE", cmd)
        q.state()
        print("after", q.memory(COUNT), flush=True)
    print("Q4_BENCH_OK", stage, flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage", choices=STAGES)
    p.add_argument("out", type=Path)
    p.add_argument("--winner", choices=MODES[1:])
    a = p.parse_args()
    if bool(a.winner) != (a.stage in SELECTED):
        p.error("--winner is required only for " + ", ".join(SELECTED))
    run(a.out, a.stage, a.winner)
