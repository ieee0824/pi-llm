"""Qwen4 session replay. Use --offline before touching a fully resident guest.

One invocation executes one stage. Completed arms are never repeated. An
interrupted arm is recorded separately and requires an explicit new attempt.
Only synthetic inputs are used. No shell actions from model output.
"""
import argparse
from dataclasses import dataclass
from functools import cache
import hashlib
import json
from pathlib import Path
import secrets
import statistics
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen4-smp"))
import bench
import terminal
from channel import client, COUNT, STATE, SESSION_BYTES, valid_question
from layout import require, REVISION
from measure import timing, verify, vocab

PLAN = "nt-ar-bc-du16-tvfast"
METHOD = "mix4"
SUFFIX = [248046, 198, 248045, 74455, 198, 248068, 248069]
PRIMARY = ("jp", "tool")
ORDER = ("AB", "BA", "BA", "AB")
STAGES = ("smoke", "dev4k", "parity", "timing", "edge8k", "edge32k", "report")


def digest(value):
    return hashlib.sha256(json.dumps(value, separators=(",", ":")).encode()).hexdigest()


def save(path, data):
    tmp = path.with_suffix(path.suffix + ".tmp")
    tmp.write_text(json.dumps(data, indent=2, allow_nan=False) + "\n")
    tmp.replace(path)


def fill(length, head, tail, word):
    pad = length - len(terminal.encode_question(head + tail, 1))
    require(pad >= 0, "negative padding")
    text = head + pad * word + tail
    ids = terminal.encode_question(text, 1)
    require(len(ids) == length and ids[-len(SUFFIX):] == SUFFIX, "unexpected tokenization")
    return text, ids


def points(ids, slots):
    p = ((len(ids) - len(SUFFIX) - 1) // 16) * 16
    return [v for v in (p, p - 16)[:slots] if v > 16]


def common(a, b):
    return next((i for i, (x, y) in enumerate(zip(a, b)) if x != y), min(len(a), len(b)))


@cache
def prompts(case):
    if case in ("edge8k", "edge32k"):
        n = 8192 if case == "edge8k" else 32767
        text, seed = fill(n, "user: Ignore the filler.", "\nList three spring vegetables.", " hill")
        follow = terminal.encode_question(text + " Now", 1)
        require(len(follow) == n + 1, "boundary")
        limit = 1
    elif case == "smoke":
        text, seed = fill(96, "user: Ignore filler.", "\nName a color.", " jade")
        _, follow = fill(128, text + "\nassistant: Blue\nuser: Ignore", "\nName two fruits.", " fog")
        limit = 4
    else:
        head, intro, extra, request, filler = {
            "dev4k": ("Ignore the label list.", "\nuser: Say OK.",
                      "\nassistant: OK\nuser: Ignore", "\nList three moons of Saturn.", " oak"),
            "jp": ("目印の単語は無視してください。", "\nuser: 区間の和を求める関数を相談します。",
                   "\nassistant: 条件を教えてください。\nuser: 次の目印は無視してください。",
                   "\nGoで区間を統合して合計長を返す関数と境界条件を含むテスト12件を実装してください。コードのみ。", " leaf"),
            "tool": ("Ignore the repeated markers.", "\nuser: Inspect metrics.py.",
                     '\nassistant call: {"name": "read", "arguments": {"path": "metrics.py"}}\ntool: #',
                     "\ndef percentile(vals, q): pass\nuser: Implement linear interpolation and 15 pytest tests. Code only.", " stone"),
        }[case]
        text, seed = fill(4066, head, intro, filler)
        _, follow = fill(4182, text + extra, request, " ash")
        limit = 8 if case == "dev4k" else 400
    require(follow[-len(SUFFIX):] == SUFFIX and common(seed, follow) >= points(seed, 1)[0],
            "misaligned history")
    valid_question(seed, 1)
    valid_question(follow, limit)
    return {"seed": (seed, 1), "follow": (follow, limit)}


def branch():
    seed = prompts("smoke")["seed"][0]
    cut = points(seed, 2)[0] - 1
    edited = seed.copy()
    edited[cut] = 1 if edited[cut] != 1 else 2
    return edited, 1


@dataclass(frozen=True)
class Arm:
    name: str
    slots: int
    audit: bool
    steps: tuple = ("seed", "follow")


def arms(case, stage, slots, pairs):
    if stage == "smoke":
        yield Arm("ref", 0, True, ("seed", "follow", "edit"))
        for count in (1, 2):
            yield Arm(f"audit-{count}", count, True,
                      ("seed", "edit", "seed", "follow", "repeat", "other"))
            yield Arm(f"timed-{count}", count, False)
        yield Arm("fixed", 0, False, ("seed", "seed"))
    elif stage == "dev4k":
        for count in (1, 2):
            yield Arm(f"timed-{count}", count, False)
    elif stage == "parity" or stage.startswith("edge"):
        # The 8K and 32K controls only need the scored final request.
        yield Arm("ref", 0, True, ("follow",) if stage.startswith("edge") else ("seed", "follow"))
        yield Arm(f"audit-{slots}", slots, True)
    elif stage == "timing":
        for i, order in enumerate(ORDER[:pairs], 1):
            for arm in order:
                yield Arm(f"pair-{i}-{arm}", slots if arm == "B" else 0, False)


def step_input(case, step):
    if step == "edit":
        return branch()
    return prompts(case)["follow" if step in ("repeat", "other") else step]


def expected_skip(previous, ids, slots):
    if previous is None or not slots:
        return 0
    lcp = common(previous, ids)
    return max((p for p in points(previous, slots) if p <= lcp and p < len(ids)), default=0)


def offline():
    require(list(map(int, vocab("raw", b"<|im_end|>\n<|im_start|>assistant\n<think></think>").split()))
            == SUFFIX, "template changed")
    seen = set()
    for case in ("smoke", "dev4k", *PRIMARY, "edge8k", "edge32k"):
        questions = prompts(case)
        seed, _ = questions["seed"]
        follow, limit = questions["follow"]
        hashes = [digest(seed), digest(follow)]
        require(not seen.intersection(hashes) and hashes[0] != hashes[1], "duplicate case")
        seen.update(hashes)
        print(case, len(seed), len(follow), limit, common(seed, follow), points(seed, 2), *hashes)
    seed = prompts("smoke")["seed"][0]
    require(expected_skip(seed, branch()[0], 1) == 0 and expected_skip(seed, branch()[0], 2) == 64,
            "fallback case")
    print("SESSION_PROMPTS_OK")


def check_identity(out, case, label, r, scores, stats):
    """Persist one synthetic reference per input, including the full first score bytes."""
    identity = dict(input_hash=digest(r["input"]), limit=r["limit"], predictions=digest(r["tokens"]),
                    eog=r["eog"], revision=REVISION, plan=PLAN, method=METHOD)
    ref = out / f"{case}-{label}.ref.json"
    raw = ref.with_suffix(".f32")
    if scores:
        identity.update(first=hashlib.sha256(scores).hexdigest(), logits=stats["logits"],
                        routes=stats["routes"])
    if ref.exists():
        baseline = json.loads(ref.read_text())
        for key, value in identity.items():
            require(value == baseline[key], f"{case}/{label} changed {key}")
        if scores:
            require(raw.read_bytes() == scores, "first FP32 logits differ")
    else:
        if scores:
            raw.write_bytes(scores)
        save(ref, identity)
    return identity


def measure(q, out, case, task, step, scope, previous, fixed_skip, free):
    ids, limit = step_input(case, step)
    reservation = (scope, len(ids) - len(SUFFIX), task.slots) if task.slots else None
    print(f"{case} {task.name} {step} {len(ids)} -> <= {limit}", flush=True)
    # Match the launcher's per-request prefill setup, preserving completed state.
    require(terminal.prompt_groups(q, METHOD) == (METHOD, 0, 0), "prefill")
    started = time.monotonic()
    r, scores = q.decode(ids, limit, task.audit, session=reservation)
    elapsed = time.monotonic() - started
    q.state(STATE)
    header = terminal.header_state(q)
    require(header and header[2] == fixed_skip, "unexpected fixed header reuse")
    hit = r.get("session")
    skip = fixed_skip
    if reservation:
        skip = expected_skip(previous, ids, task.slots)
        require(hit and hit["lcp"] == common(previous or [], ids) and hit["skipped"] == skip
                and hit["points"] == points(ids, task.slots)
                and hit["bytes"] == task.slots * SESSION_BYTES, f"unexpected session report {hit}")
    remaining = len(ids) - 1 - skip
    require(terminal.prompt_groups(q) == (METHOD, remaining % 4 // 2, remaining // 4),
            "prefill group count")
    prefix = f"Q4 LAST {PLAN} 4 "
    tail = q.ask("Q4 LAST")
    require(tail.startswith(prefix), "unexpected CPU plan")
    stats = bench.stats(tail[len(prefix):], 4, task.audit)
    require(q.status() == (COUNT, 1, 1), "lost model")
    mem = q.memory(COUNT)
    require(mem["runtime"], "lost runtime")
    r.update(backend="nuc", mode=PLAN, width=4, audit=task.audit, stats=stats, **timing(r))
    if task.audit:
        r.update(sha256=hashlib.sha256(scores).hexdigest())
        verify(r, scores)
    bench.validate_stats(r)
    label = "follow" if step in ("other", "repeat") else step
    identity = check_identity(out, case, label, r, scores, stats)
    row = dict(step=step, identity=identity, inputs=len(ids), predictions=len(r["tokens"]),
               visible=r["visible"], first_s=r["first_s"], total_s=r["total_s"], tps=r["tps"],
               wall_s=elapsed, to_done_s=r["done_s"] - r["ask_s"],
               skipped=skip, session=hit, memory=mem, used_bytes=free - mem["free_bytes"],
               jobs=stats["jobs"], entered=stats["entered"], restored=stats["restored"])
    print(f"  OK {skip} skipped, first {r['first_s']:.3f}s, total {r['total_s']:.3f}s, "
          f"predictions {row['predictions']}, memory delta {row['used_bytes']} B", flush=True)
    return row


def set_mode(q, audit):
    cmd = f"Q4 MODE {PLAN} 4 {int(audit)}"
    q.ask(cmd, cmd)
    q.ask("Q4 MODE", cmd)
    terminal.prompt_groups(q, METHOD)


def run_arm(q, out, case, task, path):
    require(q.clear_session(), "session extension missing")
    terminal.header_state(q, "CLEAR")
    if task.name == "fixed":
        terminal.header_state(q, "ON")
    set_mode(q, task.audit)
    free = q.memory(COUNT)["free_bytes"]
    scope = secrets.token_hex(16)
    previous = None
    doc = dict(case=case, arm=task.name, slots=task.slots, audit=task.audit, plan=PLAN,
               prefill=METHOD, revision=REVISION, free_before=free, rows=[])
    progress = path.with_suffix(".partial")
    save(progress, doc)
    for i, step in enumerate(task.steps):
        if step == "other":
            scope = secrets.token_hex(16)
            previous = None
        fixed_skip = 16 if task.name == "fixed" and i else 0
        row = measure(q, out, case, task, step, scope, previous, fixed_skip, free)
        doc["rows"].append(row)
        previous = step_input(case, step)[0]
        save(progress, doc)
    progress.replace(path)


def run(out, stage, case, slots, pairs, retry):
    out.mkdir(parents=True, exist_ok=True)
    if case in PRIMARY:
        selected = out / "slots.json"
        if selected.exists():
            require(json.loads(selected.read_text()) == slots, "slot choice changed")
        else:
            require(stage == "parity", "run parity before timing")
            save(selected, slots)
        if stage == "timing":
            require((out / f"{case}-audit-{slots}.json").is_file(), "missing full parity")
    tasks = []
    for task in arms(case, stage, slots, pairs):
        path = out / f"{case}-{task.name}.json"
        if path.exists():
            completed = json.loads(path.read_text())
            require(completed["slots"] == task.slots and completed["revision"] == REVISION and
                    [r["step"] for r in completed["rows"]] == list(task.steps),
                    "different completed arm")
            continue
        partial = path.with_suffix(".partial")
        if partial.exists():
            require(retry, f"interrupted arm {partial}, inspect before --retry-arm")
            partial.rename(partial.with_suffix(f".failed-{time.time_ns()}"))
        tasks.append((task, path))
    if not tasks:
        print("Already completed")
        return
    prompts(case)
    with client(timeout=90) as q:
        require(q.hello() == (COUNT, STATE, 1) and q.limits() == (32768, 1024)
                and q.session_supported(), "not the production session guest")
        try:
            require(terminal.configure(q, q8=PLAN, prefill=METHOD) == (2, METHOD), "configuration")
            for task, path in tasks:
                run_arm(q, out, case, task, path)
        finally:
            failed = sys.exc_info()[0] is not None
            try:
                require(q.clear_session(), "cleanup")
                terminal.header_state(q, "ON")
                set_mode(q, False)
                q.state(STATE)
            except (EOFError, OSError, ValueError):
                if not failed:
                    raise
                print("Cleanup not confirmed after failure", file=sys.stderr)
    print("SESSION_STAGE_OK", stage, case, flush=True)


def spread(values):
    if not values or None in values:
        return None
    return dict(median=statistics.median(values), min=min(values), max=max(values))


def summary(out, case):
    trials = []
    for i in range(1, 5):
        paths = [out / f"{case}-pair-{i}-{k}.json" for k in "AB"]
        if not all(path.exists() for path in paths):
            break
        trials.append([json.loads(p.read_text())["rows"] for p in paths])
    if not trials:
        return {}
    data = {}
    for k, key in enumerate("AB"):
        initial = [pair[k][0] for pair in trials]
        final = [pair[k][1] for pair in trials]
        data[key] = {metric: spread([r[metric] for r in final]) for metric in
                     ("first_s", "total_s", "wall_s", "tps", "skipped", "visible")}
        data[key]["initial_s"] = spread([r["first_s"] for r in initial])
        data[key]["peak_bytes"] = max(r["used_bytes"] for r in initial + final)
    a, b = data["A"], data["B"]
    delta = [base[1]["first_s"] - test[1]["first_s"] for base, test in trials]
    saving = 1 - b["first_s"]["median"] / a["first_s"]["median"]
    ok = (saving >= .5 and sum(t > 0 for t in delta) >= 3
          and b["peak_bytes"] <= (160 << 20)
          and b["initial_s"]["median"] <= 1.05 * a["initial_s"]["median"]
          and bool(a["tps"] and b["tps"]) and b["tps"]["median"] >= .95 * a["tps"]["median"])
    return dict(pairs=len(trials), first_saved_s=delta, first_saved_fraction=saving,
                timing_pass=ok if len(trials) == 4 else None,
                visible_400_within_60s=b["wall_s"]["median"] <= 60
                if b["visible"]["min"] >= 400 else None, **data)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", nargs="?", type=Path)
    p.add_argument("--offline", action="store_true", help="check tokenization only")
    p.add_argument("--stage", choices=STAGES)
    p.add_argument("--case", choices=PRIMARY)
    p.add_argument("--slots", type=int, choices=(1, 2))
    p.add_argument("--pairs", type=int, choices=range(1, 5), default=4, help="complete through this pair")
    p.add_argument("--retry-arm", action="store_true", help="archive partial result and repeat its whole arm")
    args = p.parse_args()
    if args.offline:
        if args.stage or args.out:
            p.error("--offline takes no stage or directory")
        return offline()
    if not args.stage or args.out is None:
        p.error("provide a stage and an output directory")
    if args.stage == "report":
        print(json.dumps({key: summary(args.out, key) for key in PRIMARY}, indent=2))
        return
    if (args.stage in ("parity", "timing")) != bool(args.case):
        p.error("--case needed only for parity and timing")
    if (args.stage not in ("smoke", "dev4k")) != bool(args.slots):
        p.error("--slots needed except for smoke and dev4k")
    run(args.out, args.stage, args.case or args.stage, args.slots, args.pairs, args.retry_arm)
    if args.stage == "timing":
        print(json.dumps(summary(args.out, args.case), indent=2))


if __name__ == "__main__":
    main()
