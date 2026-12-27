"""Recheck the SSE2 prefix cases under AVX2, including per-AP counters."""
import argparse
from contextlib import redirect_stdout
import io
from pathlib import Path
from statistics import median

from board import HERE, OLD, TRIO, vectors
import reuse


def commands():
    original = io.StringIO()
    with redirect_stdout(original):
        reuse.commands()
    for cmd in original.getvalue().splitlines():
        print(cmd)
        if cmd == "/stats":
            print("/avx")


def verify(folder):
    samples = {}
    print("run mode query inputs reused first_s predictions")
    for i, flag in enumerate(reuse.ORDER, 1):
        name = f"reuse-{i}-{flag}.log"
        ref = list(reuse.read(OLD / name, TRIO[0], flag == "on"))
        data = list(reuse.read(folder / name, TRIO[1], flag == "on"))
        assert len(ref) == len(data) == 3
        for q, ((p, t), (prior, old)) in enumerate(zip(data, ref), 1):
            assert p == prior == ((0, 87, 101)[q-1] if flag == "on" else 0)
            assert t.equal(old) and (t.proposed, t.accepted) == (old.proposed, old.accepted)
            print(i, flag, q, len(t.ids), p, f"{t.elapsed[0]:.6f}", len(t.predictions))
            samples.setdefault((flag, q), []).append(t.elapsed[0])
        vectors(folder / name, [t for p, t in data], [p for p, t in data])
    for q in range(1, 4):
        a, b = [samples[flag, q] for flag in ("off", "on")]
        print(q, f"off={median(a):.6f} [{min(a):.6f},{max(a):.6f}]",
              f"on={median(b):.6f} [{min(b):.6f},{max(b):.6f}] ratio={median(a)/median(b):.3f}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--commands", action="store_true")
    parser.add_argument("--logs", type=Path, default=HERE)
    args = parser.parse_args()
    if args.commands:
        commands()
    else:
        verify(args.logs)
