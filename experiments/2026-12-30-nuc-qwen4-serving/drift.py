"""Locate reference differences without relaxing the strict experimental gate."""
import argparse
from collections import Counter
import hashlib
import json
import math
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import diagnose
import serving
from channel import EOG, VOCAB, top_two
from q8study import (Replay, collect, inputs_for, previous, read_rows, require)
from trace import tensors


def interval_replay(root, raw):
    """Check physical observations only. This is never a Mac conformance pass."""
    case = serving.CODE
    folder = root / case
    configurations = serving.configurations()
    saved = read_rows(folder)
    history = previous()
    inputs = inputs_for(history, [case], {case: (serving.PROMPT, serving.DIGEST)},
                        None if raw else saved, limit=128)
    rows, meta = collect(Replay(folder / "wire.log"), folder,
                         list(serving.schedule(case, configurations)), inputs, history,
                         saved=saved, raw=raw, setup=serving.joint.setup, observe=serving.observed)
    return dict(meta=meta, **serving.summarize(rows, case, configurations))


def differences(a, b):
    a, b = memoryview(a).cast("B"), memoryview(b).cast("B")
    require(len(a) == len(b) and len(a) % 4 == 0, "unaligned tensors")
    x, y = memoryview(a).cast("f"), memoryview(b).cast("f")
    p, q = memoryview(a).cast("I"), memoryview(b).cast("I")
    diff = [i for i, (u, v) in enumerate(zip(p, q, strict=True)) if u != v]
    if not diff:
        return None
    require(all(math.isfinite(x[i]) and math.isfinite(y[i]) for i in diff), "non-finite difference")
    samples = []
    peak = max(diff, key=lambda i: abs(x[i] - y[i]))
    for i in dict.fromkeys([diff[0], peak]):
        samples.append([i, f"{p[i]:08x}", f"{q[i]:08x}"])
    return dict(count=len(diff), width=len(x), max_abs=abs(x[peak] - y[peak]), samples=samples)


def scores(folder, row):
    result = []
    changes = []
    first = None
    sizes = 4*VOCAB
    at = len(row["input"]) - 1
    mac_hash, rust_hash = hashlib.sha256(), hashlib.sha256()
    lines = (folder / "mac.txt").read_text().splitlines()
    with (folder / "all.f32").open("rb") as mac, (folder / "rust.f32").open("rb") as rust:
        for pos, (line, expected) in enumerate(zip(lines, row["tokens"], strict=True), at):
            parsed = re.fullmatch(r"TOKEN (\d+) (\d+) (\d+) ([0-9a-f]{8}) ([0-9a-f]{8})", line)
            require(parsed and int(parsed[1]) == pos, "Mac position")
            candidate = [int(parsed[2]), int(parsed[3]), parsed[4], parsed[5]]
            x, y = mac.read(sizes), rust.read(sizes)
            require(len(x) == len(y) == sizes, "truncated output")
            mac_hash.update(x)
            rust_hash.update(y)
            if pos == at:
                first = hashlib.sha256(x).hexdigest()
            require(list(top_two(x)) == candidate, "wrong Mac scores")
            if x != y:
                require(list(top_two(y)) == expected, "wrong Rust scores")
                changes.append(dict(pos=pos, **differences(x, y)))
            else:
                require(candidate == expected, "incorrect logged predictions")
            result.append(candidate)
        require(not mac.read(1) and not rust.read(1), "extra scores")
    require(rust_hash.hexdigest() == row["stats"]["logits"], "host Rust differs from the NUC")
    return dict(input=row["input"], revision=row["revision"], case=row["case"], limit=row["limit"],
                tokens=result, sha256=first, logits=mac_hash.hexdigest(), rust=rust_hash.hexdigest(),
                eog=result[-1][0] in EOG, differences=changes)


def expected_disagreement(row, mac):
    for k in ("revision", "input", "case", "limit", "eog", "sha256"):
        require(row[k] == mac[k], "different case or first score")
    diff = []
    for pos, (left, right) in enumerate(zip(mac["tokens"], row["tokens"], strict=True),
                                        len(row["input"]) - 1):
        require(left[:2] == right[:2], "top two IDs differ")
        if left != right:
            diff.append(pos)
    require(diff == [115], "unexpected positions in top two")
    require(mac["logits"] != row["stats"]["logits"] == mac["rust"], "lost mismatch evidence")
    require(mac["logits"] == "88f4d4df0a006624c89ccaf786afb9949308414c9f685fe8b1cb6c31cd5bbb4e"
            and mac["rust"] == "da2881466e4dea409490f78143c29c573073acb6da86323ff64db91ff168bdab"
            and mac["tokens"][39] == [44504, 93183, "41d9cda8", "41be10a7"]
            and row["tokens"][39] == [44504, 93183, "41d9cd84", "41be0f93"],
            "not the recorded reference discrepancy")
    require([(r["pos"], r["count"], r["width"]) for r in mac["differences"]]
            == [(115, 246399, VOCAB)], "different full-vocabulary discrepancy")
    return diff


def compare_traces(folder, position=115):
    host = dict(tensors(folder / "rust.bin"))
    checked, seen, first = 0, Counter(), {}
    for key, a in tensors(folder / "mac.bin"):
        # The final mixer has layer -1 in the model and no separate output norm.
        b = host.get((position, 40, "hc_mixed", 1) if key == (position, 40, "result_norm", 1) else key)
        if b is None or len(b) != len(a):
            continue
        pos, layer, name, occurrence = key
        require(pos == position, "wrong trace position")
        checked += 1
        if a.tobytes() == b.tobytes():
            continue
        seen[name] += 1
        if name not in first:
            first[name] = dict(layer=layer, occurrence=occurrence, name=name, **differences(a, b))
    require(checked == 958 and seen == {"result_norm": 1}, "unexpected trace evidence")
    return dict(compared=checked, affected=seen, onset=list(first.values()))


def verify(root, record=False, raw=False):
    report = interval_replay(root, raw or record)
    folder = root / "diagnose"
    row = diagnose.verify_control(root, raw=raw or record)
    if raw or record:
        data = scores(folder, row)
        traces = compare_traces(folder)
    else:
        data = json.loads((folder / "mac-discrepancy.json").read_text())
        traces = json.loads((folder / "trace.json").read_text())
    diff = expected_disagreement(row, data)
    require(traces["compared"] == 958 and traces["affected"] == {"result_norm": 1}
            and len(traces["onset"]) == 1 and traces["onset"][0]["count"] == 611,
            "unexpected trace report")
    head = json.loads((folder / "head.json").read_text())
    require(head == dict(matched_inputs=[2048, 2048], matched_scores=[VOCAB, VOCAB],
                         changed_bytes=[[21, 10, 48, 47]]), "not the paired last-layer replay")
    report["mac_bits_match"] = False
    report["top_two_changed_positions"] = diff
    report["scope"] = "diagnostic only, strict comparison failed"
    for name, obj in (("mac-discrepancy.json", data), ("trace.json", traces),
                      ("measured.json", report)):
        path = folder / name
        if record:
            with path.open("x") as f:
                print(json.dumps(obj, ensure_ascii=False, indent=2, allow_nan=False), file=f)
        require(json.loads(path.read_text()) == obj, f"{name} changed")
    return report, data, traces


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("--record", action="store_true", help="locally summarize all frozen raw files once")
    p.add_argument("--raw", action="store_true", help="verify original per-position score and trace files")
    p.add_argument("--long", action="store_true", help="also replay the separate long regression")
    p.add_argument("--run-long", action="store_true",
                   help="run the separate regression on an already verified physical target")
    args = p.parse_args()
    require(not (args.run_long and args.record), "record the mismatch before running new work")
    report, data, traces = verify(args.root, record=args.record, raw=args.raw)
    print("REFERENCE_MISMATCH", report["top_two_changed_positions"], data["differences"][:2])
    print("NUC_ONLY", report["comparison"])
    print("TRACE", traces["compared"], traces["onset"][0])
    if args.long or args.run_long:
        result = serving.evaluate(args.root, serving.LONG, serving.configurations(),
                                  live=args.run_long, raw=args.raw)
        print("LONG_REGRESSION", result["comparison"])
