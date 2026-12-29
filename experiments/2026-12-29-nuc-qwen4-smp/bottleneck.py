"""Offline cost accounting for the NUC's one-sequence Qwen4 runs.

Replays the saved transcripts. Does not execute inference or read any weights.
All payload rates are logical bytes, never memory-controller measurements.
"""
import argparse
from collections import defaultdict
import csv
import json
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from analyze import name, profile, read_stage, Replay, TICKS
from audit import audit
from layout import require


# Count the active GGUF tensors, not the entire resident model. See
# nuc/src/qwen4/{catalogue,decoder,store}.rs and the independent header log.
Q8 = {
    "gdn_qkvz": 30 * 2048 * 12288 * 34 // 32,
    "gdn_out": 30 * 4096 * 2048 * 34 // 32,
    "attention": 10 * 2048 * (8192 + 512 + 512 + 4096) * 34 // 32,
    "shared": 40 * 3 * 2048 * 512 * 34 // 32,
    "hc": 40 * 8192 * (260 + 256) * 34 // 32,
    "ple": 2048 * (8192 + 2048) * 34 // 32,
    "lm_head": 2048 * 248320 * 34 // 32,
}
OUTPUT_BF16 = 2 * 8192 * 256 * 2
OUTPUT_NORM = 8192 * 4
Q4 = 40 * 8 * 3 * 2048 * 512 * 144 // 256
F32 = 40 * 2048 * (256 + 1) * 4
STATE = 30 * 32 * 128 * 128 * 4


def historical_read_rate():
    """Logical GB/s in an older read-only 3-AP test, not a DRAM limit."""
    path = HERE.parent / "2026-12-27-nuc-ports/pilot/smt.csv"
    with path.open() as f:
        sample, = [r for r in csv.DictReader(f)
                   if (r["mode"], r["size"], r["group"]) == ("read", "stream", "all")]
    return float(sample["logical_GB_per_s"])


READ_GB_S = historical_read_rate()


def traffic(head_fraction):
    """Exact payload of each matrix family per position at this projection mix."""
    path = HERE.parent / "2026-12-29-nuc-qwen-moe/header.log"
    totals = {s[0]: int(s[-1]) for s in map(str.split, path.read_text().splitlines())}
    # Embedding lookup, convolution taps and norm weights are outside mv().
    require(totals["Q8_0"] == sum(Q8.values()) + 2048 * 34 // 32, "Q8 shapes")
    require(totals["Q4_K"] == Q4 and totals["F32"] >= F32, "expert shapes")
    skip = 1 - head_fraction
    matrices = {
        "q8": sum(Q8.values()) - skip * Q8["lm_head"],
        "bf16": totals["BF16"] - 8192 * 4 * 2 - skip * OUTPUT_BF16,
        "f32": F32, "experts": Q4,
    }
    all_bytes = totals["all"] - skip * (Q8["lm_head"] + OUTPUT_BF16 + OUTPUT_NORM)
    return matrices, all_bytes


def metrics(r):
    n, k = len(r["input"]), len(r["tokens"])
    positions = n + k - 1
    require(not r["audit"], "timing cohort")
    p = profile(r)
    total = sum(p.values())
    require(all(v >= 0 for v in p.values()) and total > 0, "overlapping clocks")
    matrices, all_bytes = traffic(k / positions)
    p["experts"] = p["q4"] + p["grouped"]
    p["all_matrices"] = p["q8"] + p["bf16"] + p["f32"] + p["experts"]
    p["recurrence_and_attention"] = p["gdn"] + p["attention"]
    values = dict(first_s=r["first_s"], input_ms=r["first_s"] * 1000 / n,
                  total_ms=1000 * r["total_s"], full_tps=r["full_tps"],
                  last_prediction_ms=1000 * r["received_s"][-1],
                  end_gap_ms=1000 * (r["total_s"] - r["received_s"][-1]),
                  decode_ms=1000 * r["decode_s"],
                  forward_ms=total, wall_minus_forward_ms=r["total_s"] * 1000 / positions - total,
                  jobs=r["stats"]["jobs"] / positions, guards=r["calls"] / positions,
                  all_GB_s=all_bytes / total / 1e6)
    # Scenarios for one-pass GDN: stream all weights, read the old state
    # once, write the new state once, optionally fetch destination lines.
    # Do not apply this model to the original two-pass recurrence.
    if r["mode"] in ("pfast", "p8fast", "fast", "rfast", "sfast", "s8fast", "srfast"):
        values.update(weights_state_GB_s=(all_bytes + 2 * STATE) / total / 1e6,
                      weights_state_rfo_GB_s=(all_bytes + 3 * STATE) / total / 1e6)
    if k > 1:
        values.update(pred_s=r["predictions_per_s"], step_ms=r["decode_s"] * 1000 / (k - 1))
    if r["tps"] is not None:
        values["visible_tps"] = r["tps"]
    for key, v in p.items():
        values[key + "_ms"] = v
        values[key + "_pct"] = 100 * v / total
        if key in matrices:
            values[key + "_GB_s"] = matrices[key] / v / 1e6
            values[key + "_at_reference_ms"] = matrices[key] / READ_GB_S / 1e6
            values[key + "_reference_gap_ms"] = v - values[key + "_at_reference_ms"]
        # Conditional Amdahl ceilings, for total forward only. Time outside
        # the selected interval is fixed. Not a forecast of visible tok/s.
        for cut in (25, 50, 100):
            values[f"{key}_cut{cut}_gain_pct"] = 100 * (total / (total - v * cut / 100) - 1)
    return values


def paired(a, b):
    """Positive milliseconds mean the second mode saved that much time."""
    out = {}
    for key in ["forward_ms", "input_ms", "step_ms", "total_ms", "last_prediction_ms",
                "end_gap_ms", *(t + "_ms" for t in TICKS)]:
        if key not in a[0]:
            continue
        diff = [x[key] - y[key] for x, y in zip(a, b, strict=True)]
        out[key] = [median(diff), min(diff), max(diff)]
    return out


def summarize(rows, comparisons=None):
    groups = defaultdict(dict)
    for r in rows:
        if not r["audit"]:
            groups[name(r)][r["iteration"]] = metrics(r)
    series, summary = {}, {}
    for mode, samples in groups.items():
        require(sorted(samples) == [1, 2, 3, 4], "incomplete rounds")
        series[mode] = batch = [samples[i] for i in (1, 2, 3, 4)]
        mid = {key: median(r[key] for r in batch) for key in batch[0]}
        spread = {key: [min(r[key] for r in batch), max(r[key] for r in batch)]
                  for key in ["first_s", "visible_tps", "pred_s", "forward_ms", "input_ms",
                              "step_ms", "total_ms", "last_prediction_ms", "end_gap_ms",
                              "other_ms", "wall_minus_forward_ms"] if key in mid}
        summary[mode] = dict(median=mid, ranges=spread)
    modes = list(series)
    pairs = list(zip(modes, modes[1:]))
    for reference in ("base-1", "experts-4", "pall-4", "fast-4", "pfast-4"):
        if reference in groups:
            pairs += [(reference, mode) for mode in modes if mode != reference]
    r = rows[0]
    n, k = len(r["input"]), len(r["tokens"])
    matrices, all_bytes = traffic(k / (n + k - 1))
    if comparisons is not None:
        pairs = comparisons
    return dict(inputs=n, predictions=k, projected_fraction=k / (n + k - 1),
                payload_B=matrices, all_B=all_bytes, modes=summary,
                saved_ms={a + "/" + b: paired(series[a], series[b]) for a, b in pairs})


def seed_costs(folder):
    """EFI F, seed development only. Keep both sides of each contrast on F."""
    from paired import collect, SEEDED

    path = folder / "results" / "seed"
    plans = [mode for pair in SEEDED.items() for mode in pair]
    rows, _ = collect(Replay(path / "wire.log"), path, "seed", plans, replay=True)
    pairs = [(a + "-4", b + "-4") for a, b in SEEDED.items()]
    result = summarize(rows, comparisons=pairs)
    n, k = result["inputs"], result["predictions"]
    count = n + k - 1
    # Weight bytes and logical products come from the independent shape
    # enumeration, not load counters. Only the last input and decode use head.
    shape = json.loads((folder / "confirmation.json").read_text())
    work = {key: (n - 1) * shape["no_head"][key] + k * shape["predict"][key]
            for key in ("matrices", "weight_bytes", "weight_products", "old_correction_products",
                        "new_correction_products", "extra_seed_read_bytes", "seed_write_bytes",
                        "additional_q_read_if_second_pass")}
    # The 260-row HC matrices have four unpanelled rows in every layer.
    work["unpanelled_q8_bytes"] = count * 40 * (260 % 8) * 8192 * 34 // 32
    require(work["weight_bytes"] + work["unpanelled_q8_bytes"]
            == round(count * result["payload_B"]["q8"]), "Q8 traffic")
    result["work_per_request"] = work
    groups = defaultdict(list)
    for r in rows:
        if not r["audit"]:
            groups[name(r)].append(r)
    # Per-request deltas are candidate MINUS control in iteration order.
    # Do not subtract independent medians to reconstruct the END latency.
    deltas = {}
    for a, b in pairs:
        trials = []
        for x, y in zip(groups[a], groups[b], strict=True):
            require(x["iteration"] == y["iteration"] == len(trials) + 1, "unpaired seed rows")
            guards = [j - i for i, j in zip(x["stats"]["entered"], y["stats"]["entered"], strict=True)]
            require(guards == [work["matrices"], 0, 0, 0], "unexpected seed guard count")
            require(x["stats"]["jobs"] == y["stats"]["jobs"], "seed changed dispatch count")
            m, t = metrics(x), metrics(y)
            q8 = (t["q8_ms"] - m["q8_ms"]) * count
            forward = (t["forward_ms"] - m["forward_ms"]) * count
            last = t["last_prediction_ms"] - m["last_prediction_ms"]
            gap = t["end_gap_ms"] - m["end_gap_ms"]
            end = t["total_ms"] - m["total_ms"]
            require(abs(last + gap - end) < 1e-6, "END accounting")
            trials.append(dict(iteration=x["iteration"], jobs_both=x["stats"]["jobs"],
                               extra_guards=guards, q8_ms=q8, non_q8_forward_ms=forward - q8,
                               outside_forward_to_last_ms=last - forward,
                               first_ms=1000 * (t["first_s"] - m["first_s"]),
                               decode_ms=t["decode_ms"] - m["decode_ms"],
                               last_prediction_ms=last, end_gap_ms=gap, total_ms=end))
        deltas[a + "/" + b] = trials
    result["added_per_request"] = deltas
    return result


def main():
    stages = ("speed", "long", "panels", "gates", "scale", "long-final", "confirm", "serving")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("path", type=Path, nargs="?", default=HERE / "results")
    parser.add_argument("--through", choices=stages, default="gates")
    parser.add_argument("--winner")
    parser.add_argument("--seed", action="store_true", help="also replay the EFI F seed development pairs")
    args = parser.parse_args()
    # Verify stage schedules, clocks, wire frames, matching IDs, scores and
    # routes with the existing offline verifier before selecting timed rows.
    audit(args.path, args.through, args.winner, references=False)
    result = dict(q8_B=Q8, prefill_B=traffic(0), projected_B=traffic(1),
                  read_reference_GB_s=READ_GB_S, gdn_state_B=STATE)
    selection = args.path.parent / "selection.json"
    if args.winner and selection.is_file():
        from selection import choose
        decision = json.loads(selection.read_text())
        actual = choose(args.path, args.path / "tie")
        require(decision == json.loads(json.dumps(actual)) and decision["winner"] == args.winner,
                "selection does not match the development and tiebreak logs")
        result["selection"] = decision
    for stage in stages[:stages.index(args.through) + 1]:
        if stage == "confirm":
            continue
        rows, _ = read_stage(args.path / stage, stage, args.winner)
        for case in sorted({r["case"] for r in rows}):
            result[stage + "/" + case] = summarize([r for r in rows if r["case"] == case])
    if args.seed:
        result["seed/twice"] = seed_costs(HERE.parent / "2026-12-29-nuc-qwen4-compute")
    print(json.dumps(result, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
