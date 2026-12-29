"""Offline report. Validate stock -> optional mid -> mirrored rated -> stock."""
from argparse import ArgumentParser
from pathlib import Path
from statistics import median
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import readout
from readout import columns, spread, stream, check, session, vocab


def plan(h):
    stock = readout.plan(h)
    check(len(h.runs) >= len(stock) and [r[1] for r in h.runs[:len(stock)]] == stock,
          "complete the stock runs first")
    check(len(h.runs) == h.last and h.guc is not None, "incomplete warm chain")
    allowed = h.available()
    if "rated" not in allowed:
        return stock
    mid = ["mid"] if "mid" in allowed else []
    pair = ["rated", "rateddirect"]
    if "ratedhuge" in allowed and len(stock)+len(mid)+9 <= session.MAX:
        pair += ["ratedhuge", "rateddirecthuge"]
    return stock + mid + pair + pair[::-1] + ["base"]


def remaining(h, explore=False):
    sequence = plan(h)
    if explore:
        check("rated" in sequence and len(sequence)+6 <= session.MAX and
              len(h.runs) >= len(sequence), "need a full rated comparison and six free slots")
        sequence += list(stream.LIMITS)+list(reversed(stream.LIMITS))
    check([r[1] for r in h.runs] == sequence[:h.last], "unexpected order")
    return sequence[h.last:]


def frequency(group):
    f = [row[4] for row in group]
    n = sum(int(x["count"]) for x in f)
    missing = sum(int(x["missing"]) for x in f)
    check(all(int(x["count"]) for x in f), "missing RPSTAT1 observations")
    return (min(int(x["low"]) for x in f), sum(int(x["sum"]) for x in f)/n,
            max(int(x["high"]) for x in f), n, missing)


def show(h, explore=False):
    check(not remaining(h, explore), "incomplete rated comparison")
    stock = readout.plan(h)
    original = h.runs[:len(stock)]
    extra = h.runs[len(stock):]
    cpu = list(zip(*(c for c, _, _ in original[0][2][1:])))
    check(all(len(c) == 3 for c in cpu), "missing CPU observations")
    print(f"submissions={len(h.runs)} scores={len(h.runs)*session.SCORES} "
          f"dispatches={28*len(h.runs)} bytes={vocab.WEIGHTS} "
          f"restores={sum(r[1] in stream.RATED for r in h.runs)}")
    print("CPU4_ms_1..4", " ".join(map(spread, cpu)))
    print("CPU4_weight_GB_s_to_match", " ".join(f"{vocab.WEIGHTS/median(c)/1e6:.4f}" for c in cpu))
    if not extra:
        print("no_supported_request")
        return
    rated = [r for r in extra if r[1] == "rated"]
    check(len(rated) == 2, "missing controls")
    for label, group in [("stock_before", [original[0], original[-1]])] + [
            (level, [r for r in extra if r[1] == level]) for level in dict.fromkeys(r[1] for r in extra)]:
        a, b, c, n, missing = frequency(group)
        print(f"mode={label} ids={','.join(str(r[0]) for r in group)} "
              f"observed_MHz={a*50/3:.2f},{b*50/3:.2f},{c*50/3:.2f} n={n} missing={missing}")
        times = [columns(r) for r in group]
        per_width = [tuple(x for run in times for x in run[w]) for w in range(4)]
        print("  GPU_ms_1..4", " ".join(map(spread, per_width)))
        print("  effective_weight_GB_s", " ".join(f"{vocab.WEIGHTS/median(t)/1e6:.4f}" for t in per_width))
        print("  speedup_CPU4_over_GPU", " ".join(f"{median(y)/median(x):.4f}"
                                                   for x, y in zip(per_width, cpu)))
        if len(group) == 2:
            print("  both_faster_than_cpu4", " ".join(str(int(all(
                median(t[w]) < median(cpu[w]) for t in times))) for w in range(4)))
        if label.startswith("rated"):
            lo, _, hi, _, misses = frequency(group+rated)
            same = lo == hi and not misses
            for w in (0, 3):
                p = [100*(1-median(t[w])/median(columns(ref)[w])) for t,ref in zip(times,rated)]
                print(f"  width={w+1} vs_rated_base_pct={p[0]:.4f},{p[1]:.4f} "
                      f"both_ge_3pct_at_same_clock={int(same and min(p)>=3)}")


def main():
    p = ArgumentParser(description=__doc__)
    p.add_argument("logs", type=Path, nargs="+")
    p.add_argument("--remaining", action="store_true")
    p.add_argument("--explore", action="store_true", help="include six extra thread limits")
    a = p.parse_args()
    h = session.read_logs(a.logs, stream.History)
    if a.remaining:
        check(not h.finished, "closed")
        print(",".join(remaining(h, a.explore)))
    else:
        show(h, a.explore)


if __name__ == "__main__":
    main()
