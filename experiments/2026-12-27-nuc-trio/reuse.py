"""Prepare and validate three crossover repetitions of the prefix experiment."""
import json
from pathlib import Path
from statistics import median
import sys
from device import CANDIDATES, MODELS, ROOT, records
from report import Trial

ORDER = ("off", "on", "on", "off", "off", "on")


def commands():
    a, b = (ROOT / "reuse.txt").read_text().splitlines()
    for prompt in (a, b, b):
        print("/ask " + json.dumps(prompt, ensure_ascii=False))
        print("/stats")
    print("/detach")


def read(path, kernel, on):
    seen = ready = done = detached = False
    n = 0
    for t, f in records(path):
        if f[0] == "MODEL":
            assert tuple(f[1:]) == ("QW41", *MODELS["QW41"], kernel)
            seen = True
        elif f[0] == "INPUT":
            assert seen and not ready
            ready, start, ids = True, t, tuple(f[1:])
            prefix, predictions, times = None, [], []
        elif f[0] == "PREFIX":
            assert on and ready and prefix is None
            prefix = int(f[1])
        elif f[0] == "TOKEN":
            assert ready and not done
            times.append(t - start)
            predictions.append(tuple(f[1:]))
        elif f[0] == "DONE":
            assert ready
            done = f[1]
        elif f[0] == "STATS":
            assert ready and done and int(f[4]) == 0
            assert (prefix is not None) == on
            row = Trial(1, n, "QW41", kernel, ids, predictions, done, times, int(f[1]), int(f[2]))
            row.validate(6)
            yield prefix or 0, row
            n += 1
            done = ready = False
        elif f[0] == "DETACHED":
            detached = True
    assert n == 3 and not ready and detached


def report(kernel, folder):
    assert kernel in CANDIDATES
    refs, samples = {}, {}
    print("run mode query inputs reused first_s predictions")
    for i, flag in enumerate(ORDER, 1):
        on = flag == "on"
        for q, (prefix, row) in enumerate(read(folder / f"reuse-{i}-{flag}.log", kernel, on)):
            assert row.equal(refs.setdefault(min(q, 1), row))
            if not on or q == 0:
                assert prefix == 0
            elif q == 1:
                assert 24 < prefix < len(row.ids)-1
                expected = next(j for j, (x, y) in enumerate(zip(refs[0].ids, row.ids)) if x != y)
                assert prefix == expected
            else:
                assert prefix == len(row.ids)-1
            print(i, flag, q+1, len(row.ids), prefix, f"{row.elapsed[0]:.6f}", len(row.predictions))
            samples.setdefault((flag, q), []).append(row.elapsed[0])
    assert refs[0].ids != refs[1].ids
    for q in range(3):
        off, on = (median(samples[f, q]) for f in ("off", "on"))
        print(q+1, f"off={off:.6f} on={on:.6f} ratio={off/on:.3f}")


if __name__ == "__main__":
    if sys.argv[1:] == ["--commands"]:
        commands()
    elif len(sys.argv) in (2, 3):
        report(sys.argv[1], Path(sys.argv[2]) if len(sys.argv) == 3 else ROOT)
    else:
        raise SystemExit("usage: reuse.py --commands | reuse.py KERNEL [LOG_FOLDER]")
