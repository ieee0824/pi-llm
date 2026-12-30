"""Check the 23 Q8 modes against all three HC options, without ranking them."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import mixers
from q8study import execute, KERNELS, require, Trial, verify_summary
import terminal

CASE = "edge15"
MODES = (*KERNELS, *(prefix+mode for mode in KERNELS for prefix in ("r-", "j-")),
         "k-tvfast", "g-tvfast", "p-tvfast", "kg-tvfast", "kp-tvfast")
METHODS = ("mixq4", "mixb4", "mix4")


def trials():
    require(set(MODES) == set(terminal.Q8_PLANS) and METHODS == terminal.MIX_PREFILL,
            "terminal options changed")
    return [Trial(CASE, (mode, method)) for method in METHODS for mode in MODES]


def observe(q, row, replay):
    mixers.observe(q, row, replay)
    mode = row["mode"]
    require(row["case"] == CASE and row["audit"] and row["twos"] == 1 and row["fours"] == 3
            and row["skipped"] == 0 and len(row["tokens"]) == 2, "boundary input")
    lines = terminal.batch_status(q, mode, (row["method"], row["twos"], row["fours"]))
    expected = 1 + int(mode in terminal.EXPERT_GROUPS or mode in terminal.JOINT)
    require(len(lines) == expected, "missing read-only counts")
    if replay:
        require(row["status"] == lines, "changed status")
    else:
        row["status"] = lines


def evaluate(root, *, live=False, raw=False):
    path = root / "options"
    rows, meta = execute(path, trials(), (), {}, False, live, raw, None,
                         setup=mixers.setup, observe=observe)
    require(len(rows) == len({(r["mode"], r["method"]) for r in rows}) == 69
            and meta["full_predictions"] == 138 and meta["full_positions"] == 1104,
            "incomplete coverage")
    recorded = {k:{r["stats"][k] for r in rows} for k in ("routes", "logits")}
    require(all(len(values) == 1 for values in recorded.values()), "different outputs")
    summary = dict(meta=meta, case=CASE, modes=MODES, methods=METHODS,
                   digests={k:next(iter(v)) for k, v in recorded.items()})
    verify_summary(path, summary, live)
    return summary


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("root", type=Path)
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    a = p.parse_args()
    # The whole comparison is independent of this compatibility check.
    mixers.run(a.root, "confirm", raw=a.raw)
    result = evaluate(a.root, live=a.run, raw=a.raw)
    print("Q4_MIXER_OPTIONS_OK", result["meta"]["requests"], result["meta"]["full_predictions"])
