"""Recompute the exploratory comparison from a complete compacted trace."""
from pathlib import Path
from statistics import median
import struct
import sys
from compare import read, matched
from long_run import CONFIGS, trials


def margin(token):
    best, second = (struct.unpack(">f", bytes.fromhex(x))[0] for x in token[2:4])
    return best - second


def report(path):
    results = {k: (i, p, f, s, t) for k, i, p, f, s, t in read(path, trials(), 256)}
    assert len(results) == 36
    print("q format kernel input predictions first_s gen_s pred_s done")
    for (q, fmt, kernel), (ids, pred, first, span, _) in results.items():
        assert ids == results[q, *CONFIGS[0]][0] and 1 < len(pred) <= 256
        stop = "eos" if pred[-1][0] in ("151643", "151645") else "limit"
        assert stop == "eos" or len(pred) == 256
        print(q, fmt, kernel, len(ids), len(pred), f"{first:.6f} {span:.6f} {(len(pred)-1)/span:.4f}", stop)
    for cond in CONFIGS:
        rows = [results[q, *cond] for q in range(1, 13)]
        n = sum(len(x[1]) for x in rows)
        total = sum(x[4] for x in rows)
        gen = sum(x[3] for x in rows)
        speed = [(len(x[1])-1) / x[3] for x in rows]
        print(*cond, f"steps={n} first_median_s={median(x[2] for x in rows):.4f} pooled={(n-12)/gen:.4f}",
              f"range={min(speed):.4f}..{max(speed):.4f} including_input={n/total:.4f}")
    for left, right in [(0,1), (1,2), (0,2)]:
        n = same = exact = identical = 0
        first_diff = []
        flips = []
        for q in range(1, 13):
            a = results[q, *CONFIGS[left]][1]
            b = results[q, *CONFIGS[right]][1]
            m, bits, common = matched(a, b)
            width = max(len(a), len(b))
            n += width
            same += m
            exact += bits
            identical += common == width
            first_diff.append("-" if common == width else str(common+1))
            if common < min(len(a), len(b)):
                # Both models have still consumed exactly the same history here.
                x, y = a[common], b[common]
                flips.append((q, common + 1, x, y))
        print(*CONFIGS[left], "vs", *CONFIGS[right], f"identical={identical}/12 selected={same}/{n} bits={exact}/{n}",
              "first_diff=" + ",".join(first_diff))
        for q, pos, x, y in flips:
            print(f"  q={q} pos={pos} left={x[0]}/{x[1]} gap={margin(x):.8f}",
                  f"right={y[0]}/{y[1]} gap={margin(y):.8f} reverse_top2={x[:2] == y[1::-1]}")


if __name__ == "__main__":
    report(Path(sys.argv[1]) if len(sys.argv) > 1 else Path(__file__).with_name("long.log"))
