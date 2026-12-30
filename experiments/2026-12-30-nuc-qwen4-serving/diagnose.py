"""Recheck the legacy one-thread runtime, without batching or prefix reuse."""
import argparse
import json
from pathlib import Path

import sys
sys.path.insert(0, str(Path(__file__).resolve().parent))
import serving
from analyze import Replay, check_answer, replay_one
from bench import clear_template, match, measure
from q8study import COUNT, client, clock, hello, read_rows, require, verify


def anchor(root):
    controls = [r for r in read_rows(root / serving.CODE)
                if r["case"] == serving.CODE and r["audit"]]
    require(len(controls) == 2 and [r["mode"] for r in controls] == ["pfast", "tvfast"],
            "code audit controls")
    a, b = controls
    match(a, b)
    require(len(a["input"]) == 77 and a["limit"] == 128, "diagnostic input")
    return a


def baseline(q, folder, ref, *, row=None, raw=False):
    hello(q, COUNT)
    clear_template(q)
    hz = clock(q)
    spec = (ref["case"], "base", 1, True, 0)
    payload = folder / "base.f32"
    if row is None:
        row, scores = measure(q, spec, (ref["input"], ref["limit"]), hz)
        with payload.open("xb") as f:
            f.write(scores)
        with (folder / "base.json").open("x") as f:
            print(json.dumps(row, separators=(",", ":"), allow_nan=False), file=f)
    else:
        require(tuple(row[k] for k in ("case", "mode", "width", "audit", "iteration")) == spec
                and row["hz"] == hz, "not a legacy execution")
        check_answer(row)
        replay_one(q, row)
        if raw:
            scores = payload.read_bytes()
            verify(row, scores)
            case = ref["case"]
            require(case in (serving.CODE, "platform"), "unexpected diagnostic input")
            require(scores == (folder.parent / case / f"{case}.f32").read_bytes(),
                    "first vocabulary array mismatch")
    q.ask("Q4 MODE pfast 4 0", "Q4 MODE pfast 4 0")
    q.ask("Q4 PREFILL", "Q4 PREFILL off 0 0")
    q.state()
    match(row, ref)
    return row


def verify_control(root, *, live=False, raw=False):
    return check_control(root, anchor(root), live=live, raw=raw)


def check_control(root, ref, *, live=False, raw=False):
    folder = root / "diagnose"
    wire = folder / "base.log"
    if live:
        folder.mkdir(exist_ok=True)
        with wire.open("x") as f, client(120, f) as q:
            baseline(q, folder, ref)
    q = Replay(wire)
    row = baseline(q, folder, ref, row=json.loads((folder / "base.json").read_text()), raw=raw)
    q.end()
    return row


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    args = p.parse_args()
    result = verify_control(args.root, live=args.run, raw=args.raw)
    print("Q4_BASE_OK", len(result["tokens"]), result["stats"]["logits"])
