"""Estimate one- and two-position costs from development traces only."""
import argparse
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
import sys

import threshold as t


def fit(rows):
    # Through the origin. The two coefficients are seconds per forward pass.
    aa = ab = bb = at = bt = 0
    for row in rows:
        a, b, y = row["single_passes"], row["double_passes"], row["decode_s"]
        aa += a*a
        ab += a*b
        bb += b*b
        at += a*y
        bt += b*y
    det = aa*bb - ab*ab
    if det <= 0:
        raise ValueError("need distinct mixes of pass widths")
    return (bb*at - ab*bt)/det, (aa*bt - ab*at)/det


def time_at(row, costs):
    return costs[0]*row["single_passes"] + costs[1]*row["double_passes"]


def tables(stages, mode):
    rows = [dict(stage=stage, **r) for stage, data in stages
            for r in t.compare.aggregate(data) if r["kernel"] == t.KERNEL]
    dev = [r for r in rows if r["stage"] == "dev" and r["trial"] != "all"]
    assert len(dev) == 2*len(t.ORDER)
    if mode == "fits":
        samples = [("all", dev)] + [(f"round{n}", [r for r in dev if r["trial"] == n])
                                     for n in (1, 2)]
        for x in t.ORDER:
            samples.append((f"omit{x}", [r for r in dev if r["port"] != t.case(x)[1]]))
        for label, sample in samples:
            a, b = fit(sample)
            yield dict(development=label, samples=len(sample), single_ms=round(1000*a, 6),
                       double_ms=round(1000*b, 6), break_even=round(b/a-1, 6))
        return
    assert mode == "estimates"
    costs = fit(dev)
    bases = {(r["stage"], r["trial"]):r for r in rows if r["port"] == t.case(80)[1]}
    for r in rows:
        s, n = r["stage"], r["trial"]
        base = bases[s,n]
        assert r["continued"] == base["continued"]
        delta = r["proposed"] - base["proposed"]
        added = r["hits"] - base["hits"]
        expected = time_at(r, costs)
        measured = r["decode_s"]
        yield dict(stage=s, trial=n, threshold=r["port"].split(":")[1],
                   singles=r["single_passes"], doubles=r["double_passes"],
                   delta_proposals=delta, delta_hits=added,
                   hits_per_added=round(added/delta, 6) if delta else "",
                   seconds=measured, estimate_s=round(expected, 6),
                   relative_error=round(expected/measured-1, 6),
                   actual_speedup=round(base["decode_s"]/measured, 6),
                   predicted_speedup=round(time_at(base, costs)/expected, 6))


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    parser.add_argument("mode", choices=["fits", "estimates"])
    args = parser.parse_args()
    with redirect_stdout(StringIO()):
        stages = t.run(args.root)
    t.compare.save(tables(stages, args.mode), sys.stdout)
