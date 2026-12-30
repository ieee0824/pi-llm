"""Reproduce the recorded Q8 series in order, without contacting the NUC."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys

ROOT = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(ROOT / "2026-12-29-nuc-qwen-moe"))
import terminal
from layout import require


def study(name):
    return ROOT / ("2026-12-30-nuc-qwen4-" + name)


PLAN = (
    ("q8", study("q8") / "reproduce.py", ("h",), "Q8_DEFAULT"),
    ("joint", study("q8") / "reproduce.py", ("j",), "JOINT_DEFAULT"),
    ("serving", study("serving") / "tables.py", (), None),
    ("block4", study("block4") / "summarize.py", (), "BLOCK_DEFAULT"),
    ("route-reuse", study("route-reuse") / "tables.py", (), None),
    ("expert-pair", study("expert-pair") / "report.py", (), "EXPERT_DEFAULT"),
    ("hc-batch", study("hc-batch") / "report.py", (), "MIX_DEFAULT"),
    ("combined", study("combined") / "platform_evidence.py",
     (study("combined") / "results", "--tables"), None),
    ("matrix-cost", study("matrix-cost") / "weight_cost.py", (), None),
)


def check(name, script, args, default):
    folder = study(name)
    actual = subprocess.check_output([sys.executable, "-I", "-B", script, *args])
    expected = (folder / "tables.md").read_bytes()
    require(actual == expected, f"table mismatch in {name}")
    result = folder / "results"
    evidence = ""
    if default is not None:
        summary = json.loads((result / "confirm/summary.json").read_text())
        selected = tuple(summary["selected"])
        require(selected == getattr(terminal, default), f"terminal default mismatch in {name}")
        evidence = " / ".join(selected)
    elif name == "serving":
        # tables.py requires the documented failure including its exact location.
        evidence = "known Mac score difference at position 115 (intervals)"
    elif name == "combined":
        for case in ("dedup", "platform", "long2032"):
            path = ("diagnose/measured.json" if case == "platform" else case + "/summary.json")
            summary = json.loads((result / path).read_text())
            if case == "platform":
                require(summary["reference"] == "failed" and summary["comparison"]["result"] == "uncertain",
                        "external discrepancy must not pass")
                evidence = "known Mac score difference at position 136 (platform)"
            require(tuple(summary["chosen"]) == terminal.MIX_DEFAULT, "combined default")
    elif name == "matrix-cost":
        evidence = "uses the same combined trials"
    if name == "hc-batch":
        checked = subprocess.check_output([sys.executable, "-I", "-B",
                                           folder / "check_options.py", result])
        require(checked.strip() == b"Q4_MIXER_OPTIONS_OK 69 138", "HC options")
    count = predictions = audited = 0
    for path in sorted(result.glob("*/runs.jsonl")):
        for row in map(json.loads, path.read_text().splitlines()):
            count += 1
            predictions += len(row["tokens"])
            if row["audit"]:
                audited += len(row["tokens"])
    print(f"{name:12} {hashlib.sha256(actual).hexdigest()[:12]}  {count:3} requests  "
          f"{predictions:5} predictions  {audited:4} audited  {evidence}".rstrip(), flush=True)
    return count, predictions, audited


def main():
    counts = [check(*item) for item in PLAN]
    requests, predictions, audited = map(sum, zip(*counts, strict=True))
    print(f"Recorded requests {requests:,}, predictions {predictions:,}, "
          f"fully audited predictions {audited:,} ({audited*248320:,} scores)")


if __name__ == "__main__":
    main()
