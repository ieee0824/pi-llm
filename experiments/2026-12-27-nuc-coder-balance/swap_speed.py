"""Verify the live /swap path against the matched non-speculative run."""
from statistics import median
from math import isclose
from board import HERE, MODELS, trials, records


def measure(run):
    base = list(trials(HERE / f"small-fresh-B-{run}.log", "small", "fresh", "B", run))
    rows = iter(records(HERE / f"swap-speed-{run}.log"))
    big = ["MODEL", *MODELS["large"].split(), "pi-avx2-mp"]
    small = ["MODEL", *MODELS["small"].split(), "pi-trio-avx2-mp"]
    assert next(rows) == ["REUSE", "1"]
    assert next(rows) == big and next(rows) == small
    for ref in base:
        assert next(rows) == ["INPUT", *map(str, ref.prompt)]
        assert next(rows) == ["PREFIX", str(ref.used)]
        for token in ref.output:
            assert next(rows) == ["TOKEN", *token], ref.task
        assert next(rows) == ["DONE", "eos" if ref.eos else "limit"]
        t = next(rows)
        assert t[0] == "timing"
        times = dict(x.split("=") for x in t[1:])
        n = len(ref.output)
        assert [int(times[k]) for k in ("inputs", "reused", "predictions")] == [len(ref.prompt), ref.used, n]
        first, decode = float(times["first_s"]), float(times["decode_s"])
        assert 0 < first < 180 and 0 < decode < 180
        assert isclose((n-1)/decode, float(times["predictions_per_s"]), rel_tol=0.0001)
        tag, a, b, count, failures = next(rows)
        proposed, accepted = int(a), int(b)
        assert tag == "STATS" and 0 <= accepted <= proposed < n and failures == "0"
        batches = (len(ref.prompt)-ref.used+15)//16
        steps = n-1-accepted
        jobs = 120*batches + 1 + 121*steps
        assert jobs == int(count)
        total_rows = (batches+steps)*24*(1152+896+2*4864+896) + (steps+1)*151936
        assert next(rows) == ["AVX2", *([str(3*jobs)]*3), "0", str(total_rows)]
        yield n, first, decode, proposed, accepted
    assert next(rows) == big and next(rows) == big and next(rows) == ["DETACHED"]
    assert not list(rows)


def report(label, rows):
    n, first, decode, proposed, accepted = zip(*rows)
    print(label, f"n={len(n)}", f"predictions={sum(n)}", f"accepted={sum(accepted)}/{sum(proposed)}",
          f"pred/s={(sum(n)-len(n))/sum(decode):.4f}", f"first_med={median(first):.4f}",
          f"total_med={median(a+b for a,b in zip(first,decode)):.4f}",
          f"total={sum(first)+sum(decode):.4f}")


if __name__ == "__main__":
    assert __debug__
    runs = [list(measure(r)) for r in (1, 2)]
    for i, rows in enumerate(runs, 1):
        report(i, rows)
    report("combined", runs[0]+runs[1])
