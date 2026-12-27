"""Check input identities and measure the three reused Pi questions."""
from pathlib import Path
import statistics
import sys
from baseline import trials, CONFIGS

ROOT = Path(__file__).parent


def pi_answers():
    found = {}
    for row in (ROOT.parent / "2026-12-25-qwen-5tps/final.log").read_text().splitlines():
        f = row.split()
        if f[:1] == ["INPUT"]:
            key = tuple(f[1:])
            reference = []
            found.setdefault(key, reference)
        if f[:1] == ["TOKEN"]:
            assert int(f[1]) == len(reference) + 1
            reference.append((f[2], f[4], f[3], f[5]))
    assert len(found) == 3 and all(len(t) == 48 for t in found.values())
    return found


def read(path, runs, limit=48):
    waiting = iter(runs)
    active = None
    for line in path.read_text().splitlines():
        raw, s = line.split(" ", 1)
        t = float(raw)
        fields = s.removeprefix("> ").split()
        if fields[:1] == ["MODEL"]:
            _, fmt, size, crc, kernel = fields
            assert (size, crc) == {"QW41": ("309012032", "be34a60c"),
                                   "QW4B": ("278139456", "0d780b0f")}[fmt]
        elif fields[:1] == ["INPUT"]:
            assert active is None
            active = next(waiting)
            assert (fmt, kernel) == active[1:3]
            inputs, start, times, predictions = tuple(fields[1:]), t, [], []
        elif fields[:1] == ["TOKEN"]:
            assert active and len(fields) == 6
            times.append(t)
            predictions.append(tuple(fields[1:5]))
        elif fields[:1] == ["DONE"]:
            assert active and 0 < len(times) <= limit
            assert fields[1] == "eos" or (fields[1] == "limit" and len(times) == limit)
            assert (fields[1] == "eos") == (predictions[-1][0] in ("151643", "151645"))
            yield active[:3], inputs, predictions, times[0] - start, times[-1] - times[0], times[-1] - start
            active = None
        elif fields[:1] == ["ERROR"]:
            raise ValueError(line)
    assert active is None and next(waiting, None) is None


def matched(reference, predictions):
    common = [(x, y) for x, y in zip(reference, predictions)]
    same = sum(x[0] == y[0] for x, y in common)
    exact = sum(x == y for x, y in common)
    prefix = next((i for i, (x, y) in enumerate(common) if x[0] != y[0]), len(common))
    return same, exact, prefix


if __name__ == "__main__":
    pi = pi_answers()
    measurements = {pair: [] for pair in CONFIGS}
    print("question format kernel inputs steps first_s predictions_s same_as_pi top2_bits_same_as_pi common_prefix")
    for (q, fmt, kernel), inp, pred, first, span, total in read(Path(sys.argv[1]) if len(sys.argv)>1 else ROOT / "baseline.log", trials()):
        same, exact, prefix = matched(pi[inp], pred)
        rate = (len(pred) - 1) / span
        measurements[fmt, kernel].append((len(pred), span, total, same, exact, rate, first))
        print(q, fmt, kernel, len(inp), len(pred), f"{first:.6f} {rate:.4f}", same, exact, prefix)
    for (fmt, kernel), data in measurements.items():
        assert len(data) == 3
        count, span, total, same, exact, _, _ = map(sum, zip(*data))
        rates = [v[5] for v in data]
        print(fmt, kernel, f"selected={same}/144 bits={exact}/144 pooled={(count-3)/span:.4f}",
              f"range={min(rates):.4f}..{max(rates):.4f} first_median={statistics.median(v[6] for v in data):.4f} overall={count/total:.4f}")
