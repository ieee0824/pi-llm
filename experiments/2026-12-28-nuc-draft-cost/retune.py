"""Development data only. Predict time spent on all verified positions, including rejects."""
import argparse
import csv
from dataclasses import dataclass
import io
from pathlib import Path
from statistics import mean
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-3b-code"))
import cross
from attention_board import calibrate as c
import savings
from context import read

STEPS = c.HERE / "board"
K = "3:40:dep-80-70-70"
WIDTHS = ("w1", "w2", "w3", "w4")
COUNT = 707


def keys(prompt, start, width):
    assert prompt > 0 and start >= 0 and 1 <= width <= 4
    return width * (prompt + start) + width * (width + 1) // 2


def baseline(prompts):
    sums = [[] for _ in WIDTHS]
    for r in read(STEPS / "dev/bursts.csv"):
        if r["port"] != c.SWAP or r["draft"] not in (c.PREFER, c.D2, c.D3, c.WIDE):
            continue
        w = int(r["width"])
        sums[w-1].append(keys(prompts[int(r["task"])], int(r["start"]), w))
    src = [r for r in read(STEPS / "dev/costs.csv") if r["port"] == c.SWAP]
    assert [len(x) for x in sums] == [int(r["count"]) for r in src]
    assert [int(r["width"]) for r in src] == list(range(1, 5))
    slopes = read(savings.HERE / "slopes.csv")
    assert (slopes[0]["group"], slopes[0]["trial"], slopes[0]["omit"]) == ("single", "all", "0")
    slope = float(slopes[0]["us_per_key"]) / 1000
    assert slope == 0.03520136
    return [float(r["estimated_ms"]) for r in src], list(map(mean, sums)), slope


def coefficients():
    (port, attn, gate), draft = cross.locks()
    assert (port, draft) == (c.SWAP, K)
    def fit(folder, field, value):
        if value == "ref":
            return 0., 0.
        a, b, n = savings.fit(read(folder / "board/dev/bursts.csv"), field, value)
        assert n == 596
        return a / 1000, b / 1000
    a, b = fit(savings.HERE, "attention", attn)
    g, zero = fit(cross.gate.HERE, "swiglu", gate)
    assert zero == 0
    return a + g, b


@dataclass(frozen=True)
class Cost:
    # Original width prices exclude head calls. Correction is per verified position.
    base: float
    decrease: float
    heads: int

    def elapsed(self, factor, fee):
        ms = self.base + self.heads * fee - self.decrease * factor
        assert ms > 0
        return ms


def weigh(counts, visits, ref, changes):
    costs, centers, slope = ref
    a, b = changes
    widths = counts[:4]
    charge = sum(n * (ms - center * slope)
                 for n, ms, center in zip(widths, costs, centers, strict=True))
    n = sum(w * count for w, count in enumerate(widths, 1))
    return Cost(charge + visits * slope, a * n + b * visits, counts[-1])


def replay():
    prompts = {q: len(ids) for q, _, ids in c.m.question_set("policy")[0]}
    seqs = {q: [x.token for x in data] for q, data in c.load()[0].items()}
    assert len(seqs) == 10 and seqs.keys() == prompts.keys()
    ref = baseline(prompts)
    changes = coefficients()
    totals, samples = {}, {}
    # Replay in the previously frozen order so ties do not depend on the new scores.
    for row in read(STEPS / "dev/estimates.csv"):
        name = row["draft"]
        first, cfg = c.config(name)
        offers = c.offers(first)["ind" if cfg.mode == "ind" else "dep"]
        assert row["port"] == c.SWAP and name == c.name(first, cfg) and name not in totals
        by_q, visits = {}, 0
        samples[name] = {}
        for q, tokens in seqs.items():
            trace = []
            counts = c.p.walk(q, tokens, offers, cfg, c.LIMIT, trace=trace)
            length = sum(keys(prompts[q], start, width) for start, _, width, _ in trace)
            visits += length
            by_q[q] = counts
            samples[name][q] = weigh(counts, length, ref, changes)
        counts = c.p.combine(by_q.values())
        assert sum(counts[:7]) == COUNT
        assert counts[:4] == tuple(int(row[k]) for k in WIDTHS)
        assert (sum(counts[4:7]), counts[-1]) == (int(row["hits"]), int(row["extra_heads"]))
        assert round(c.p.elapsed(counts, ref[0], c.FEE), 6) == float(row["ms"])
        positions = sum(w * n for w, n in enumerate(counts[:4], 1))
        totals[name] = {k: int(row[k]) for k in (*WIDTHS, "hits", "extra_heads")}
        totals[name].update(positions=positions, keys=visits)
    assert len(samples) == 8109
    return totals, samples


def saved(before, after):
    assert before > 0 and after > 0
    return round(100 * (1 - after / before), 6)


def project(samples, factor=1., fee=.5):
    return {d: sum(r.elapsed(factor, fee) for r in by_q.values()) for d, by_q in samples.items()}


def leave_one(samples):
    main = project(samples)
    base = new = 0.
    for q, ref in samples[K].items():
        train = {d: ms - samples[d][q].elapsed(1., .5) for d, ms in main.items()}
        best = min(train, key=train.get)
        before = ref.elapsed(1., .5)
        after = samples[best][q].elapsed(1., .5)
        base += before
        new += after
        yield dict(omit=q, draft=best, base_ms=round(before, 6), selected_ms=round(after, 6),
                   reduction_pct=saved(before, after))
    yield dict(omit="all", draft="varies", base_ms=round(base, 6), selected_ms=round(new, 6),
               reduction_pct=saved(base, new))


def compare(totals, samples):
    old = project(samples, 0.)
    seen = set()
    for row in read(STEPS / "policy/summary.csv"):
        if row["trial"] != "all" or row["port"] != c.SWAP or row["draft"] == c.m.ONE:
            continue
        name = row["draft"]
        seen.add(name)
        counts = totals[name]
        for k in (*WIDTHS, "hits"):
            assert int(row[k]) == 2 * counts[k]
        assert int(row["proposed"]) == 2 * sum(i * counts[k] for i, k in enumerate(WIDTHS))
        observed = 500 * float(row["decode_s"])
        yield dict(draft=name, observed_ms=round(observed, 6), predicted_ms=round(old[name], 6),
                   error_pct=round(100 * (old[name] / observed - 1), 6))
    assert len(seen) == 6 and K in seen


def sensitivity(samples):
    main = project(samples)
    chosen = min(main, key=main.get)
    for factor in (0., .75, 1., 1.25):
        for fee in (0., .5, 1.):
            costs = project(samples, factor, fee)
            best = min(costs, key=costs.get)
            yield dict(factor=factor, fee_ms=fee, draft=best, base_ms=round(costs[K], 6),
                       best_ms=round(costs[best], 6), reduction_pct=saved(costs[K], costs[best]),
                       fixed=chosen, fixed_reduction_pct=saved(costs[K], costs[chosen]))


def results():
    totals, samples = replay()
    old, main = project(samples, 0.), project(samples)
    grid = (dict(draft=d, **totals[d], ref_ms=round(old[d], 6), ms=round(ms, 6),
                 pps=round(1000 * COUNT / ms, 6), reduction_pct=saved(main[K], ms))
            for d, ms in main.items())
    for name, items in (("validation", compare(totals, samples)), ("grid", grid),
                        ("sensitivity", sensitivity(samples)), ("omitted", leave_one(samples))):
        data = list(items)
        stream = io.StringIO()
        writer = csv.DictWriter(stream, fieldnames=data[0], lineterminator="\n")
        writer.writeheader()
        writer.writerows(data)
        yield name + ".csv", stream.getvalue().encode()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, help="write new CSVs only, otherwise compare archived CSVs")
    args = parser.parse_args()
    if not __debug__:
        raise ValueError("enable assertions")
    for name, data in results():
        if args.out:
            with (args.out / name).open("xb") as dest:
                dest.write(data)
        else:
            assert (HERE / name).read_bytes() == data, name
        print(name, len(data.splitlines()) - 1)
