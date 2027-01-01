"""Paired NUC trials with a fresh draft model per request.

Use jp or code OUT --helper PATH --model PATH --modes off,eager,select,pair
--tokens 128 --rounds 2. Keep OUT private (contains first-score bytes).
"""
import argparse
from contextlib import nullcontext
import json
from pathlib import Path
import secrets
import sys
import time
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE), str(HERE.parent / "2027-01-01-nuc-qwen4-spec")]
import bench_spec as spec
from bench_spec import COUNT, METHOD, OPT, PLAN, REVISION, STATE, board, collect, counters, digest, qsa, require, save

# Numeric classes reuse SPEC accounting. On-board proposal remains off.
from small import POLICIES as DRAFT_POLICIES
# Keep the numeric tags of the archived timing rows stable.
POLICIES = ("off", *DRAFT_POLICIES[:6], "large", *DRAFT_POLICIES[6:])
TASK = ("\nImplement a Python function longest_streak(days) for unsorted integer day numbers. "
        "Return the longest run of distinct consecutive days as (start, end), breaking ties "
        "by the earliest start. Return None for empty input. Include ten pytest tests. Return code only.")
ANAGRAMS = ("\nImplement group_anagrams(words) in Python. Ignore case but retain the original "
            "spelling and duplicates. Keep groups in order of first appearance and preserve "
            "word order inside each group. Include ten pytest tests. Return code only.")
CSV = ("\nWrite a Python function totals(csv_text) returning total integer quantity per SKU "
       "in a dict. Use the csv module. The first row is sku,quantity. Ignore blank SKUs "
       "and malformed quantities, and support quoted commas. Include ten pytest tests. Code only.")
BRACKETS = ("\nImplement a Python function balanced(text) that checks matching nested parentheses, "
            "square brackets and braces, ignoring other characters. Include ten pytest tests "
            "covering boundary cases. Code only.")


def metrics(row):
    # SPEC modes 4 and 5 in the old firmware were forced diagnostic probes.
    return spec.metrics(dict(row, mode=min(row["mode"], 3)))


def modes(value):
    names = value.split(",")
    if not set(names) <= set(POLICIES) or len(names) != len(set(names)) or "off" not in names:
        raise argparse.ArgumentTypeError("list distinct policies including off")
    return [POLICIES.index(k) for k in names]


def fixture(case, limit):
    tasks = {"code": (TASK, " cedar"), "anagrams": (ANAGRAMS, " maple"), "csv": (CSV, " elm"),
             "brackets": (BRACKETS, " oak")}
    if case not in tasks:
        return spec.fixture(case, limit)
    prompt, marker = tasks[case]
    _, ids = board.fill(4182, "Ignore the labels.", prompt, marker)
    board.valid_question(ids, limit)
    key = digest(ids)
    require(key not in spec.references(), "duplicate session fixture")
    for tag in ("spec", "q8-pv", "qsa"):
        path = HERE.parent / f"2027-01-01-nuc-qwen4-{tag}" / "samples.json"
        for run in json.loads(path.read_text())["runs"].values():
            rows = run["rows"] if isinstance(run, dict) else run
            require(all(r["identity"]["input_hash"] != key for r in rows), "duplicate code fixture")
    return ids


def published(case, ids, limit):
    # Match full JP audits at 64 and 400. First logits are cap-independent.
    if case != "jp":
        return {}
    ref = spec.references()[digest(ids)]
    if limit == 400:
        return ref
    if limit == 64:
        return json.loads((spec.HERE / "samples.json").read_text())["runs"]["jp-t1"]["control"]
    return {"first": ref["first"]}


def helper(args, policy):
    if policy == "off":
        return nullcontext(None)
    from small import SmallDraft
    if policy == "large":
        return SmallDraft(args.helper, args.larger_model, "pipeline")
    return SmallDraft(args.helper, args.model, policy)


def measure(q, out, args, doc, ids):
    qsa.configure(q, 7)
    q.ask(OPT, OPT)
    control = published(args.case, ids, args.tokens)
    free = doc["free_before"] = q.memory(COUNT)["free_bytes"]
    scope, previous, active = secrets.token_hex(16), None, None
    for rnd, mode in spec.schedule(args.modes, args.rounds, args.audit_only):
        audit, policy = rnd == 0, POLICIES[mode]
        if active != audit:
            board.set_mode(q, audit)
            active = audit
        if args.cold and not audit:
            require(q.clear_session(), "could not drop input checkpoint")
            previous = None
        task = board.Arm(f"round{rnd}-{policy}", 2, audit, ("direct",))
        original, timings = q.decode, {}

        def decode(*a, **kw):
            # Inside board.measure's wall clock, including startup, priming
            # before ASK, the complete channel exchange and helper teardown.
            start = time.monotonic()
            with helper(args, policy) as draft:
                result, raw = original(*a, **kw, drafter=draft)
                timings.update(pre_ask_s=result["ask_s"] - start,
                               draft=draft.stats() if draft is not None else {})
            return result, raw

        with patch.object(board, "step_input", return_value=(ids, args.tokens)), \
                patch.object(q, "decode", new=decode):
            row = board.measure(q, out, args.case, task, "direct", scope, previous, 0, free)
        row.update(timings, mode=mode, policy=policy, round=rnd, audit=audit,
                   spec=counters(q, "Q4 SPEC LAST", 4))
        if mode:
            _, triples, proposed, _ = row["spec"]
            require((timings["draft"]["proposed"], timings["draft"]["triples"]) ==
                    (proposed, triples), "host/guest proposal count mismatch")
        q.ask("Q4 SPEC", "Q4 SPEC 0")
        collect(q, row, 2, OPT)
        row.update(metrics(row), wall_tps=row["visible"]/row["wall_s"],
                   wall_first_s=row["pre_ask_s"] + row["first_s"])
        identity = row["identity"]
        require(identity["input_hash"] == doc["input_hash"] and identity["limit"] == args.tokens,
                "different input")
        if not doc["rows"]:
            require(audit and mode == 0 and all(identity[k] == v for k, v in control.items()),
                    "published JP reference changed")
            doc["control"] = identity
        if audit:
            require(identity == doc["control"], "different audited logits, routes or predictions")
        else:
            require(all(doc["control"][k] == v for k, v in identity.items()), "different timed response")
        previous = ids
        doc["rows"].append(row)
        save(out / "run.partial", doc)
        print("SMALL_ROW_OK", rnd, policy, row["spec"], "tps", row["tps"],
              "wall_tps", row["wall_tps"], "draft", row["draft"], flush=True)


def run(args):
    ids = fixture(args.case, args.tokens)
    out = args.out / f"{args.case}-t{args.trial}"
    out.mkdir(mode=0o700, parents=True)
    doc = dict(case=args.case, revision=REVISION, plan=PLAN, prefill=METHOD, slots=2,
               qsa=7, opt=OPT, spec=0, input_hash=digest(ids), limit=args.tokens,
               trial=args.trial, cold=args.cold, modes=[POLICIES[i] for i in args.modes],
               rounds=0 if args.audit_only else args.rounds, rows=[])
    save(out / "run.partial", doc)
    failed = None
    with board.client(timeout=90) as q:
        try:
            require(q.hello() == (COUNT, STATE, 1) and q.limits() == (32768, 1024)
                    and q.session_supported(), "unsupported guest")
            q.ask("Q4 DRAFT", "Q4 DRAFT 1 3")
            q.ask("Q4 SPEC", "Q4 SPEC 0")
            q.ask("Q4 SESSION LAST", "ERROR Q4 session")
            try:
                measure(q, out, args, doc, ids)
            finally:
                qsa.restore(q, 7)
                q.ask("Q4 OPT", OPT)
                q.ask("Q4 SPEC", "Q4 SPEC 0")
                q.state(STATE)
        except BaseException as exc:
            failed = exc  # Normal client exit sends DETACH before re-raising.
    if failed is not None:
        raise failed
    doc["summary"] = {POLICIES[int(k)]: v for k, v in spec.summary(doc["rows"]).items()}
    for name, summary in doc["summary"].items():
        rows = [r for r in doc["rows"] if not r["audit"] and r["policy"] == name]
        for key in ("wall_tps", "wall_first_s", "pre_ask_s"):
            summary[key] = board.spread([r[key] for r in rows])
    save(out / "run.partial", doc)
    (out / "run.partial").replace(out / "run.json")
    print("SMALL_STAGE_OK", out / "run.json", flush=True)


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    cases = ("smoke", "jp", "code", "anagrams", "csv", "brackets")
    p.add_argument("case", nargs="?", choices=cases)
    p.add_argument("out", nargs="?", type=Path)
    p.add_argument("--helper", type=Path)
    p.add_argument("--model", type=Path)
    p.add_argument("--larger-model", type=Path, help="1.5B draft for the large comparison")
    p.add_argument("--tokens", type=int, default=128)
    p.add_argument("--modes", type=modes, default="off,eager,select,pair")
    p.add_argument("--rounds", type=int, default=2)
    p.add_argument("--trial", type=int, default=1)
    p.add_argument("--cold", action="store_true", help="drop NUC checkpoints before every timed request")
    p.add_argument("--audit-only", action="store_true")
    p.add_argument("--offline", action="store_true", help="inspect input IDs locally without the board")
    args = p.parse_args()
    if args.offline:
        for case in cases:
            ids = fixture(case, args.tokens)
            print(case, len(ids), board.points(ids, 2), digest(ids))
        print("SMALL_PROMPTS_OK")
        return
    if not args.case or not args.out or args.trial < 1 or not 1 <= args.rounds <= 20 or not 3 <= args.tokens <= 1024:
        p.error("provide CASE OUT, trial >= 1, rounds 1..20 and tokens 3..1024")
    if any(args.modes) and not all(path and path.is_file() for path in (args.helper, args.model)):
        p.error("provide --helper and --model files")
    if POLICIES.index("large") in args.modes and (
            not args.larger_model or not args.larger_model.is_file() or args.larger_model.samefile(args.model)):
        p.error("provide a separate --larger-model")
    run(args)


if __name__ == "__main__":
    main()
