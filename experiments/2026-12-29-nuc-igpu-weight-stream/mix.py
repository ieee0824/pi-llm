"""Apply earlier lookahead widths to output-layer times. Offline arithmetic only."""
from argparse import ArgumentParser
import csv
from pathlib import Path
from statistics import median
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import rated
from rated import stream, readout, check, session, columns
import traffic


def mix(name):
    """Keep one copy of the task mix after validating both archived repeats."""
    trials = {}
    with (traffic.ROOT/name/"answers.csv").open() as f:
        for r in csv.DictReader(f):
            if tuple(r[k] for k in ("port", "draft", "attention", "swiglu")) != (
                    "zswap", "3:40:dep-80-70-70", "soft", "wide"):
                continue
            job = trials.setdefault(int(r["trial"]), {})
            t = int(r["task"])
            counts = tuple(int(r[f"w{i}"]) for i in range(1, 5))
            n = int(r["n"])-1
            # A width k contains one target token and k-1 draft proposals.
            check(t not in job and min(counts) >= 0 and sum(counts)+int(r["hits"]) == n
                  and sum(i*v for i, v in enumerate(counts)) == int(r["proposed"]),
                  "inconsistent speculative widths")
            job[t] = counts, n, r["digest"]
    check(set(trials) == {1, 2} and trials[1] == trials[2], "non-repeating mix")
    jobs = trials[1]
    check(sorted(jobs) == list(range(1, {"coding": 8, "history": 12}[name]+1)), "missing tasks")
    return tuple(sum(c) for c in zip(*(v[0] for v in jobs.values())))


def paired(h):
    """Select the predeclared comparison only, excluding diagnostics and extra limits."""
    n = len(readout.plan(h))
    if len(h.runs) == n:
        check(not readout.check_prefix(h), "incomplete stock")
        groups = h.runs
    else:
        check(not rated.remaining(h, explore=len(h.runs) > len(rated.plan(h))), "incomplete")
        groups = h.runs[:n]+[r for r in h.runs[n:] if r[1] not in stream.LIMITS
                            and r[1].startswith("rated")]
    cpu = tuple(map(median, zip(*(c for c, _, _ in groups[0][2][1:]))))
    table = {}
    for r in groups:
        table.setdefault(r[1], []).append(tuple(map(median, columns(r))))
    check(len(cpu) == 4 and all(len(v) == 2 for v in table.values()), "unpaired timing")
    return cpu, table


def summarize(h, name):
    cpu, table = paired(h)
    weights = mix(name)
    total = sum(weights)

    def avg(t):
        return sum(c*v for c, v in zip(weights, t, strict=True))/total

    # Only the first visit may affect the selected mode and widths.
    pick = min(table, key=lambda k: avg(table[k][0]))
    first, repeat = table[pick]
    used = tuple(a < b for a, b in zip(first, cpu))
    hybrid = tuple(t if flag else c for t, flag, c in zip(repeat, used, cpu))
    calls = sum(w for w, flag in zip(weights, used) if flag)
    print(f"mix={name} widths={','.join(map(str,weights))} calls={total} chosen={pick}")
    print(f"  ms_per_call CPU4={avg(cpu):.5f} GPU_first={avg(first):.5f} GPU_repeat={avg(repeat):.5f} "
          f"repeat_margin_ms={avg(cpu)-avg(repeat):.5f}")
    gain = (avg(cpu)-avg(hybrid))*total
    margin = f"{gain/calls:.5f}" if calls else "NA"
    print(f"  GPU_widths={','.join(str(i) for i,b in enumerate(used,1) if b) or 'none'} "
          f"GPU_calls={calls} mixed_repeat_ms_per_call={avg(hybrid):.5f} "
          f"mixed_margin_per_GPU_call_ms={margin}")


if __name__ == "__main__":
    p = ArgumentParser(description=__doc__)
    p.add_argument("logs", type=Path, nargs="+")
    h = session.read_logs(p.parse_args().logs, stream.History)
    print("Output head only, fixed archived counts, GPU excludes packing and submission.")
    for workload in ("coding", "history"):
        summarize(h, workload)
