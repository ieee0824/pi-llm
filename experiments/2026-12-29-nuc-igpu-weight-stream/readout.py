"""Read the full wire chain. Require the predeclared stop and reverse order."""
from argparse import ArgumentParser
from pathlib import Path
from statistics import median
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import stream
from stream import session, check, vocab


def plan(h):
    check(h.runs and h.runs[0][:2] == (1, "base"), "need the first reference")
    order = stream.supported(h.eligible, h.cache)
    return order + order[::-1]


def check_prefix(h):
    sequence = plan(h)
    check([r[1] for r in h.runs] == sequence[:len(h.runs)] and len(h.runs) == h.last,
          "not a prefix of the predeclared comparison")
    return sequence[h.last:]


def columns(r):
    return list(zip(*([solo[0], batch[2], batch[3], batch[4]]
                      for _, solo, batch in r[2][1:])))


def spread(times):
    return f"{median(times):.4f}[{min(times):.4f},{max(times):.4f}]"


def show(h):
    check(not check_prefix(h), "incomplete comparison")
    count = len(h.runs)
    cpu = list(zip(*(c for c, _, _ in h.runs[0][2][1:])))
    check(all(len(t) == 3 for t in cpu), "invalid CPU reference")
    samples = [r[4] for r in h.runs]
    check(all(int(f["count"]) > 0 for f in samples), "cannot attribute frequency")
    lo = min(int(f["low"]) for f in samples)
    hi = max(int(f["high"]) for f in samples)
    n = sum(int(f["count"]) for f in samples)
    missing = sum(int(f["missing"]) for f in samples)
    stable = lo == hi and not missing
    print(f"submissions={count} scores={session.SCORES*count} dispatches={28*count} "
          f"eligible_2M={h.eligible} bytes={vocab.WEIGHTS} "
          f"observed_MHz={lo*50/3:.2f}..{hi*50/3:.2f} n={n} missing={missing}")
    print("CPU4_measured_once_ms_1..4", " ".join(map(spread, cpu)))
    overhead = []
    for r in h.runs:
        summed = sum(sum(solo)+sum(batch.values()) for _, solo, batch in r[2])
        overhead.append(r[3]-summed)
    print(f"queue_ms={spread([r[3] for r in h.runs])} "
          f"queue_minus_sum_of_28_ms={spread(overhead)}")
    controls = [columns(h.runs[0]), columns(h.runs[-1])]
    for a, b in zip(h.runs[:count//2], reversed(h.runs[count//2:])):
        check(a[1] == b[1] and a[0]+b[0] == count+1, "unpaired")
        fwd, rev = columns(a), columns(b)
        joined = [f+r for f,r in zip(fwd, rev)]
        gb = [vocab.WEIGHTS/median(t)/1e6 for t in joined]
        print(f"mode={a[1]} ids={a[0]},{b[0]} GPU_ms_1..4=" + " ".join(map(spread, joined)))
        print("  effective_weight_GB_s=" + " ".join(f"{x:.4f}" for x in gb) +
              " GPU_time_over_CPU4=" +
              " ".join(f"{median(t)/median(c):.4f}" for t, c in zip(joined, cpu)))
        for w in [0, 3]:
            paired = [100*(1-median(x[w])/median(y[w]))
                      for x, y in zip([fwd, rev], controls)]
            win = max(median(fwd[w]), median(rev[w])) < median(cpu[w])
            print(f"  width={w+1} vs_control_pct={paired[0]:.4f},{paired[1]:.4f} "
                  f"both_ge_3pct_at_same_clock={int(stable and min(paired) >= 3)} "
                  f"both_faster_than_cpu4={int(win)}")


def main():
    p = ArgumentParser(description=__doc__)
    p.add_argument("logs", type=Path, nargs="+")
    p.add_argument("--remaining", action="store_true", help="print next presets without connecting")
    a = p.parse_args()
    h = session.read_logs(a.logs, stream.History)
    if a.remaining:
        check(not h.finished, "closed")
        print(",".join(check_prefix(h)))
    else:
        show(h)


if __name__ == "__main__":
    main()
