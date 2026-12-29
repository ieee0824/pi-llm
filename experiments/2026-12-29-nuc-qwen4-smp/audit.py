"""Replay the complete study and match scores/routes across separate connections.

No network connection. By default, check the saved Mac reference runs too.
Use --raw with the local build directory for re-encoding and first-logit files.
"""
import argparse
from collections import Counter
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE), str(HERE.parent / "2026-12-29-nuc-qwen4-panels")]
from analyze import read_stage, probe_summary
from bench import SELECTED, STAGES, match
from layout import require
from prepare import check as check_pack
from report import receipt

REFERENCES = ("check", "long", "confirm")


def compare_reference(rows, checks):
    """Mac stores model scores, but no CPU scheduling or internal route trace."""
    targets = {r["case"]: r for r in rows if r["audit"]}
    require(targets and set(targets) == set(checks), "missing or unexpected reference")
    count = 0
    for case, r in targets.items():
        check = checks[case]
        ref = check["reference"]
        match(ref, r)
        require(ref["logits"] == r["stats"]["logits"], "different Mac vocabulary digest")
        for key in ("first_logits", "all_logits", "all_top_two", "same_eog", "same_text"):
            require(check[key] is True, "reference did not pass: " + key)
        count += len(ref["tokens"])
    return count


def cross(rows, by_case, details):
    """Every timed result must also have an audited run of that exact plan."""
    for r in rows:
        key = r["case"]
        cfg = (key, r["mode"], r["width"])
        if r["audit"]:
            if key not in by_case:
                by_case[key] = r
            details.add(cfg)
        require(key in by_case and cfg in details, f"missing audit for {cfg}")
        match(r, by_case[key])


def audit(path, through, winner, raw=False, *, references=True, previous=None):
    n = STAGES.index(through) + 1
    require(bool(winner) == (through in SELECTED), "missing or unexpected winner")
    probes = probe_summary(path / "probes")
    data = dict(transfer=receipt([path / "transfer.log"]), probe_hz=probes["hz"],
                by_stage={}, winner=winner)
    by_case = {}
    if previous:
        earlier, _ = read_stage(previous / "check", "check")
        cross(earlier, by_case, set())
        if references:
            compare_reference(earlier, json.loads((previous / "ref-check/result.json").read_text()))
    details = set()
    counts = Counter()
    mac_count = 0
    for stage in STAGES[:n]:
        if stage == "panels":
            data["pack"] = check_pack(path / "prepare")
        rows, meta = read_stage(path / stage, stage, winner if stage in SELECTED else None, raw)
        cross(rows, by_case, details)
        if references and stage in REFERENCES:
            doc = json.loads((path / ("ref-" + stage) / "result.json").read_text())
            mac_count += compare_reference(rows, doc)
        fields = ("n", "detailed", "predictions", "audited_predictions", "audited_positions")
        part = {field: meta[field] for field in fields}
        counts.update(part)
        data["by_stage"][stage] = part
    data.update(totals=dict(counts), mac_predictions=mac_count if references else None,
                audited_configurations=len(details), prompts=sorted(by_case))
    return data


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("path", type=Path)
    p.add_argument("--through", choices=STAGES, default="serving")
    p.add_argument("--winner")
    p.add_argument("--raw", action="store_true")
    p.add_argument("--nuc-only", action="store_true",
                   help="skip Mac reference runs while they are being collected")
    p.add_argument("--previous", type=Path, help="SMP 1 check and ref-check folders")
    a = p.parse_args()
    report = audit(a.path, a.through, a.winner, a.raw, references=not a.nuc_only,
                   previous=a.previous)
    print(json.dumps(report, indent=2, allow_nan=False))
