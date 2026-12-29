"""Conditional break-even arithmetic from verified, archived hardware logs."""
import argparse
import csv
from functools import partial
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-28-nuc-igpu-reuse"))
import board
from board import measure, vocab, check

SPEED = HERE.parent/"2026-12-28-nuc-igpu-speed"/"board-8.log"
SUMMARY = HERE.parent/"2026-12-28-nuc-3b-code"/"board"/"coding"/"summary.csv"


def work():
    with SUMMARY.open() as f:
        rows = [r for r in csv.DictReader(f)
                if (r["port"], r["draft"], r["attention"], r["swiglu"]) ==
                ("zswap", "3:40:dep-80-70-70", "soft", "wide")]
    check([r["trial"] for r in rows] == ["1", "2", "all"], "trials")
    a, b, both = rows
    for name in ("continued", "output_continued", "passes", "w1", "w2", "w3", "w4"):
        check(int(a[name]) == int(b[name]) == int(both[name])//2 and int(both[name])%2 == 0,
              "inconsistent width counts")
    check(abs(float(a["decode_s"])+float(b["decode_s"])-float(both["decode_s"])) < 1e-6,
          "timing sum")
    n = int(both["continued"])
    counts = [int(both[f"w{i}"]) for i in range(1,5)]
    passes = sum(counts)
    check(passes == int(both["passes"]) and n == passes+int(both["hits"]), "passes")
    sec = float(both["decode_s"])
    required = (sec - n/25)*1000
    print(f"archived coding FK two trials continued={n} emitted={both['output_continued']} "
          f"calls={passes} widths={counts} time_s={sec:.6f} predictions_per_s={n/sec:.4f}")
    print(f"gap_to_25_predictions_per_s ms_total={required:.4f} "
          f"ms_per_prediction={required/n:.4f} ms_per_call={required/passes:.4f}")
    return counts, required


def initial():
    obs, _, _, _ = measure.verify(measure.replay(SPEED.read_text()))
    cpu, gpu, hot = [median(r[key] for r in obs[1:]) for key in ("pool4", "block16", "hot16")]
    print(f"single median ms cpu4={cpu:.4f} block16={gpu:.4f} hot16_control={hot:.4f} "
          f"block16_vs_cpu4={gpu/cpu:.4f} hot16_vs_cpu4={hot/cpu:.4f}")
    print(f"weight_GB/s measured_gpu={vocab.WEIGHTS/gpu/1e6:.3f} "
          f"needed_to_match_cpu4_single={vocab.WEIGHTS/cpu/1e6:.3f}")
    for n in range(1,5):
        print(f"if_unchanged_weight_rate_and_free_extra_columns n={n} "
              f"ms_per_position={gpu/n:.4f} time_vs_independent_cpu4={gpu/(n*cpu):.4f}")
    share = cpu/(cpu+gpu)
    print(f"if_linear_rows_and_no_contention single_gpu_fraction={share:.4f} "
          f"ms_parallel={gpu*share:.4f} ms_saved={cpu-gpu*share:.4f}")
    work()


def followup(log, stripe=True):
    # Do not infer an end-to-end tokens/s number from a projection benchmark.
    # Four round observations: first is warm-up; same positions on each side.
    show = partial(board.report, stripe=stripe)
    obs = board.verify(measure.replay(log.read_text(), show), stripe=stripe)[0]
    counts, required = work()
    savings = split = 0.
    for n in range(1,5):
        if n == 1:
            # CPU width 1 in BATCH is position zero in every round.
            gpu = median(r[1][0] for r in obs[1:])
        else:
            gpu = median(r[2][n] for r in obs[1:])
        cpu = median(r[0][n-1] for r in obs[1:])
        share = cpu/(cpu+gpu)
        savings += counts[n-1]*(cpu-gpu)
        split += counts[n-1]*cpu*share
        print(f"n={n} calls={counts[n-1]} gpu_ms={gpu:.4f} cpu4_ms={cpu:.4f} "
              f"replacement_margin_ms={cpu-gpu:.4f} ideal_split_gpu_fraction={share:.4f}")
    print(f"if_medians_transfer_and_zero_new_overhead replacement_saved_ms={savings:.3f} "
          f"linear_no_contention_split_saved_ms={split:.3f} target_gap_ms={required:.3f}")
    # The first walk is a warm-up. Pair each remaining round with itself
    # before applying the historical counts, including the solo baseline.
    triples = []
    for i, (cpu, solo, batch) in enumerate(obs[1:], 1):
        independent = [sum(solo[:n]) for n in range(1, 5)]
        fused = [solo[0], batch[2], batch[3], batch[4]]
        totals = [sum(t * count for t, count in zip(times, counts))
                  for times in (independent, fused, cpu)]
        a, b, c = totals
        triples.append((a / b, b / c))
        print(f"weighted round={i} solo_ms={a:.3f} fused_ms={b:.3f} cpu4_ms={c:.3f} "
              f"speedup={a/b:.4f} fused_vs_cpu4={b/c:.4f}")
    for label, ratios in zip(("speedup", "fused_vs_cpu4"), zip(*triples)):
        print(f"weighted {label} median={median(ratios):.4f} "
              f"min={min(ratios):.4f} max={max(ratios):.4f}")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    source = p.add_mutually_exclusive_group()
    source.add_argument("--log", type=Path, help="replay a complete native-stripe wire log")
    source.add_argument("--reuse", type=Path, help="replay a complete native-reuse wire log")
    args = p.parse_args()
    if args.log:
        followup(args.log)
    elif args.reuse:
        followup(args.reuse, stripe=False)
    else:
        initial()
