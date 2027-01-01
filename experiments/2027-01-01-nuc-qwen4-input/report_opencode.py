"""Summarize the real launcher, HTTP client and interactive PTY separately."""
import argparse
import json
from pathlib import Path
from statistics import median
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from bench_opencode import CASES, CONTROL, counts, require, sequence
from report_input import write_summary

TIMES = ("encode_s", "prepare_s", "prime_s", "config_s", "asked", "first_http_s",
         "display_s", "cli_symbol_s", "done_s", "wall_s")


def summarize(doc):
    case, n = doc["case"], doc["rounds"]
    arms, blocks = doc["arms"], doc["blocks"]
    require(case in CASES and n > 0 and n % 2 == 0 and arms in ("ABC","BC","AC"), "trial design")
    require([(b["round"],b["arm"]) for b in blocks] ==
            [(r,a) for r in range(1,n+1) for a in sequence(arms,r)], "incomplete or out-of-order blocks")
    output = {}
    steps = {"tui":("first","follow"), "sse":("seed","follow","new")}.get(case, ("first",))
    for b in blocks:
        mode = CONTROL if b["arm"] == "A" else doc["candidate"]
        require(mode == b["mode"] and b["overlap"] == (b["arm"] == "C")
                and len(b["rows"]) == len(steps), "arm mismatch")
        last = b["rows"][-1]
        g, writes = counts(last["inputs"], last["skipped"], mode)
        require(b["last"][:3] == [g[8],g[16],writes], "guest schedule")
        for i,(step,row) in enumerate(zip(steps,b["rows"],strict=True)):
            require(not row["fixed"] and (row["skipped"]>0) == (step == "follow")
                    and row["asked"] > 0 and row["total_s"] > row["asked"]
                    and row["done_s"] >= row["total_s"] and row["proposed"] >= row["accepted"] >= 0,
                    "board record")
            if case == "tui":
                require(row["ok"] and row["turn"] == i+1 and row["display_s"] > 0, "TUI output")
            else:
                require(row["first_http_s"] >= row["asked"], "missing content")
            if case in ("chat","agent"):
                require(row["exit"] == 0 and row["requests"] == 1 and not row.get("tool_call")
                        and 0 < row["cli_symbol_s"] <= row["wall_s"], "CLI output")
            if case == "sse":
                require(step == row["step"] and row["answer"], "HTTP replay")
            key = {k:row[k] for k in ("identity","inputs","skipped","predictions","answer") if k in row}
            records = output.setdefault(step, dict(reference=key, data={}))
            require(records["reference"] == key, "different input, output, scores, stop or reuse")
            data = records["data"].setdefault(b["arm"], {})
            for k in (*TIMES, "proposed", "accepted"):
                if k in row:
                    data.setdefault(k, []).append(round(row[k],6))
    if case == "sse":
        for k in ("identity","answer"):
            require(output["follow"]["reference"][k] == output["new"]["reference"][k], "isolation")
    return output


def report(doc):
    summary = summarize(doc)
    for step, result in summary.items():
        key = result["reference"]
        print(doc["case"],step, key["inputs"],"skipped",key["skipped"], key["predictions"],"predictions")
        metrics = list(result["data"][doc["arms"][0]])
        print("   ", " ".join(metrics))
        for arm in doc["arms"]:
            data = result["data"][arm]
            print(arm, " ".join("%.4f" % median(data[k]) for k in metrics))
    return dict(candidate=doc["candidate"], rounds=doc["rounds"], arms=doc["arms"], steps=summary)


def check_overlap(data):
    """Choose on the three cold examples only. The TUI has a different clock."""
    faster = 0
    for case, step in (("chat", "first"), ("agent", "first"), ("sse", "seed")):
        item = data[case]
        require(item["candidate"] == data["chat"]["candidate"] and item["rounds"] == 6
                and item["arms"] == "ABC", "expected a balanced cold comparison")
        rows = item["steps"][step]["data"]
        def ratio(metric):
            return median(rows["C"][metric]) / median(rows["B"][metric])
        first, done = ratio("first_http_s"), ratio("done_s")
        print(f"{case}: C / B first {first:.4f}, done {done:.4f}")
        require(done <= 1.05, "slower full generation: " + case)
        faster += first < 1
    require(faster >= 2, "overlap did not improve enough first responses")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("runs", type=Path, nargs="+")
    p.add_argument("--out", type=Path)
    p.add_argument("--check-overlap", action="store_true")
    args = p.parse_args()
    data = {}
    for folder in args.runs:
        doc = json.loads((folder/"run.json").read_text())
        require(doc["case"] not in data, "duplicate case")
        data[doc["case"]] = report(doc)
    if args.out:
        write_summary(args.out, data)
    if args.check_overlap:
        check_overlap(data)
        print("OVERLAP_CONFIRMED")
