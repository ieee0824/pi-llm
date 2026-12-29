"""One 2,048-position correctness boundary, plus a shorter context and resets.

The default reads saved records. --reference only runs the local Mac model.
Only --run connects to the resident, already checked G image on the direct cable.
"""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
GROUPS = HERE.parent / "2026-12-29-nuc-qwen4-prefill"
sys.path.insert(0, str(GROUPS))
from batch import METHODS, SMP, prior, sizes
from analyze import Replay, TICKS, check_answer, replay_one
from bench import match, measure
from compare_reference import reference
from fetch import CACHE, DISK
from measure import verify
from paired import HEADER, prefix
from probes import COUNT, client, clock, hello, require

# Capture, then compare both orders of depth and the short reset after each maximum.
SEQUENCE = (("prime", "twice"), ("A", "ctx256"), ("A", "ctx2048"), ("A", "twice"),
            ("B", "ctx2048"), ("B", "twice"), ("B", "ctx256"))


def inputs(old):
    twice = old["twice"]
    ids = twice["input"]
    require(len(ids) == 40 and ids[:16] == HEADER, "changed anchor")
    prompts = {"twice": (ids, twice["limit"])}
    for n in (256, 2048):
        middle = (ids[16:33] * ((n - len(ids) + 16) // 17))[:n-len(ids)]
        tokens = HEADER + middle + ids[16:]
        require(len(tokens) == n, "wrong synthetic length")
        prompts[f"ctx{n}"] = (tokens, 1)
    require(prompts["ctx256"][0] == old["long"]["input"], "changed 256-position anchor")
    maximum = prompts["ctx2048"][0]
    require(all(maximum != r["input"] for r in old.values()), "not a new upper-bound question")
    return prompts


def check_previous(prompts):
    # Check the actual saved IDs from all earlier NUC full-model stages.
    seen = set()
    for name in ("smp", "compute", "prefix", "prefill"):
        root = HERE.parent / f"2026-12-29-nuc-qwen4-{name}" / "results"
        logs = list(root.glob("*/runs.jsonl"))
        require(logs, f"no earlier trials in {name}")
        for log in logs:
            seen.update(tuple(json.loads(line)["input"]) for line in log.read_text().splitlines())
    require(tuple(prompts["ctx2048"][0]) not in seen, "duplicate upper-bound trial")
    require(all(tuple(prompts[k][0]) in seen for k in ("ctx256", "twice")), "missing anchors")


def overflow(ids):
    # Exactly one excessive position, all IDs and the command's byte length valid.
    cmd = "Q4 ASK 2 0 " + " ".join(map(str, ids))
    require(len(ids) == 2048 and len(cmd) < 32768, "wrong boundary frame")
    return cmd


def reference_only(binary, out):
    require(DISK.is_mount() and CACHE.stat().st_dev == DISK.stat().st_dev, "Cache missing")
    tokens, limit = inputs(prior())["ctx2048"]
    out.mkdir()
    request = dict(case="ctx2048", limit=limit, input=tokens)
    data = reference(request, binary, out)
    require(data["sha256"] == data["logits"], "expected one vocabulary")
    (out / "result.json").write_text(json.dumps(data, indent=2) + "\n")
    print("Q4_REFERENCE_OK ctx2048")


def compare_external(rows, source):
    long = json.loads((SMP / "results/ref-long/result.json").read_text())["long"]["reference"]
    short = json.loads((SMP / "results/ref-check/result.json").read_text())["twice"]["reference"]
    full = json.loads(source.read_text())
    for row in rows:
        if row["case"] == "ctx256":
            # The previous reference continued for more than one prediction.
            require(row["revision"] == long["revision"] and row["input"] == long["input"]
                    and row["tokens"] == long["tokens"][:1] and row["sha256"] == long["sha256"],
                    "different first vocabulary at 256")
        else:
            ref = short if row["case"] == "twice" else full
            match(row, ref)
            require(row["stats"]["logits"] == ref["logits"], "Mac vocabulary mismatch")


def timing(row):
    n = len(row["input"]) + len(row["tokens"]) - 1 - row["skipped"]
    stats = row["stats"]
    ticks = stats["ticks"] + [stats["total"] - sum(stats["ticks"])]
    require(n > 0 and all(t >= 0 for t in ticks), "position accounting")
    return dict(case=row["case"], arm=row["arm"], positions=n, first_s=row["first_s"],
                last_s=row["total_s"], free_bytes=row["memory"]["free_bytes"],
                jobs=stats["jobs"], ms={k: t * 1e3 / (n * row["hz"])
                                        for k, t in zip(TICKS, ticks, strict=True)})


def check_overflow(q, tokens):
    prefix(q, "", True, True, False)
    q.ask(overflow(tokens), "ERROR Q4 question")
    q.state()
    require(q.status() == (COUNT, 1, 1), "lost resident state after rejection")
    prefix(q, "", True, True, False)


def collect(q, path, mode, choice, *, replay=False, raw=False):
    old = prior()
    prompts = inputs(old)
    check_previous(prompts)
    lines = path / "runs.jsonl"
    rows = [json.loads(s) for s in lines.read_text().splitlines()] if replay else []
    require(not replay or len(rows) == len(SEQUENCE), "wrong request count")
    before = hello(q, COUNT)
    hz = clock(q)
    q.ask("Q4 SMP", "Q4 SMP 2")
    q.ask("Q4 PACKED", "Q4 PACKED 2585591808 415")
    prefix(q, "CLEAR", False, False, False)
    prefix(q, "ON", True, False, False)
    first = {}
    for i, (arm, key) in enumerate(SEQUENCE):
        if i == 1:
            check_overflow(q, prompts["ctx2048"][0])
            prefix(q, "OFF", False, True, False)
        if arm == "B" and SEQUENCE[i-1][0] != "B":
            prefix(q, "ON", True, True, False)
        method = "off" if arm == "A" else choice
        ids, limit = prompts[key]
        hit = arm == "B"
        skip = 16 if hit else 0
        two, four = sizes(method, len(ids), skip)
        extra = dict(arm=arm, method=method, skipped=skip, twos=two, fours=four)
        spec = (key, mode, 4, True, 0)
        score_file = path / (key + ".f32")
        if replay:
            row = rows[i]
            require((row["case"], row["mode"], row["width"], row["audit"], row["iteration"]) == spec
                    and all(row[k] == v for k, v in extra.items()) and row["hz"] == hz
                    and (row["input"], row["limit"]) == (ids, limit), "schedule")
            check_answer(row)
            replay_one(q, row, prefill=method)
            if raw and key not in first:
                verify(row, score_file.read_bytes())
        else:
            print(f"{i+1}/{len(SEQUENCE)} {arm} {key} {method} skipped={skip}", flush=True)
            row, scores = measure(q, spec, (ids, limit), hz, prefill=method)
            row.update(extra)
            if key in first:
                require(score_file.read_bytes() == scores, "first scores")
            else:
                with score_file.open("xb") as f:
                    f.write(scores)
            with lines.open("a") as f:
                print(json.dumps(row, separators=(",", ":"), allow_nan=False), file=f)
            rows.append(row)
            print("ok", round(row["first_s"], 4), row["sha256"], flush=True)
        q.ask("Q4 PREFILL", f"Q4 PREFILL {method} {two} {four}")
        prefix(q, "", arm != "A", True, hit)
        match(row, first.setdefault(key, row))
        if key == "twice":
            match(row, old[key])
        if key == "ctx256":
            require(row["sha256"] == old["long"]["sha256"]
                    and row["tokens"] == old["long"]["tokens"][:1], "long anchor")
        if hit:
            control = next(r for r in rows if r["case"] == key and r["arm"] == "A")
            require(row["stats"]["jobs"] < control["stats"]["jobs"], "no jobs saved")
    # Leave the checked configuration active for the normal terminal client.
    cmd = f"Q4 MODE {mode} 4 0"
    q.ask(cmd, cmd)
    q.ask(f"Q4 PREFILL {choice}", f"Q4 PREFILL {choice} 0 0")
    prefix(q, "", True, True, True)
    q.state()
    after = q.memory(COUNT)
    if replay:
        q.end()
    return rows, dict(before=before, after=after, hz=hz, n=len(rows),
                      predictions=sum(len(r["tokens"]) for r in rows),
                      logical_positions=sum(len(r["input"])+len(r["tokens"])-1 for r in rows),
                      computed_positions=sum(timing(r)["positions"] for r in rows),
                      trials=list(map(timing, rows)))


def selected(settings, mode, choice):
    require(settings["mode"] == mode and settings["prefill"] == choice and settings["reuse"],
            "inconsistent with prior verified decisions")


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("out", type=Path)
    cli.add_argument("--mode", choices=("pfast", "sfast"))
    cli.add_argument("--choice", choices=METHODS)
    cli.add_argument("--raw", action="store_true")
    commands = cli.add_mutually_exclusive_group()
    commands.add_argument("--reference", type=Path)
    commands.add_argument("--run", action="store_true")
    commands.add_argument("--check-reference", type=Path)
    args = cli.parse_args()
    if args.reference:
        return reference_only(args.reference, args.out)
    require(args.mode in ("pfast", "sfast") and args.choice in METHODS, "specify tested settings")
    if args.run:
        # Validate the archived earlier decisions *before* using the cable.
        from followup import run as decisions
        selected(decisions("prefill"), args.mode, args.choice)
        check_previous(inputs(prior()))
        args.out.mkdir()
        with (args.out / "wire.log").open("x") as log, client(150, log) as q:
            collect(q, args.out, args.mode, args.choice)
        print("Q4_LIMIT_OK")
        return
    rows, summary = collect(Replay(args.out / "wire.log"), args.out, args.mode,
                            args.choice, replay=True, raw=args.raw)
    if args.check_reference:
        compare_external(rows, args.check_reference)
    summary["reference_checked"] = bool(args.check_reference)
    print(json.dumps(summary, allow_nan=False, indent=2))


if __name__ == "__main__":
    main()
