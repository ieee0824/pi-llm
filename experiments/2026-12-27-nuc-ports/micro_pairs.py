"""Paired, within-round diagnostics. Ratios above one favor the candidate."""
import csv
from pathlib import Path
from statistics import median
import sys

import compare
import ports_board as b
from projection import loop

PAIRS = (
    ("H1", "direct", "gpr"), ("H2", "pipe", "shuffle"),
    ("H3", "direct", "pipe"), ("H4", "pipe", "fold"),
    ("direct", "stock", "direct"), ("staged", "stock", "pipe"),
    ("split", "pipe", "split"), ("split-vs-fold", "fold", "split"),
    ("expanded", "stock", "expanded"), ("mix", "stock", "mix"),
    ("mix-vs-fold", "fold", "mix"), ("split1-vs-mix", "mix", "split1"),
)


def rows(text):
    data, modes = b.micro.load(text, False)
    assert modes == b.micro.LATEST

    def estimates(table, key):
        with (b.HERE/"revb"/(table+".csv")).open() as f:
            return {r["name"]: float(r[key]) for r in csv.DictReader(f)}

    mca = estimates("summary", "cycles")
    uica = estimates("uica", "predicted")
    for label, left, right in PAIRS:
        for n in b.micro.WIDTHS:
            src, dst = loop(left, n), loop(right, n)
            for size in b.micro.SETS:
                a, z = data[left,n,size], data[right,n,size]
                ratios = [x/y for x,y in zip(a,z,strict=True)]
                assert len(ratios)==5
                yield dict(contrast=label, baseline=left, candidate=right, n=n, size=size,
                           same_loop=int(src==dst), trials=len(ratios), faster=sum(v>1 for v in ratios),
                           mca=round(mca[src]/mca[dst],6), uica=round(uica[src]/uica[dst],6),
                           measured=round(median(a)/median(z),6),
                           paired_min=round(min(ratios),6), paired_median=round(median(ratios),6),
                           paired_max=round(max(ratios),6))


if __name__=="__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    compare.save(rows(Path(sys.argv[1]).read_text()),sys.stdout)
