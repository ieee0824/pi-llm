"""Compare QW41 on identical input IDs, including a same-output subset."""
from argparse import ArgumentParser
from statistics import median
import sys
import tarfile
from device import ROOT, read_board, setup
sys.path.insert(0, str(ROOT.parent / "2026-12-27-nuc-pi-speed"))
from compare import read
from long_compare import margin
from long_run import trials

OLD = ROOT.parent / "2026-12-27-nuc-pi-speed"
PI = ROOT.parent / "2026-12-26-qwen-15tps-plan/device"


def history():
    for (q, fmt, k), ids, tokens, first, span, _ in read(OLD / "long.log", trials(), 256):
        if (fmt, k) == ("QW41", "fast"):
            yield q, ids, [x[0] for x in tokens], first, span


def raspberry(mode, number):
    for rep in range(1, 5):
        with tarfile.open(PI / f"final{rep}-{number}.tar.gz") as archive:
            for q in range(1, 13):
                log = archive.extractfile(f"{q}-{mode}.log").read().decode(errors="replace").splitlines()
                ids = tuple(next(s for s in log if s.startswith("INPUT ")).split()[1:])
                rows = [s.split() for s in log if s.startswith("TOKEN ")]
                assert all(int(row[1]) == i+1 for i, row in enumerate(rows))
                times = [int(row[-1]) * 1e-6 for row in rows]
                yield q, ids, [x[2] for x in rows], times[0], times[-1]-times[0]


def metrics(rows):
    assert rows
    n = sum(len(x[2]) for x in rows)
    speed = (n-len(rows)) / sum(x[4] for x in rows)
    overall = n / sum(x[3]+x[4] for x in rows)
    return speed, overall, median(x[3] for x in rows)


def divergence(name, left, right):
    for i, (a, b) in enumerate(zip(left, right), 1):
        if a[0] != b[0]:
            print(name, f"position={i} left={a[0]}/{a[1]} margin={margin(a[:4]):.8f}",
                  f"right={b[0]}/{b[1]} margin={margin(b[:4]):.8f}",
                  f"swapped={a[:2]==b[1::-1]}")
            break


def compare(groups, chosen):
    assert all(len(r) in (12, 48) for r in groups.values())
    ids, answers = {}, {}
    for name, rows in groups.items():
        speed, overall, first = metrics(rows)
        print(name, f"runs={len(rows)} decode={speed:.5f} incl_input={overall:.5f} first_median={first:.5f}")
        for q, inputs, tokens, _, _ in rows:
            assert ids.setdefault(q, inputs) == inputs
            assert answers.setdefault((name, q), tokens) == tokens
    assert len(ids) == 12 and len(answers) == 12 * len(groups)
    print("All 12 input sequences agree across engines and repetitions.")
    for name, rows in groups.items():
        if name == chosen:
            continue
        speed, overall, _ = metrics(rows)
        selected, combined, _ = metrics(groups[chosen])
        equal = [q for q in range(1, 13) if answers[chosen, q] == answers[name, q]]
        agree = total = 0
        diffs = []
        for q in range(1, 13):
            a, b = answers[chosen, q], answers[name, q]
            total += max(len(a), len(b))
            agree += sum(x == y for x, y in zip(a, b))
            first = next((i for i, (x, y) in enumerate(zip(a, b)) if x != y), min(len(a), len(b)))
            diffs.append("-" if first == max(len(a), len(b)) else str(first+1))
        print(chosen, "vs", name, f"decode={selected/speed:.5f} incl_input={combined/overall:.5f}",
              f"same={len(equal)}/12 matched_IDs={agree}/{total}", "first_diff="+",".join(diffs))
        if equal:
            a = metrics([r for r in groups[chosen] if r[0] in equal])
            b = metrics([r for r in rows if r[0] in equal])
            print("  identical answers", ",".join(map(str, equal)),
                  f"decode={a[0]:.5f}/{b[0]:.5f} ratio={a[0]/b[0]:.5f} incl_input_ratio={a[1]/b[1]:.5f}")


def main():
    p = ArgumentParser(description=__doc__)
    p.add_argument("kernel", nargs="?", default="fast")
    p.add_argument("--compact", action="store_true")
    p.add_argument("--other", choices=("pi-wide-mp", "pi-trio-wide-mp"))
    args = p.parse_args()
    groups = {"fast": list(history()), "Pi-A": list(raspberry("A", 3)), "Pi-D": list(raspberry("D", 4))}
    if args.kernel != "fast":
        modes = ["long"] if args.kernel in ("pi", "pi-wide") else ["long", "extra"]
        ref = {}
        for mode in modes:
            for t in read_board(ROOT / ("board-" + mode + ".log"), *setup(mode, args.kernel)):
                assert t.equal(ref.setdefault(t.question, t))
                groups.setdefault(t.kernel, []).append(
                    (t.question, t.ids, [x[0] for x in t.predictions], t.elapsed[0], t.span))
        if args.other:
            assert args.other not in groups
            for t in read_board(ROOT / "board-other.log", *setup("extra", args.other)):
                assert t.equal(ref[t.question])
                groups.setdefault(t.kernel, []).append(
                    (t.question, t.ids, [x[0] for x in t.predictions], t.elapsed[0], t.span))
    compare(groups, args.kernel)
    if args.kernel != "fast":
        for (q, fmt, name), _, pred, *_ in read(OLD / "long.log", trials(), 256):
            if (fmt, name) == ("QW41", "fast"):
                divergence(f"fast_vs_pi q={q}", pred, ref[q].predictions)
    if args.compact:
        assert args.kernel != "fast"
        rows = list(read_board(ROOT / "board-compact.log", *setup("compact", args.kernel)))
        compact = [(t.question, t.ids, [x[0] for x in t.predictions], t.elapsed[0], t.span) for t in rows]
        compare({"QW41": groups[args.kernel], "QW4B": compact}, "QW4B")
        for t in rows:
            divergence(f"QW41_vs_QW4B q={t.question}", ref[t.question].predictions, t.predictions)


if __name__ == "__main__":
    main()
