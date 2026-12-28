"""Exact arithmetic decomposition of observed FK generation rates; no attribution to a port."""
import csv
from math import isclose, log
from pathlib import Path
import sys


HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-draft-cost"))
import retune as cost
from retune import cross, read


def rates(row):
    pred, out, passes = (int(row[k]) for k in ("continued", "output_continued", "passes"))
    assert 0 < out <= pred and pred == passes + int(row["hits"])
    time = float(row["decode_s"])
    assert time > 0 and passes > 0
    return pred / passes, out / pred, time / passes, out / time


def decompose(trial, old, new):
    n1, v1, t1, r1 = rates(old)
    n2, v2, t2, r2 = rates(new)
    count = log(n1 / n2)
    visible = log(v1 / v2)
    latency = log(t2 / t1)
    assert isclose(count + visible + latency, log(r1 / r2), abs_tol=1e-10)
    numbers = dict(old_output_ps=r1, new_output_ps=r2, old_predictions_per_pass=n1,
                   new_predictions_per_pass=n2, old_ms=t1*1000, new_ms=t2*1000,
                   count_log_loss=count, eos_log_loss=visible, time_log_loss=latency,
                   total_log_loss=log(r1/r2))
    return dict(trial=trial, **{k:round(v, 8) for k, v in numbers.items()})


def records():
    selection = cross.modes(*cross.locks())["FK"]
    assert selection[1] == cost.K
    def summary(stage):
        found = [r for r in read(cross.HERE / "board" / stage / "summary.csv")
                 if tuple(r[k] for k in ("port", "draft", "attention", "swiglu")) == selection]
        assert [r["trial"] for r in found] == ["1", "2", "all"]
        return found
    for old, new in zip(summary("history"), summary("coding"), strict=True):
        yield decompose(old["trial"], old, new)


if __name__ == "__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    print(cross.m.csv_text(records()), end="")
