"""Compare outputs and elapsed time against the previous NUC and Pi logs."""
import sys
from board import HERE, OLD, TRIO, setup, device
from versus import history, raspberry, compare, divergence


def inputs(rows):
    return [(t.question, t.ids, [x[0] for x in t.predictions], t.elapsed[0], t.span)
            for t in rows]


def main():
    old, new = TRIO
    previous = list(device.read_board(OLD / "board-extra.log", *device.setup("extra", old)))
    rows = list(device.read_board(HERE / "long.log", *setup("long")))
    reference = {t.question: t for t in previous}
    assert all(t.equal(reference[t.question]) for t in rows)
    groups = {"fast": list(history()), "Pi-A": list(raspberry("A", 3)),
              "Pi-D": list(raspberry("D", 4)), "previous-EFI": inputs(previous)}
    for kernel in TRIO:
        groups[kernel] = inputs(t for t in rows if t.kernel == kernel)
    compare(groups, new)
    if sys.argv[1:] == ["--compact"]:
        packed = list(device.read_board(HERE / "compact.log", *setup("compact")))
        compare({"QW41": groups[new], "QW4B": inputs(packed)}, "QW4B")
        for t in packed:
            divergence(f"QW41_vs_QW4B q={t.question}", reference[t.question].predictions, t.predictions)
    else:
        assert not sys.argv[1:]


if __name__ == "__main__":
    main()
