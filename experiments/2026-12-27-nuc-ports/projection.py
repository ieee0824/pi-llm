"""Counterfactual work on previously observed decode traces, never a speed claim.

Same width mix for each kernel. Exclude the first prediction (and hence all
prefill panels). Do not multiply a predicted inner-loop ratio by board tok/s.
"""
import csv
from itertools import product
from pathlib import Path
import sys

from audit_ports import BODY, HEAD, HERE, PREV, PORTS, MODEL, GUIDE, UNFUSED, frames


# Each value identifies a linked loop, independent of the public mode name.
def loop(port, n):
    family = {"fold": ("fold", "fold", "pipe"),
              "mix": ("fold", "fold", "shuffle"),
              "split1": ("split", "fold", "shuffle")}.get(port, (port,) * 3)
    return family[(1, 2, 4).index(n)] + str(n)


def history():
    expected = {}
    for code, series, model in (("B", "A", UNFUSED), ("G80", "W", GUIDE)):
        total = proposals = hits = 0
        decode = 0.
        for trial in (1, 2):
            text = (PREV / "board" / f"{series}{trial}.log").read_text()
            raw = [l.removeprefix("> ") for l in text.splitlines()]
            assert "KERNEL " + model in raw and f"MODEL {MODEL} {model}" in raw
            assert raw.count("DRAFT 1 80") == (model == GUIDE)
            timings = [dict(x.split("=") for x in l.split()[2:])
                       for l in raw if l.startswith("NUC timing ")]
            stats = [list(map(int, l.split()[1:])) for l in raw if l.startswith("STATS ")]
            assert len(stats) == 12
            for frame, t, (p, h, jobs, fails) in zip(frames(text), timings, stats, strict=True):
                assert frame == expected.setdefault(frame[0], frame)
                n = len(frame) - 2
                assert n == int(t["predictions"]) and 0 <= h <= p < n-h
                assert jobs > 0 and fails == 0
                total += n-1
                proposals += p
                hits += h
                decode += float(t["decode_s"])
        assert len(expected) == 12 and total == 948
        assert (proposals, hits) == ((350, 300) if code == "G80" else (0, 0))
        visits = (total - hits - proposals, proposals)
        assert min(visits) >= 0
        size = sum(visits) * (BODY + HEAD) * 160
        print(series, "observed continue/s", round(total/decode, 5),
              "logical GB/s", round(size/decode/1e9, 4), file=sys.stderr)
        # A supplies counts ONLY. Use the same eight-row baseline for B and G80.
        yield code, visits, total


def rows(folder):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    with (folder/"summary.csv").open() as f:
        model = {r["name"]: r for r in csv.DictReader(f)}
    with (folder/"limits.csv").open() as f:
        floors = {r["kernel"]: r for r in csv.DictReader(f)}
    assert set(model) == set(floors) == {loop(k, n) for k, n in product((*PORTS, "expanded"), (1, 2, 4))}
    yield ("series", "port", "n1_passes", "n2_passes", "predictions", "MB_per_prediction",
           "Mcycles_per_prediction", "stock_over_cost", "width5_ratio", "vector_floor_ratio",
           "pct_from_n2", "uops_per_pass_panel", "uops_div_5", "uncached_bytes_div_16")
    for code, visits, total in history():
        passes = sum(visits)
        panels = (BODY + HEAD) / total
        for k in PORTS:
            def cost(field, data=model):
                return sum(c * float(data[loop(k, n)][field])
                           for n, c in enumerate(visits, 1))
            work = (cost("cycles"), cost("dispatch5_cycles"), cost("vector_floor_cycles", floors))
            if k == "stock":
                base = work
            two = visits[1]*float(model[loop(k, 2)]["cycles"])
            uops = cost("uops")/passes
            yield (code, k, *visits, total, *(round(x, 5) for x in (
                passes*panels*160/1e6, work[0]*panels/1e6,
                *(a/b for a,b in zip(base, work, strict=True)),
                100*two/work[0], uops, uops/5, cost("bytes")/passes/16)))


if __name__ == "__main__":
    csv.writer(sys.stdout, lineterminator="\n").writerows(rows(
        Path(sys.argv[1]) if len(sys.argv) > 1 else HERE/"final"))
