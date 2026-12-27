"""Verify measured order and recompute summary from the timestamped CLI trace."""
from pathlib import Path
from statistics import median
import sys
from commands import trials, KERNELS


def parse(path):
    model = None
    current = None
    results = {}
    jobs = iter(trials())
    for line in path.read_text().splitlines():
        when, body = line.split(" ", 1)
        t = float(when)
        f = body.removeprefix("> ").split()
        if f[0] == "MODEL":
            model = f[1:]
        elif f[0] == "INPUT":
            assert current is None
            q, label, _ = next(jobs)
            layout = ["QW4B", "278139456", "0d780b0f"] if label == "D" else ["QW41", "309012032", "be34a60c"]
            assert model == layout + [KERNELS[label]], (q, label, model)
            current = (q, label)
            start, inputs, predictions, times = t, f[1:], [], []
        elif f[0] == "TOKEN":
            assert current is not None and len(f) == 6
            predictions.append(tuple(f[1:]))
            times.append(t)
        elif f[0] == "DONE":
            assert current is not None and 0 < len(times) <= 6
            assert (f[1] == "eos") == (predictions[-1][0] in ("151643", "151645"))
            assert f[1] == "eos" or len(times) == 6
            per = (times[-1] - times[0]) / (len(times) - 1) if len(times) > 1 else None
            results[current] = inputs, predictions, times[0] - start, per
            current = None
        elif f[0] == "ERROR":
            raise ValueError(body)
    assert current is None and len(results) == 12 and next(jobs, None) is None
    return results


def report(results):
    print("question variant inputs predictions first_s interval_s predictions_per_s token_ids")
    for (q, name), (inputs, p, first, per) in results.items():
        speed = f"{per:.6f} {1/per:.4f}" if per else "NA NA"
        print(q, name, len(inputs), len(p), f"{first:.6f}", speed, ",".join(v[0] for v in p))
    for name, ref in [("B", "A"), ("C", "A"), ("D", "B")]:
        firsts, rates = [], []
        exact = ids = both = total = same = 0
        for q in range(1, 4):
            a, b = results[q, ref], results[q, name]
            assert a[0] == b[0]
            firsts.append(a[2] / b[2])
            if a[3] and b[3]:
                rates.append(a[3] / b[3])
            total += max(len(a[1]), len(b[1]))
            exact += sum(x == y for x, y in zip(a[1], b[1]))
            ids += sum(x[0] == y[0] for x, y in zip(a[1], b[1]))
            both += sum(x[:2] == y[:2] for x, y in zip(a[1], b[1]))
            same += [x[0] for x in a[1]] == [x[0] for x in b[1]]
        print(f"{name} vs {ref} sequences={same}/3 id={ids}/{total} top2={both}/{total} bits={exact}/{total}")
        for label, data in [("first", firsts), ("generation", rates)]:
            if data:
                print(f"  {label} speedup n={len(data)} median={median(data):.5f} range={min(data):.5f}..{max(data):.5f}")


if __name__ == "__main__":
    report(parse(Path(sys.argv[1]) if len(sys.argv) > 1 else Path(__file__).with_name("confirmation.log")))
