"""Audit and time speculative decoding on one idle, fully uploaded NUC.

Example: python3 -I -B bench_spec.py jp OUT --modes 0,1,2,3 --rounds 2
Audit starts with mode 0. Timed rounds alternate the given order and its
reverse. For a longer warm follow-up add --also-audit 400 --keep-session
to the first command and --tokens 400 --timed-only --resume 1 --trial 2
to the next. Keep OUT local (contains first logits and session scopes).
No generated text, token IDs or session scopes appear in the JSON logs.
"""
import argparse
import hashlib
import json
from pathlib import Path
import re
import secrets
import subprocess
import sys
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-q8-pv"))
from bench_opt import COUNT, METHOD, PLAN, REVISION, STATE, board, collect, counters, digest, qsa, require, save

CASES = ("smoke", "jp", "code", "edit", "copy")
OPT = "Q4 OPT 2 770000"


def fixture(case, limit):
    if case == "jp":
        ids, _ = board.prompts("jp")["follow"]
    elif case == "smoke":
        _, ids = board.fill(64, "Ignore labels.", "\nWrite Python mergesort with doctests. Code only.", " iris")
    elif case == "code":
        # An unseen programming request with a synthetic log, no Python solution in the input.
        events = "".join(f"{7*i},user{(i//2*13)%31},{'stop' if i%2 else 'start'}\n"
                         for i in range(370))
        _, ids = board.fill(4182, "Example events (seconds,account,action)\n" + events
                            + "Ignore the following tags.",
                            "\nImplement active_seconds(events) in Python for sorted triples. "
                            "Sum completed sessions per account. Ignore duplicate starts, stray stops and "
                            "unfinished sessions. Include ten pytest tests. Return code only.", " hill")
    elif case == "edit":
        # Pinned public source, not a live user's workspace or model output.
        # The experiment used the pre-DRAFT version. Keep this fixture fixed
        # when the live transport changes. Requires the original Git blob.
        expected = "6a6bfb05ed8e887b0d3bf2da06def1c9a0d474e714c5b046a08db09bf375efaf"
        source = (HERE.parent / "2026-12-29-nuc-qwen-moe/channel.py").read_bytes()
        if hashlib.sha256(source).hexdigest() != expected:
            source = subprocess.check_output(
                ["git", "cat-file", "blob", "7c0c2fbc7dd5f653b255509404cdedb6a4a77489"], cwd=HERE)
        require(hashlib.sha256(source).hexdigest() == expected, "different channel.py")
        _, ids = board.fill(4182, "次の目印は無視してください。",
                            "\nchannel.py\n```python\n" + source.decode() +
                            "\n```\nas_float、top_two、valid_question、valid_session の4関数に"
                            "Python 3.12の型ヒントを追加してください。関数の本体と書式を維持し、"
                            "変更後の4関数だけを順にコードで返してください。説明は不要です。", " fern")
    else:
        require(case == "copy", "unknown fixture")
        # A separate edit diagnostic, never pooled with free generation.
        module = "".join(f"def scale_{i}(value: float) -> float:\n    return value * {i}\n\n"
                         for i in range(1, 120))
        _, ids = board.fill(4182, "Ignore tags.",
                            "\nChange only the multiplier in scale_4 to 40. Return the complete "
                            "Python file, preserving all other lines. No Markdown.\n\n" + module, " moss")
    board.valid_question(ids, limit)
    require(len(ids) == (64 if case == "smoke" else 4182)
            and ids[-len(board.SUFFIX):] == board.SUFFIX, "fixture layout")
    return ids


def references():
    return json.loads((qsa.SESSION / "measurements.json").read_text())["references"]


def offline():
    old = set(references())
    for tag in ("q8-pv", "qsa"):
        data = json.loads((HERE.parent / f"2027-01-01-nuc-qwen4-{tag}" / "samples.json").read_text())
        for run in data["runs"].values():
            rows = run["rows"] if tag == "q8-pv" else run
            old.update(row["identity"]["input_hash"] for row in rows)
    seen = set()
    for case in CASES:
        ids = fixture(case, 400)
        key = digest(ids)
        require(key not in seen and (key in old) == (case == "jp"), "duplicate fixture")
        seen.add(key)
        print(case, len(ids), board.points(ids, 2), key)
    print("SPEC_PROMPTS_OK")


def parse_modes(value):
    if not re.fullmatch("[0-5](?:,[0-5]){0,31}", value):
        raise argparse.ArgumentTypeError("provide comma-separated modes 0..5")
    return list(map(int, value.split(",")))


def schedule(modes, rounds, audit_only=False, timed_only=False):
    if not timed_only:
        for mode in dict.fromkeys([0, *modes]):
            yield 0, mode
    if not audit_only:
        for r in range(1, rounds + 1):
            for mode in (modes if r % 2 else reversed(modes)):
                yield r, mode


def metrics(row):
    n = row["predictions"] - 1
    two, four, proposed, accepted = row["spec"]
    mode = row["mode"]
    singles = n - two - four - accepted
    require(mode in range(6) and min(*row["spec"], singles) >= 0 and proposed == two + 3*four
            and accepted <= proposed and (mode or not proposed)
            and (mode not in (1, 4) or not four), "speculation counters")
    if mode in (4, 5):
        require(singles <= 1 and (mode != 5 or n < 4 or four), "forced verification missing")
    if n:
        require(row["hz"] > 0 and row["decode"][1] > 0, "missing Q8 timing")
    q8 = 1000 * row["decode"][1] / row["hz"]
    evaluated = n + proposed - accepted
    return dict(singles=singles, evaluated=evaluated, discarded=proposed-accepted,
                acceptance=accepted/proposed if proposed else None,
                q8_ms_per_evaluated=q8/evaluated if evaluated else None,
                q8_ms_per_committed=q8/n if n else None,
                full_tps=row["visible"]/row["total_s"])


def summary(rows):
    timed = [r for r in rows if r["round"]]
    keys = ("tps", "full_tps", "first_s", "total_s", "wall_s", "q8_ms_per_evaluated",
            "q8_ms_per_committed", "evaluated", "discarded", "acceptance")
    result = {}
    for mode in sorted({r["mode"] for r in timed}):
        trials = [r for r in timed if r["mode"] == mode]
        result[str(mode)] = dict(count=len(trials), **{
            k: board.spread([r[k] for r in trials]) for k in keys})
    return result


def selected_audit(doc, path, limit):
    if limit == doc["limit"]:
        return doc, path
    extra = doc.get("also_audit")
    require(extra and extra["limit"] == limit, "unaudited timed limit")
    return extra, path / f"audit-{limit}"


def last_row(doc):
    # The second cap follows the first audit, before any plain requests.
    last = doc["rows"][-1]
    if last["audit"] and "also_audit" in doc:
        return doc["also_audit"]["rows"][-1]
    return last


def requests(args, doc, out):
    if not args.timed_only:
        for r, mode in schedule(args.modes, args.rounds, audit_only=True):
            yield r, mode, doc, out
        if args.also_audit:
            extra = doc["also_audit"] = dict(limit=args.also_audit, rows=[], audited=[])
            folder = out / f"audit-{args.also_audit}"
            folder.mkdir()
            for r, mode in schedule(args.modes, args.rounds, audit_only=True):
                yield r, mode, extra, folder
    if not args.audit_only:
        for r, mode in schedule(args.modes, args.rounds, timed_only=True):
            yield r, mode, doc, out


def prior_trial(args, ids):
    path = args.out / f"{args.case}-t{args.resume}"
    prior = json.loads((path / "run.json").read_text())
    require(prior["kept"] and prior["input_hash"] == digest(ids)
            and (prior["revision"], prior["plan"], prior["prefill"], prior["opt"], prior["qsa"])
            == (REVISION, PLAN, METHOD, OPT, 7), "wrong previous run")
    if args.timed_only:
        reference, folder = selected_audit(prior, path, args.tokens)
        require(set(args.modes) <= set(reference["audited"]), "unaudited timed mode")
        qsa.check_ref(folder, args.case, "direct", (ids, args.tokens), reference["control"])
    scope = (path / ".scope").read_text()
    require(re.fullmatch("[0-9a-f]{32}", scope), "invalid local scope")
    return prior, scope


def set_spec(q, mode):
    cmd = f"Q4 SPEC {mode}"
    q.ask(cmd, cmd)
    q.ask("Q4 SPEC", cmd)


def measure(q, out, doc, args, ids, prior, scope):
    if prior is None:
        qsa.configure(q, 7)  # prepare panels and resident views once after transfer
        q.ask(OPT, OPT)
    else:
        q.ask("Q4 QSA", "Q4 QSA 7")
        board.terminal.header_state(q, "CLEAR")
    q.ask("Q4 OPT", OPT)
    previous = ids if prior else None
    if args.timed_only:
        reference, folder = selected_audit(prior, args.out / f"{args.case}-t{args.resume}", args.tokens)
        doc.update(audited=reference["audited"], control=reference["control"])
        # Never allow a plain response to establish its own reference.
        save(out / f"{args.case}-direct.ref.json", reference["control"])
        source = folder / f"{args.case}-direct.ref.f32"
        (out / source.name).write_bytes(source.read_bytes())
    elif prior and not last_row(prior)["audit"]:
        # Plain checkpoints cannot provide the prefix's audited route digest.
        require(q.clear_session(), "cannot restart audit")
        previous = None
    free = doc["free_before"] = q.memory(COUNT)["free_bytes"]
    active = None
    for r, mode, group, folder in requests(args, doc, out):
        limit = group["limit"]
        audit = r == 0
        if active != audit:
            board.set_mode(q, audit)
            active = audit
        set_spec(q, mode)
        task = board.Arm(f"round{r}-spec{mode}", 2, audit, ("direct",))
        with patch.object(board, "step_input", return_value=(ids, limit)):
            row = board.measure(q, folder, args.case, task, "direct", scope, previous, 0, free)
        row.update(mode=mode, round=r, audit=audit, spec=counters(q, "Q4 SPEC LAST", 4))
        q.ask("Q4 SPEC", f"Q4 SPEC {mode}")
        collect(q, row, 2, OPT)
        row.update(metrics(row))
        identity = row["identity"]
        require(identity["input_hash"] == doc["input_hash"] and identity["limit"] == limit,
                "wrong input or prediction limit")
        if audit:
            require(mode == 0 or group["control"] == identity, "different audited outputs")
            if args.case == "jp" and limit == 400:
                ref = references()[doc["input_hash"]]
                require(all(identity[k] == v for k, v in ref.items()), "published JP output changed")
            group["control"] = identity
            group["audited"].append(mode)
        else:
            require(mode in group["audited"] and all(group["control"][k] == v for k, v in identity.items()),
                    "different timed outputs")
        previous = ids
        group["rows"].append(row)
        save(out / "run.partial", doc)
        print("SPEC_ROW_OK", limit, r, mode, "groups2/4 proposed/accepted", row["spec"],
              "tps", row["tps"], "full_tps", row["full_tps"], flush=True)


def run(args):
    ids = fixture(args.case, args.tokens)
    if args.also_audit:
        board.valid_question(ids, args.also_audit)
    prior, scope = prior_trial(args, ids) if args.resume else (None, secrets.token_hex(16))
    out = args.out / f"{args.case}-t{args.trial}"
    out.mkdir(parents=True, mode=0o700)  # never overwrite a partial run
    doc = dict(case=args.case, revision=REVISION, plan=PLAN, prefill=METHOD, slots=2,
               opt=OPT, qsa=7, input_hash=digest(ids), kept=args.keep_session,
               trial=args.trial, resume=args.resume, modes=args.modes, limit=args.tokens,
               rounds=0 if args.audit_only else args.rounds, rows=[], audited=[])
    save(out / "run.partial", doc)
    failed = None
    with board.client(timeout=90) as q:
        try:
            require(q.hello() == (COUNT, STATE, 1) and q.limits() == (32768, 1024)
                    and q.session_supported(), "unsupported guest")
            q.ask("Q4 SPEC", "Q4 SPEC 0")
            if prior:
                hit = q.session_last(len(ids), len(ids)-len(board.SUFFIX), 2)
                require(hit == last_row(prior)["session"], "different resident session")
            else:
                q.ask("Q4 SESSION LAST", "ERROR Q4 session")
            try:
                measure(q, out, doc, args, ids, prior, scope)
                if args.keep_session:
                    (out / ".scope").write_text(scope)
            finally:
                cleanup = sys.exc_info()[0] is not None or not args.keep_session
                set_spec(q, 0)
                if cleanup:
                    qsa.restore(q, 7)
                else:
                    board.set_mode(q, False)
                    board.terminal.header_state(q, "ON")
                q.ask("Q4 OPT", OPT)
                q.state(STATE)
        except BaseException as exc:
            # A normal context exit still sends DETACH after a failed check.
            failed = exc
    if failed is not None:
        raise failed
    doc["summary"] = summary(doc["rows"])
    save(out / "run.partial", doc)
    (out / "run.partial").replace(out / "run.json")
    print("SPEC_STAGE_OK", out / "run.json", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("case", nargs="?", choices=CASES)
    parser.add_argument("out", nargs="?", type=Path)
    parser.add_argument("--tokens", type=int, default=64)
    parser.add_argument("--also-audit", type=int, metavar="SECOND_LIMIT")
    parser.add_argument("--modes", type=parse_modes, default="0,1,2,3")
    parser.add_argument("--rounds", type=int, default=1)
    parser.add_argument("--trial", type=int, default=1)
    parser.add_argument("--keep-session", action="store_true")
    parser.add_argument("--resume", type=int, metavar="PRIOR_TRIAL")
    parser.add_argument("--offline", action="store_true")
    group = parser.add_mutually_exclusive_group()
    group.add_argument("--audit-only", action="store_true")
    group.add_argument("--timed-only", action="store_true")
    args = parser.parse_args()
    if args.offline:
        if len(sys.argv) != 2:
            parser.error("--offline takes no other arguments")
        return offline()
    if not args.case or not args.out or args.trial < 1 or not 1 <= args.rounds <= 20 or not 2 <= args.tokens <= 1024:
        parser.error("provide CASE OUT, trial >= 1, rounds 1..20 and tokens 2..1024")
    if args.timed_only and not args.resume or args.resume is not None and args.resume < 1:
        parser.error("use --resume PRIOR_TRIAL with a positive trial for --timed-only")
    if args.also_audit is not None and (args.timed_only or not args.tokens < args.also_audit <= 1024):
        parser.error("--also-audit needs an audited run and a second limit above --tokens and <= 1024")
    run(args)


if __name__ == "__main__":
    main()
