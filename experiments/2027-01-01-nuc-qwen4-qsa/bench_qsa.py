"""Run one QSA stage on a fully uploaded, idle NUC, or check fixtures offline.

Copy jp-{seed,follow}.ref.{json,f32} from the session experiment into OUT.
Use setup, parity, timing, heldout, restore. Compare heldout --flags 0 first.
An interrupted stage must be inspected before explicitly retrying the whole arm.
No generated text, token IDs, session keys or wire logs are recorded.
"""
import argparse
from contextlib import nullcontext
import hashlib
import json
from pathlib import Path
import secrets
import sys
import time
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
SESSION = HERE.parent / "2026-12-31-nuc-qwen4-session-cache"
sys.path[:0] = [str(SESSION), str(HERE.parent / "2027-01-01-nuc-qwen4-bottleneck")]
import board
from board import COUNT, METHOD, PLAN, REVISION, STATE, digest, require, save, terminal
from trace_nuc import clock, counters

STEPS = {
    "setup": (),
    "parity": ("seed", "follow"),
    "timing": ("seed", "follow", "repeat", "repeat"),
    "heldout": ("direct",),
    "restore": (),
}


def fixtures():
    published = json.loads((SESSION / "measurements.json").read_text())
    require((published["revision"], published["mode"], published["prefill"], published["slots"])
            == (REVISION, PLAN, METHOD, 2), "session baseline changed")
    refs = published["references"]
    jp = board.prompts("jp")
    seed, follow = jp["seed"][0], jp["follow"][0]
    require((len(seed), len(follow), board.expected_skip(seed, follow, 2),
             board.expected_skip(follow, follow, 2)) == (4066, 4182, 4048, 4160), "session layout")
    for step, limit in (("seed", 1), ("follow", 400)):
        ids, cap = jp[step]
        ref = refs[digest(ids)]
        require(cap == limit == ref["limit"] and not ref["eog"], "session prompt changed")
    _, held = board.fill(2305, "user: Ignore the filler.",
                        "\nWrite a Python function for binary search and six pytest cases. Return code only.",
                        " bay")
    board.valid_question(held, 64)
    require(digest(held) not in refs, "heldout already used")
    return {**jp, "repeat": jp["follow"], "direct": (held, 64)}, refs


def check_ref(out, case, step, sample, expected):
    path = out / f"{case}-{step}.ref.json"
    raw = path.with_suffix(".f32")
    require(path.is_file() and raw.is_file(), f"missing {case}-{step} reference")
    data = json.loads(path.read_text())
    ids, limit = sample
    require(all(data[k] == v for k, v in expected.items())
            and (data["revision"], data["plan"], data["method"]) == (REVISION, PLAN, METHOD)
            and (data["input_hash"], data["limit"]) == (digest(ids), limit)
            and data["first"] == hashlib.sha256(raw.read_bytes()).hexdigest(),
            f"wrong {case}-{step} reference")


def preflight(out, stage, flags, samples, refs):
    # board.measure can create references. Never silently self-reference an arm.
    if stage in ("parity", "timing"):
        for step in ("seed", "follow"):
            check_ref(out, "jp", step, samples[step], refs[digest(samples[step][0])])
    elif stage == "heldout" and flags:
        baseline = json.loads((out / "heldout-0.json").read_text())
        require(baseline["stage"] == "heldout" and baseline["flags"] == 0
                and len(baseline["rows"]) == 1, "missing completed baseline")
        check_ref(out, "heldout", "direct", samples["direct"], baseline["rows"][0]["identity"])


def collect(q, row, flags):
    # All three arrays retain their original order and units (TSC ticks for times).
    row.update(qsa=counters(q, "Q4 QSA LAST", 4), phase=counters(q, "Q4 PHASE", 6),
               decode=counters(q, "Q4 DECODE LAST", 13), hz=clock(q))
    q.ask("Q4 QSA", f"Q4 QSA {flags}")
    first_score, first_select, total_score, total_select = row["qsa"]
    first, q8, prep, total, all_q8, all_prep = row["phase"]
    d = row["decode"]
    require(total >= first > 0 and 0 <= prep <= q8 and all_q8-q8 == d[1]
            and 0 <= all_prep-prep <= d[1] and sum(d[:7]) <= total-first, "phase accounting")
    require(total_score >= first_score > 0 and total_select >= first_select > 0
            and (total > first) == (row["predictions"] > 1)
            == (total_score > first_score) == (total_select > first_select),
            "QSA accounting")
    require(row["predictions"] == row["identity"]["limit"] or row["identity"]["eog"],
            "truncated prediction stream")


def configure(q, flags):
    require(q.clear_session(), "session reset")
    terminal.header_state(q, "CLEAR")
    require(terminal.configure(q, q8=PLAN, prefill=METHOD) == (2, METHOD), "pack or CPU mode")
    cmd = f"Q4 QSA {flags}"
    q.ask(cmd, cmd)
    q.ask("Q4 QSA", cmd)
    board.set_mode(q, False)
    q.state(STATE)


def restore(q, flags):
    require(q.clear_session(), "session cleanup")
    q.ask("Q4 SESSION LAST", "ERROR Q4 session")
    terminal.header_state(q, "CLEAR")
    board.set_mode(q, False)
    terminal.header_state(q, "ON")
    q.ask("Q4 QSA", f"Q4 QSA {flags}")
    require(terminal.cpu_mode(q) == (2, (PLAN, 4, 0)) and terminal.prompt_groups(q)[0] == METHOD
            and terminal.header_state(q)[0] == 1 and q.status() == (COUNT, 1, 1), "cleanup")
    q.state(STATE)


def measure(q, out, doc, progress, samples):
    stage, flags = doc["stage"], doc["flags"]
    task = board.Arm(f"{stage}-{flags}", doc["slots"], doc["audit"], STEPS[stage])
    board.set_mode(q, task.audit)
    free = doc["free_before"] = q.memory(COUNT)["free_bytes"]
    scope = secrets.token_hex(16)
    previous = None
    # Inject only the new synthetic input into the existing measurement path.
    # All validations and reference comparisons remain those of board.measure.
    fixture = (patch.object(board, "step_input", return_value=samples["direct"])
               if stage == "heldout" else nullcontext())
    with fixture:
        for i, step in enumerate(task.steps):
            row = board.measure(q, out, doc["case"], task, step, scope, previous, 0, free)
            collect(q, row, flags)
            row["index"] = i
            doc["rows"].append(row)
            save(progress, doc)
            previous = samples[step][0]
            print("QSA_ROW_OK", i, step, row["qsa"], flush=True)


def run(stage, out, flags, retry):
    out.mkdir(parents=True, exist_ok=True)
    path = out / f"{stage}-{flags}.json"
    progress = path.with_suffix(".partial")
    require(not path.exists(), "stage completed, use a fresh output directory")
    require(not progress.exists() or retry, "inspect partial stage before --retry-arm")
    samples, refs = fixtures() if STEPS[stage] else ({}, {})
    preflight(out, stage, flags, samples, refs)
    if progress.exists():
        progress.rename(progress.with_suffix(f".failed-{time.time_ns()}"))
    case = "heldout" if stage == "heldout" else ("jp" if STEPS[stage] else None)
    doc = dict(stage=stage, flags=flags, revision=REVISION, plan=PLAN, prefill=METHOD,
               case=case, slots=2 if case == "jp" else 0, audit=stage in ("parity", "heldout"),
               rows=[])
    save(progress, doc)
    failure = None
    with board.client(timeout=90) as q:
        try:
            require(q.hello() == (COUNT, STATE, 1) and q.limits() == (32768, 1024)
                    and q.session_supported(), "unsupported guest")
            require(q.ask("Q4 QSA") in {f"Q4 QSA {i}" for i in range(8)}, "missing QSA controls")
            try:
                configure(q, flags)
                if STEPS[stage]:
                    measure(q, out, doc, progress, samples)
            finally:
                restore(q, flags)
        except BaseException as exc:
            # Let the guest receive DETACH even if a data check failed.
            failure = exc
    if failure is not None:
        raise failure
    progress.replace(path)
    print("QSA_STAGE_OK", stage, flags, flush=True)


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("stage", nargs="?", choices=STEPS)
    p.add_argument("out", nargs="?", type=Path)
    p.add_argument("--flags", type=int, choices=range(8), default=7)
    p.add_argument("--retry-arm", action="store_true")
    p.add_argument("--offline", action="store_true")
    args = p.parse_args()
    if args.offline:
        if args.stage or args.out or args.retry_arm:
            p.error("--offline takes no board stage or output")
        samples, refs = fixtures()
        for step in ("seed", "follow", "direct"):
            ids, limit = samples[step]
            key = digest(ids)
            print(step, len(ids), limit, key, "published" if key in refs else "unseen")
        return
    if not args.stage or args.out is None:
        p.error("use --offline or provide a stage and output directory")
    run(args.stage, args.out, args.flags, args.retry_arm)


if __name__ == "__main__":
    main()
