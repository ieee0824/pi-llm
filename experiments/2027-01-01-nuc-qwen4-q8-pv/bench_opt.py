"""One independent Q8/PV experiment on an idle, fully resident QSA guest.

Use --offline to inspect the fixtures. For each new case first run its
-audit stage with --pv 0 --q8 0. For jp, copy the published session run's
jp-{seed,follow}.ref.{json,f32} into OUT. Each trial starts from scratch.
No model text or commands are interpreted, displayed or written to logs.
"""
import argparse
from contextlib import nullcontext
import json
from pathlib import Path
import re
import secrets
import sys
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
QSA = HERE.parent / "2027-01-01-nuc-qwen4-qsa"
sys.path.insert(0, str(QSA))
import bench_qsa as qsa
from bench_qsa import COUNT, METHOD, PLAN, REVISION, STATE, board, counters, digest, require, save

STAGES = ("setup", "restore", "jp-audit", "jp", "tune-audit", "tune",
          "confirm-audit", "confirm", "long-audit")
SHORT = {
    "tune": ("Python mergesort. Code only.", 48),
    "confirm": ("Goで二分木の幅優先探索とテストを実装。コードのみ。", 96),
}


def canonical(value):
    if not re.fullmatch("[0-7](?:[0-7]{5})?", value):
        raise argparse.ArgumentTypeError("Q8 needs one or six digits in 0..7")
    return value[0] if len(set(value)) == 1 else value


def direct(case):
    if case in SHORT:
        prompt, limit = SHORT[case]
        ids = board.terminal.encode_question(prompt, limit)
        require(len(ids) <= 64, "short fixture too long")
    else:
        require(case == "long", "unknown fixture")
        _, ids = board.fill(2307, "Ignore repeated tags.",
                            "\nImplement a Python trie with prefix search. Code only.", " cloud")
        limit = 64
    board.valid_question(ids, limit)
    require(ids[-len(board.SUFFIX):] == board.SUFFIX, "unexpected template")
    old = json.loads((qsa.SESSION / "measurements.json").read_text())["references"]
    runs = json.loads((QSA / "samples.json").read_text())["runs"]
    previous = {r["identity"]["input_hash"] for rows in runs.values() for r in rows}
    require(digest(ids) not in previous.union(old), "fixture is not new")
    return ids, limit


def offline():
    jp, _ = qsa.fixtures()
    cases = {step: jp[step] for step in ("seed", "follow")}
    cases.update({case: direct(case) for case in (*SHORT, "long")})
    hashes = set()
    for case, (ids, cap) in cases.items():
        key = digest(ids)
        require(key not in hashes, "duplicate fixture")
        hashes.add(key)
        print(case, len(ids), cap, key)
    print("OPT_PROMPTS_OK")


def fixtures(out, case, audit, pv, q8):
    if case in ("setup", "restore"):
        return {}
    if case == "jp":
        samples, refs = qsa.fixtures()
        qsa.preflight(out, "parity", 7, samples, refs)
        return samples
    sample = direct(case)
    # Never let an optimisation create its own baseline. A partial trial
    # may have produced a reference but is not a completed control.
    if not (audit and pv == 0 and q8 == "0"):
        controls = sorted(out.glob(f"{case}-audit-pv0-q80-t[0-9]*.json"))
        require(controls, f"run {case}-audit with --pv 0 --q8 0 first")
        control = json.loads(controls[0].read_text())
        require(control["case"] == case and control["audit"] and control["pv"] == 0
                and control["q8"] == "0" and control["qsa"] == 7 and len(control["rows"]) == 1,
                "invalid audited control")
        qsa.check_ref(out, case, "direct", sample, control["rows"][0]["identity"])
    return {"direct": sample}


def collect(q, row, pv, cmd):
    row["opt"] = counters(q, "Q4 OPT LAST", 8)
    if row["inputs"] > 64:
        qsa.collect(q, row, 7)
    else:
        # These fixtures finish before the QSA index becomes active.
        row.update(qsa=counters(q, "Q4 QSA LAST", 4), phase=counters(q, "Q4 PHASE", 6),
                   decode=counters(q, "Q4 DECODE LAST", 13), hz=qsa.clock(q))
        q.ask("Q4 QSA", "Q4 QSA 7")
        first, q8, prep, total, all_q8, all_prep = row["phase"]
        d = row["decode"]
        require(not any(row["qsa"]), "unexpected indexing on short input")
        require(total >= first > 0 and 0 <= prep <= q8 and all_q8 - q8 == d[1]
                and 0 <= all_prep - prep <= d[1] and sum(d[:7]) <= total - first
                and (total > first) == (row["predictions"] > 1), "short phase accounting")
        require(row["predictions"] == row["identity"]["limit"] or row["identity"]["eog"],
                "truncated prediction stream")
    q.ask("Q4 OPT", cmd)
    require(sum(row["opt"][:6]) == row["decode"][1], "Q8 partition ticks")
    tiles, kept = row["opt"][6:]
    require(kept <= tiles and (not pv or row["inputs"] <= 64 or row["predictions"] == 1
                               or kept > 0), "PV tile counts")


def measure(q, out, progress, doc, samples, cmd):
    case, audit = doc["case"], doc["audit"]
    if case == "jp":
        steps = ("seed", "follow") if audit else ("seed", "follow", "repeat")
        fixture = nullcontext()
    else:
        steps = ("direct",)
        # Supply only the new input. Keep the exact session runner's
        # CPU, logit, route, top-two and memory validation for all stages.
        fixture = patch.object(board, "step_input", return_value=samples["direct"])
    task = board.Arm(progress.stem, doc["slots"], audit, steps)
    board.set_mode(q, audit)
    free = doc["free_before"] = q.memory(COUNT)["free_bytes"]
    scope = secrets.token_hex(16)
    previous = None
    with fixture:
        for i, step in enumerate(steps):
            row = board.measure(q, out, case, task, step, scope, previous, 0, free)
            collect(q, row, doc["pv"], cmd)
            row["index"] = i
            doc["rows"].append(row)
            save(progress, doc)
            previous = samples[step][0]
            print("OPT_ROW_OK", i, step, row["opt"], flush=True)


def run(stage, out, pv, q8, trial):
    out.mkdir(parents=True, exist_ok=True)
    path = out / f"{stage}-pv{pv}-q8{q8}-t{trial}.json"
    progress = path.with_suffix(".partial")
    require(not path.exists() and not progress.exists(), "trial already used, select a new --trial")
    case = stage.removesuffix("-audit")
    audit = stage.endswith("-audit")
    samples = fixtures(out, case, audit, pv, q8)
    doc = dict(stage=stage, case=case, trial=trial, pv=pv, q8=q8, qsa=7, revision=REVISION,
               plan=PLAN, prefill=METHOD, audit=audit, slots=2 if case == "jp" else 0, rows=[])
    progress.touch(exist_ok=False)
    save(progress, doc)
    cmd = f"Q4 OPT {pv} {q8}"
    failure = None
    with board.client(timeout=90) as q:
        try:
            require(q.hello() == (COUNT, STATE, 1) and q.limits() == (32768, 1024)
                    and q.session_supported(), "unsupported guest")
            q.ask("Q4 QSA", "Q4 QSA 7")
            require(re.fullmatch(r"Q4 OPT [0-2] [0-7](?:[0-7]{5})?", q.ask("Q4 OPT")),
                    "missing Q8/PV controls")
            try:
                # Set controls only between independent trials. The jp follow
                # and repeat requests must reuse the preceding checkpoint.
                qsa.configure(q, 7)
                q.ask(cmd, cmd)
                q.ask("Q4 OPT", cmd)
                if samples:
                    measure(q, out, progress, doc, samples, cmd)
            finally:
                qsa.restore(q, 7)
                q.ask("Q4 OPT", cmd)
        except BaseException as exc:
            # Exit the client normally to send DETACH even on assertion failure.
            failure = exc
    if failure is not None:
        raise failure
    progress.replace(path)
    print("OPT_STAGE_OK", path.name, flush=True)


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("stage", nargs="?", choices=STAGES)
    p.add_argument("out", nargs="?", type=Path)
    p.add_argument("--pv", type=int, choices=(0, 1, 2))
    p.add_argument("--q8", type=canonical)
    p.add_argument("--trial", type=int)
    p.add_argument("--offline", action="store_true")
    args = p.parse_args()
    if args.offline:
        if any(v is not None for k, v in vars(args).items() if k != "offline"):
            p.error("--offline takes no other arguments")
        return offline()
    if None in (args.stage, args.out, args.pv, args.q8):
        p.error("provide STAGE OUT --pv N --q8 DIGITS or --offline")
    if args.trial is not None and args.trial < 1:
        p.error("--trial must be positive")
    run(args.stage, args.out, args.pv, args.q8, args.trial or 1)


if __name__ == "__main__":
    main()
