"""Recheck saved synthetic runs and export counters, durations and digests only."""
import argparse
import hashlib
import json
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import board
from channel import VOCAB


def collect(out, *, development=False):
    """The source directory is private. Export no wire traces, text or token lists."""
    slots = None if development else json.loads((out / "slots.json").read_text())
    if not development:
        board.require(slots in (1, 2), "slot count")
    groups = [("smoke", "smoke"), ("dev4k", "dev4k")]
    if not development:
        groups += [(case, stage) for case in board.PRIMARY for stage in ("parity", "timing")]
        groups += [(case, case) for case in ("edge8k", "edge32k")]
    runs = {}
    references = {}
    for case, stage in groups:
        by_arm = runs.setdefault(case, {})
        for task in board.arms(case, stage, slots, 4):
            saved = json.loads((out / f"{case}-{task.name}.json").read_text())
            board.require((saved["case"], saved["arm"], saved["slots"], saved["audit"],
                           saved["plan"], saved["prefill"], saved["revision"]) ==
                          (case, task.name, task.slots, task.audit, board.PLAN, board.METHOD,
                           board.REVISION), "configuration changed")
            rows = []
            previous = None
            for step, row in zip(task.steps, saved["rows"], strict=True):
                ids, limit = board.step_input(case, step)
                item = row["identity"]
                key = board.digest(ids)
                board.require(row["step"] == step and item["input_hash"] == key and
                              row["inputs"] == len(ids) and item["limit"] == limit and
                              row["entered"] == row["restored"] and all(row["entered"]),
                              "input or state changed")
                if step == "other":
                    previous = None
                expected = board.expected_skip(previous, ids, task.slots)
                if task.name == "fixed" and previous is not None:
                    expected = 16
                board.require(row["skipped"] == expected, "different skip count")
                previous = ids
                if task.audit:
                    label = "follow" if step in ("other", "repeat") else step
                    path = out / f"{case}-{label}.ref.f32"
                    board.require(path.stat().st_size == VOCAB*4 and
                                  hashlib.sha256(path.read_bytes()).hexdigest() == item["first"],
                                  "raw score mismatch")
                if key not in references:
                    references[key] = {k: item[k] for k in ("eog", "predictions", "limit")}
                ref = references[key]
                for k in ("eog", "predictions", "limit") + (("first", "logits", "routes") if task.audit else ()):
                    board.require(ref.setdefault(k, item[k]) == item[k], f"{case} {step} {k}")
                entry = {k: row[k] for k in (
                    "step", "inputs", "predictions", "visible", "skipped", "used_bytes",
                    "first_s", "total_s", "wall_s", "tps")}
                entry["simd_restored"] = sum(row["restored"])
                entry["input_hash"] = key
                rows.append(entry)
            by_arm[task.name] = rows
    return dict(revision=board.REVISION, mode=board.PLAN, prefill=board.METHOD,
                slots=slots, references=references, runs=runs)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--development", action="store_true")
    args = parser.parse_args()
    print(json.dumps(collect(args.out, development=args.development), allow_nan=False, indent=2))
