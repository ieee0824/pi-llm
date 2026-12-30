"""Replay the failed Mac check separately. The primary result stays unresolved."""
import argparse
import json
import struct
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import platform_control as pc
from platform_control import c, require
import drift
from q8study import render

# Never allow a diagnostic result to create the normal stage evidence.
POS = 136
FILES = ("differences.json", "trace.json", "head.json", "measured.json")


def save(path, data, record):
    if record:
        with path.open("x") as output:
            print(json.dumps(data, ensure_ascii=False, indent=2, allow_nan=False), file=output)
    require(json.loads(path.read_text()) == data, f"changed {path.name}")


def f32(v):
    return struct.unpack("<f", struct.pack("<f", v))[0]


def block(x):
    require(len(x) == 32, "Q8_0 group")
    peak = max(map(abs, x))
    scale = f32(peak / 127)
    inv = f32(1/scale) if scale else 0.
    y = [f32(v * inv) for v in x]
    prepared = struct.pack("<e32b", scale, *map(round, y))
    return dict(peak=peak, scale=scale, inv=inv, prepared=prepared, scaled=y)


def crossings(folder, head):
    # Independent arithmetic check of the bytes reported by the GGML kernel.
    u = dict(drift.tensors(folder/"mac.bin"))[POS, 40, "result_norm", 1]
    v = dict(drift.tensors(folder/"rust.bin"))[POS, 40, "hc_mixed", 1]
    require(len(u) == len(v) == 2048, "wrong output width")
    changes = []
    details = []
    for group in range(64):
        start = 32 * group
        a, b = (block(x[start:start+32]) for x in (u, v))
        for j, (x, y) in enumerate(zip(a["prepared"], b["prepared"], strict=True)):
            if x == y:
                continue
            changes.append([group, j, x, y])
            data = dict(group=group, byte=j, peaks=[a["peak"], b["peak"]],
                        scales=[a["scale"], b["scale"]], encoded=[x, y])
            if j >= 2:
                i = start + j - 2
                data.update(index=i, values=[u[i], v[i]],
                            scaled=[a["scaled"][j-2], b["scaled"][j-2]])
                data["signed"] = list(map(round, data["scaled"]))
            details.append(data)
    require(changes == head["changed_bytes"], "GGML byte differences were not reproduced")
    return details


def evidence(base, failed, mac, trace, head):
    require(base["stats"]["logits"] == pc.NUC and mac["rust"] == pc.NUC
            and failed["logits"] == pc.MAC and all(mac[k] == v for k, v in failed.items()),
            "reference or base changed")
    diff = mac["differences"]
    require(len(diff) == 1 and diff[0]["pos"] == POS and diff[0]["width"] == drift.VOCAB
            and 0 < diff[0]["count"] <= drift.VOCAB, "additional full-score discrepancies")
    require(trace["compared"] == 958 and trace["affected"] == {"result_norm": 1}
            and len(trace["onset"]) == 1, "unexpected earlier trace divergence")
    onset = trace["onset"][0]
    require(onset["name"] == "result_norm" and onset["layer"] == 40
            and onset["width"] == 2048 and 0 < onset["count"] <= 2048, "last mixer trace")
    require(head["matched_inputs"] == [2048]*2 and head["matched_scores"] == [drift.VOCAB]*2,
            "final head did not reproduce the arrays")
    edits = head["changed_bytes"]
    require(edits and all(0 <= group < 64 and 0 <= i < 34 and 0 <= a <= 255
                          and 0 <= b <= 255 and a != b for group, i, a, b in edits),
            "missing or invalid changed Q8 bytes")


def verify(root, *, raw=False, record=False):
    rows, meta, base, failed = pc.run(root, raw=raw or record)
    folder = root / "diagnose"
    report = c.summarize(rows, meta, pc.CASE, c.selected())
    report["chosen"] = list(report["chosen"])  # JSON arrays use lists on replay.
    # Keep timings, but do not publish a strict pass for the failed reference.
    report["reference"] = "failed"
    report["comparison"]["nuc_only"] = report["comparison"]["result"]
    report["comparison"]["result"] = "uncertain"
    if raw or record:
        mac = drift.scores(folder, base)
        trace = drift.compare_traces(folder, POS)
        # The trace was gathered on a second, instrumented reference run.
        # Check its full prefix, even when replaying previously recorded data.
        n = POS - len(base["input"]) + 2
        with (folder/"all.f32").open("rb") as f:
            prefix = f.read(n*4*drift.VOCAB)
        require(n == 4 and (folder/"check.f32").read_bytes() == prefix
                and (folder/"check.txt").read_text().splitlines() ==
                (folder/"mac.txt").read_text().splitlines()[:n], "instrumentation changed logits")
        report["output"] = render(base["tokens"]).decode("utf-8", errors="replace")
    else:
        mac = json.loads((folder/FILES[0]).read_text())
        trace = json.loads((folder/FILES[1]).read_text())
        report["output"] = json.loads((folder/FILES[3]).read_text())["output"]
    head = json.loads((folder/FILES[2]).read_text())
    evidence(base, failed, mac, trace, head)
    if raw or record:
        trace["q8"] = crossings(folder, head)
    require([[t["group"], t["byte"], *t["encoded"]] for t in trace["q8"]] == head["changed_bytes"],
            "summary and GGML output disagree")
    # Freeze the observed evidence. A different disagreement is never covered.
    require(mac["differences"][0]["count"] == 245944
            and mac["differences"][0]["max_abs"] == 0.006646871566772461
            and trace["onset"][0]["count"] == 597
            and head["changed_bytes"] == [[35, 11, 60, 59]]
            and trace["q8"][0]["index"] == 1129
            and trace["q8"][0]["scaled"] == [59.5, 59.499996185302734],
            "different platform evidence")
    save(folder/FILES[0], mac, record)
    save(folder/FILES[1], trace, record)
    save(folder/FILES[3], report, record)
    return report, mac, trace, head


def stages(root, *, raw=False, live=False):
    report, _, _, _ = verify(root, raw=raw)
    chosen = c.selected()
    results = {"dedup": c.evaluate(root, "dedup", chosen, raw=raw), pc.CASE: report}
    require(c.verdict(results) == "uncertain", "failed reference cannot pass")
    results[c.LONG] = c.evaluate(root, c.LONG, chosen, live=live, raw=raw)
    return results


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("root", type=Path)
    action = p.add_mutually_exclusive_group()
    action.add_argument("--record", action="store_true")
    action.add_argument("--run-long", action="store_true")
    action.add_argument("--tables", action="store_true")
    p.add_argument("--raw", action="store_true")
    args = p.parse_args()
    if args.tables:
        c.tables(stages(args.root, raw=args.raw))
    elif args.run_long:
        out = stages(args.root, raw=args.raw, live=True)[c.LONG]
        print("Q4_LONG_REGRESSION", out["comparison"])
    else:
        report, mac, traces, head = verify(args.root, raw=args.raw, record=args.record)
        print("REFERENCE_MISMATCH", mac["differences"])
        print("TRACE", traces["compared"], traces["onset"])
        print("HEAD", head)
        print("NUC_ONLY", report["comparison"]["nuc_only"])
