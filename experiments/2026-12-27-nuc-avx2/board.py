"""Emit the preregistered AVX2 comparisons and audit the real board traces."""
import argparse
import hashlib
import sys
from pathlib import Path
from statistics import median

HERE = Path(__file__).resolve().parent
OLD = HERE.parent / "2026-12-27-nuc-trio"
sys.path.insert(0, str(OLD))
import device
from report import report

PLAIN = ("pi-wide-mp", "pi-avx2-mp")
TRIO = ("pi-trio-wide-mp", "pi-trio-avx2-mp")


def setup(mode):
    if mode == "confirm":
        prompts = HERE / "device.txt"
        assert hashlib.sha256(prompts.read_bytes()).hexdigest() == (
            "c0c84442f50e45ede91c033d8d6f2f915a2d7c96bcf76c018644cbb41377e48a")
        return TRIO, prompts.read_text().splitlines(), 2, 96, "QW41"
    if mode == "screen":
        return PLAIN + TRIO, device.DEV.read_text().splitlines(), 1, 64, "QW41"
    if mode == "long":
        return TRIO, device.LONG.read_text().splitlines(), 1, 256, "QW41"
    if mode == "packed":
        return TRIO, *device.setup("packed", TRIO[0])[1:]
    if mode == "compact":
        return (TRIO[1],), *device.setup("compact", TRIO[0])[1:]
    raise ValueError(mode)


def vectors(path, rows, prefixes=None):
    jobs = None
    counters = []
    for _, fields in device.records(path):
        if fields[0] == "STATS":
            assert jobs is None
            jobs = int(fields[3])
        if fields[0] == "AVX2":
            assert jobs and len(fields) == 6
            t = rows[len(counters)]
            v = tuple(map(int, fields[1:]))
            if "avx2" in t.kernel:
                # Three AP callbacks per matrix. Rows count matrix rows
                # once per batch, including positions paired in one run.
                reused = 0 if prefixes is None else prefixes[len(counters)]
                batches = (len(t.ids) - reused + 15) // 16
                decode = t.steps - t.accepted
                assert jobs == 120*batches + 1 + 121*decode
                expected = (batches + decode) * 24 * (1152 + 896 + 2*4864 + 896)
                expected += (1 + decode) * 151936
                assert v[0] == 3*jobs == v[2] and 0 <= v[1] <= v[0], (t.question, v, jobs)
                assert v[3:] == (0, expected), (t.question, v, expected)
            else:
                assert v == (0, 0, 0, 0, 0)
            counters.append(v)
            jobs = None
    assert jobs is None and len(counters) == len(rows)
    print("AVX2 entered changed restored skipped rows", *map(sum, zip(*counters)))


def ratios(rows, rates, pair):
    a, b = pair
    by_question = []
    for q in sorted({t.question for t in rows}):
        groups = [[t for t in rows if t.question == q and t.kernel == k] for k in pair]
        assert len(groups[0]) == len(groups[1]) and groups[0]
        assert len({(t.proposed, t.accepted) for group in groups for t in group}) == 1
        span_a, span_b = (sum(t.span for t in group) for group in groups)
        if span_b:
            by_question.append(span_a / span_b)
            print(f"q={q} {b}/{a}={span_a/span_b:.5f}")
        else:
            assert span_a == 0
            print(f"q={q} {b}/{a}=NA")
    print(b, "vs", a, f"pooled={rates[b]/rates[a]:.5f}",
          f"range={min(by_question):.5f}..{max(by_question):.5f}",
          f"median={median(by_question):.5f} faster={sum(x > 1 for x in by_question)}/{len(by_question)}")


def check_old(mode, rows):
    old_mode = "extra" if mode == "long" else mode
    previous = OLD / ("board-" + old_mode + ".log")
    ref = {t.question: t for t in device.read_board(previous, *device.setup(old_mode, TRIO[0]))
           if t.kernel == TRIO[0]}
    assert len(ref) == len({t.question for t in rows})
    for t in rows:
        u = ref[t.question]
        assert t.equal(u), (t.question, t.kernel)
        if t.kernel in TRIO:
            assert (t.proposed, t.accepted) == (u.proposed, u.accepted)
    print("identical_to_previous_EFI", sum(len(t.predictions) for t in ref.values()))


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("mode", choices=["screen", "confirm", "long", "packed", "compact"])
    g = p.add_mutually_exclusive_group(required=True)
    g.add_argument("--commands", action="store_true")
    g.add_argument("--log", type=Path)
    args = p.parse_args()
    settings = setup(args.mode)
    kernels, prompts, rounds, limit, fmt = settings
    assert len(set(prompts)) == {"screen": 3, "confirm": 6, "long": 12, "packed": 4, "compact": 12}[args.mode]
    if args.commands:
        for cmd in device.commands(kernels, prompts, rounds, fmt):
            print(cmd)
            if cmd == "/stats":
                print("/avx")
        return
    rows = list(device.read_board(args.log, *settings))
    rates = report(rows, kernels, len(prompts), rounds, limit, fmt)
    vectors(args.log, rows)
    if args.mode != "confirm":
        check_old(args.mode, rows)
    if args.mode == "screen":
        ratios(rows, rates, PLAIN)
    if args.mode != "compact":
        ratios(rows, rates, TRIO)


if __name__ == "__main__":
    main()
