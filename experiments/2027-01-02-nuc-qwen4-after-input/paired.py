"""Direct 4K replay with the launcher's real, request-local Mac draft policy."""
import argparse
from contextlib import nullcontext
from pathlib import Path
import secrets
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from probe import (COUNT, STATE, client, common, digest, observe, prepare,
                   ready, require, save, terminal, validate)
from diagnose import read
import opencode_draft


def plan(case, guide_path, data):
    series = prepare(case, guide_path)
    order = "ABBA" if case == "inventory" else "BAAB"
    seed, prompt = series[8:10]
    ref = read(data / case / "run.json")["rows"][9]
    require(ref["skipped"] == 4096 and ref["inputs"] == 4225 and ref["predictions"] == 65
            and ref["input_hash"] == digest(prompt[2]) and not ref["eog"], "missing 4K reference")
    seq = [seed] + [(arm, i, *prompt[2:]) for i, arm in enumerate(order, 1)] + [series[-1]]
    return seq, ref["top2_hash"]


def run(case, seq, expected, out):
    helper = opencode_draft.OpenCodeDraft("utility")
    helper.target = tuple(terminal.vocabulary())
    helper.overlap = opencode_draft.OVERLAP_DEFAULT
    require(helper.overlap, "launcher changed")
    out.mkdir(mode=0o700, parents=True)
    doc = dict(case=case, policy=helper.policy, rows=[])
    save(out / "run.partial", doc)
    with client(timeout=30) as q:
        ready(q)
        require(q.guide_state() and terminal.input_plan(q) == (16, 127), "unexpected guest")
        helper.probe(q)
        require(helper.enabled, "no helper")
        scope = secrets.token_hex(16)
        previous = []
        try:
            for spec in seq:
                arm, _, ids, _, _ = spec
                if arm == "restore":
                    require(q.clear_session(), "private cleanup")
                    previous, scope = [], secrets.token_hex(16)
                with helper.request() if arm == "B" else nullcontext() as drafter:
                    row = observe(q, spec, scope, True, drafter)
                    row["spec"] = terminal.spec_counts(q)
                    if arm == "B" and drafter.ready is not None and helper.worker:
                        row["helper"] = helper.worker.stats()
                doc["rows"].append(row)
                save(out / "run.partial", doc)
                print(arm, row["reason"], row["skipped"], "%.4fs" % row["first_s"],
                      "%.4fs" % row["decode_s"], row["spec"], flush=True)
                require(helper.enabled and row["lcp"] == common(previous, ids), "helper or prefix")
                if arm != "B":
                    validate(row)
                    require(not any(row["spec"]), "unexpected speculation")
                if arm in ("A", "B"):
                    require(row["skipped"] == 4096 and row["reason"] == "hit"
                            and row["predictions"] == 65 and not row["eog"]
                            and row["top2_hash"] == expected, "replay differs")
                previous = ids
        finally:
            require(q.clear_session(), "cleanup")
            q.ask("Q4 SESSION LAST", "ERROR Q4 session")
            q.ask("Q4 SPEC", "Q4 SPEC 0")
            q.state(STATE)
            require(q.guide_state() and q.status() == (COUNT, 1, 1), "unexpected final state")
    (out / "run.partial").replace(out / "run.json")
    print("DETACHED", case, len(doc["rows"]))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("case", choices=("inventory", "calendar"))
    p.add_argument("guide", type=Path)
    p.add_argument("data", type=Path)
    p.add_argument("--measure", action="store_true")
    args = p.parse_args()
    sequence, expected = plan(args.case, args.guide, args.data)
    print("plan", [s[0] for s in sequence])
    if args.measure:
        run(args.case, sequence, expected, args.data / ("draft-" + args.case))
