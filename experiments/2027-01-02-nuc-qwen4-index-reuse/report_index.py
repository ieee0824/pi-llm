"""Recheck both board series and performance gates. No guest, model or raw text needed."""
import argparse
from collections import defaultdict
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
PREV = HERE.parent / "2027-01-02-nuc-qwen4-after-input"
sys.path.insert(0, str(PREV))
from diagnose import PR66, check, read, span, validate_current


def boundary(rows, indexed):
    check([(r["step"], r["round"]) for r in rows] ==
          [(label, rnd) for rnd in (1, 2) for label in "ACABBCC"], "boundary order")
    groups, answers, hashes = defaultdict(list), {}, {}
    previous = "-"
    for row in rows:
        validate_current(row)
        step = row["step"]
        pair = previous + step
        length = 1028 if step == "A" else 1029
        check(row["inputs"] == length and row["limit"] == (1023 if step == "C" else 1024)
              and not any(row["qsa"]) and row["predictions"] == 3 and row["eog"], "wrong prompt or EOG")
        for seen, key in [(answers, "top2_hash"), (hashes, "input_hash")]:
            check(seen.setdefault(length, row[key]) == row[key], "same input gave different answer")
        change = pair in ("AB", "BC")
        expected = ("guide", 256) if previous == "-" else (
            ("config", 0) if change and not indexed else ("hit", 1008))
        check((row["reason"], row["skipped"]) == expected and
              row["lcp"] == (0 if previous == "-" else 1009 if "A" in pair else 1029),
              "unexplained cache behavior")
        key = "prime" if previous == "-" else "cross" if change else "steady"
        groups[key].append(row["first_s"])
        if change:
            groups[pair].append(row["first_s"])
        previous = step
    check(len(set(hashes.values())) == 2, "missing distinct input")
    return {key: span(vals) for key, vals in groups.items()}


def matched(a, b):
    for old, new in zip(a, b, strict=True):
        for key in ("step", "round", "inputs", "limit", "predictions", "top2_hash", "input_hash", "eog"):
            check(old[key] == new[key], f"{key} mismatch")
    before, after = boundary(a, False), boundary(b, True)
    change = 100 * (1 - after["cross"][0]/before["cross"][0])
    print("before", before, "after", after, "reduction_pct", round(change, 3))
    return change


def series(doc, new):
    rows = doc["rows"]
    check(len(rows) == 21 and doc["new"] is new, "run order or version")
    for prime in (rows[0], doc["restore"]):
        check(prime["step"] == "prime" and prime["inputs"] == 291 and prime["limit"] == 1
              and prime["predictions"] == 1 and prime["skipped"] in (0, 256)
              and prime["top2_hash"] == rows[0]["top2_hash"]
              and prime["input_hash"] == rows[0]["input_hash"], "guide priming")
    boundary(rows[1:15], new)
    for i, row in enumerate(rows[15:18], 1):
        validate_current(row)
        check((row["step"], row["round"], row["reason"], row["skipped"]) == ("cold", i, "cold", 0)
              and all(row[k] == rows[1][k] for k in ("inputs", "limit", "input_hash", "top2_hash",
                                                       "predictions", "eog")), "cold control")
    for row, name, length, reuse in zip(rows[-3:], ("seed", "cross", "sparse"),
                                        (1028, 2049, 2105), (0, 1008, 2032), strict=True):
        skip = reuse if new else 0
        stats, identity = row["stats"], row["identity"]
        check((row["step"], row["inputs"], row["skipped"]) == (name, length, skip)
              and row["reason"] == ("hit" if skip else "cold") and row["audit"]
              and row["mode"] == "16-127" and row["predictions"] == row["limit"] == 16
              and identity["limit"] == 16 and identity["method"] == "mix4"
              and identity["plan"] == "nt-ar-bc-du16-tvfast" and len(identity["first"]) == 64
              and stats["ids"] == [0, 2, 3, 1] and stats["entered"] == stats["restored"]
              and min(stats["entered"]) > 0 and stats["logits"] == identity["logits"]
              and stats["routes"] == identity["routes"], "audit or CPU state")
        a, b, c, d = row["qsa"]
        check((a > 0) == (b > 0) == (name == "sparse") and
              (c > a) == (d > b) == (name != "seed"), "QSA not exercised")
    return span(r["first_s"] for r in rows[15:18])


def compare(before, after):
    cold = [series(before, False), series(after, True)]
    print("cold", cold, "change_pct", round(100*(cold[1][0]/cold[0][0]-1), 3))
    a, b = before["rows"], after["rows"]
    reduction = matched(a[1:15], b[1:15])
    for old, new in zip(a[-3:], b[-3:], strict=True):
        check(old["identity"] == new["identity"] and old["first_hash"] == new["first_hash"],
              "input, scores, route, predictions or end differ")
        print(new["step"], new["skipped"], round(old["first_s"], 4), round(new["first_s"], 4))
    check(reduction >= 80, "boundary reduction below 80%")
    if cold[1][0] > cold[0][0]*1.05:
        print("Investigate cold penalty above 5%")


def sse(old, new):
    check(len(old) == len(new) == 3, "incomplete SSE trial")
    for i, (before, after) in enumerate(zip(old, new, strict=True)):
        check(all(before[k] == after[k] for k in ("step", "inputs", "predictions", "answer", "identity")),
              "different SSE response across builds")
        for row in (before, after):
            check(row["step"] == ("seed", "follow", "other")[i] and row["predictions"] == 8
                  and 0 <= row["accepted"] <= row["proposed"] and row["proposed"] > 0
                  and row["accepted"] < row["predictions"] and not row["fixed"]
                  and row["first_http_s"] >= row["asked"] > 0, "SSE sample")
        print(after["step"], "SSE", round(before["first_http_s"], 4), round(after["first_http_s"], 4))
    for rows, middle in [(old, ("config", 0)), (new, ("hit", 2032))]:
        check([r["inputs"] for r in rows] == [2044, 2069, 2069]
              and [(r["receipt"], r["skipped"]) for r in rows] == [("cold", 0), middle, ("cold", 0)]
              and all(rows[1][k] == rows[2][k] for k in ("identity", "answer")),
              "cross-session restore or changed answer")


def public_guide(doc):
    rows = doc["rows"]
    names = ["a", "b", "follow", "mini", "long", "different"]
    check(doc["mode"] == "16-127" and [r["case"] for r in rows] == names + [
        "a", "b", "follow", "mini", "different", "b", "long", "long", "a", "a", "mini", "b"
    ], "guide sequence")
    old = read(PR66 / "guide.json")
    check(old["mode"] == doc["mode"], "guide control configuration")
    refs = {r["case"]: r["identity"] for r in rows[:6]}
    for i, (row, prior) in enumerate(zip(rows, old["rows"], strict=True)):
        ref = refs[row["case"]]
        check(row["audit"] == (i < 15) and row["enabled"] == (i >= 6), "guide setup")
        expected = ref if row["audit"] else {k: v for k, v in ref.items() if k not in ("first", "logits", "routes")}
        check(row["identity"] == expected and row["inputs"] == rows[names.index(row["case"])]["inputs"]
              and (row["inputs"] >= 2052) == (row["case"] == "long"), "different guide output")
        if i in (7, 9, 12, 13, 14, 16):
            check((row["reason"], row["skipped"]) == ("guide", 256), "public prefix")
        elif i == 8:
            check(row["reason"] == "hit" and row["skipped"] > 256, "lost private prefix")
        else:
            check((row["reason"], row["skipped"]) == ("cold", 0), "unexpected guide hit")
        check(all(row[k] == prior[k] for k in ("case", "audit", "enabled", "inputs", "predictions", "identity")),
              "guide output differs from input2")
        old_hit = ("cold", 0) if i in (12, 14) else (row["reason"], row["skipped"])
        check((prior["reason"], prior["skipped"]) == old_hit, "guide control reuse")
    print("guide (short to long, repeated long, back to short)",
          [(r["inputs"], r["skipped"], round(r["first_s"], 4)) for r in rows[12:15]])


def standalone(rows, ref):
    check("".join(r["step"] for r in rows) == "CBBCBCCBCCB", "standalone sequence")
    for i, row in enumerate(rows):
        stats = row["stats"]
        check(row["inputs"] == 1029 and row["limit"] == (1024 if row["step"] == "B" else 1023)
              and row["fixed"] == (i >= 8) and row["skipped"] == (16 if i == 9 else 0)
              and not any(row["qsa"]) and stats["ids"] == [0, 2, 3, 1]
              and len(stats["entered"]) == 4 and stats["entered"] == stats["restored"]
              and min(stats["entered"]) > 0 and 0 < row["phase"][0] <= row["phase"][3] == stats["total"]
              and row["hz"] > 0 and row["first_s"] >= row["phase"][0] / row["hz"],
              "standalone control")
        check(row["first"] == rows[0]["first"] and row["top2_hash"] == ref["top2_hash"]
              and row["input_hash"] == ref["input_hash"], "different standalone result")
    for name in "CB":
        values = [r for r in rows[:8] if r["step"] == name]
        print("standalone", name, span(r["first_s"] for r in values),
              "model_s", span(r["phase"][0]/r["hz"] for r in values))
    # Match adjacent requests in CB, BC, BC, CB order. The final three
    # requests exercise the fixed header and are not part of this contrast.
    differences = []
    for i in range(0, 8, 2):
        pair = {r["step"]: r["first_s"] for r in rows[i:i+2]}
        differences.append(pair["B"] - pair["C"])
    print("standalone paired B-C seconds", span(differences))


def report(d):
    compare(d["before"], d["after"])
    original = read(PREV / "board.json")["boundary"]
    check(d["regression"]["guide"] and d["regression"]["case"] == "boundary", "regression prep")
    matched(original["rows"], d["regression"]["rows"])
    check(d["before"]["rows"][1]["input_hash"] != original["rows"][0]["input_hash"],
          "holdout reused development data")
    sse(d["sse_before"], d["sse_after"])
    public_guide(d["guide"])
    standalone(d["standalone"], d["before"]["rows"][2])
    print("INDEX_REPORT_OK")


def collect(root):
    return dict(before=read(root/"compare/before/run.json"), after=read(root/"compare/after/run.json"),
                regression=read(root/"boundary/run.json"), sse_before=read(root/"sse-before.json"),
                sse_after=read(root/"sse-after.json"), guide=read(root/"guidecheck/run.json"),
                standalone=read(root/"standalone/run.json"))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--from-runs", type=Path)
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    data = collect(args.from_runs) if args.from_runs else read(HERE/"board.json")
    report(data)
    if args.output:
        with args.output.open("x") as f:
            json.dump(data, f, indent=2, allow_nan=False)
            f.write("\n")
