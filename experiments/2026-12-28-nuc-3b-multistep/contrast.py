"""Paired comparisons on the same prompts, with the same draft for kernel trials."""
import csv
from pathlib import Path
import sys
import argparse

import calibrate as c
from widths import HERE, PORT, m


def series(root, phase):
    path=root/phase
    with (path/"answers.csv").open() as f:
        rows=list(csv.DictReader(f))
    groups={}
    for r in rows:
        groups.setdefault((r["port"],r["draft"]),[]).append(r)
    if phase=="dev":
        pairs=[((PORT,d),(c.TRIPLE,d)) for d in ("2:80",c.D2,c.PREFER)]
        pairs += [((c.TRIPLE,d),(c.SWAP,d)) for d in (m.ONE,c.PREFER,c.D2,c.D3,c.WIDE)]
    elif phase=="policy":
        with (root/"dev/shortlist.csv").open() as f:
            pick=list(csv.DictReader(f))
        k=pick[1]["port"]
        base=k,c.PREFER
        pairs=[(base,other) for other in groups if other!=base]
    else:
        pairs=[(a,b) for i,a in enumerate(groups) for b in list(groups)[i+1:]]
    def key(r):
        return tuple(r[x] for x in ("task","trial","inputs","reuse","n","eos","digest"))
    for a,b in pairs:
        baseline, variant = groups[a],groups[b]
        assert list(map(key,baseline)) == list(map(key,variant))
        if a[1] == b[1]:
            for v,w in zip(baseline,variant,strict=True):
                assert all(v[metric]==w[metric] for metric in ("hits","proposed","w1","w2","w3","w4"))
        def rate(rows):
            return sum(int(r["n"])-1 for r in rows)/sum(float(r["decode"]) for r in rows)
        def speedup(accept):
            return rate(list(filter(accept,variant)))/rate(list(filter(accept,baseline)))
        ratios = [speedup(lambda r:r["trial"]==i) for i in ("1","2")]
        both = speedup(lambda r:True)
        leave = [speedup(lambda r:r["task"]!=q) for q in {r["task"] for r in baseline}]
        yield dict(base_port=a[0],base_draft=a[1],port=b[0],draft=b[1],
                   base=round(rate(baseline),6),pps=round(rate(variant),6),
                   first=round(ratios[0],6),second=round(ratios[1],6),both=round(both,6),
                   leave_min=round(min(leave),6),leave_max=round(max(leave),6),
                   both_faster=int(min(ratios)>1),three_percent=int(min(ratios)>1 and both>=1.03))


if __name__ == "__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("phase",choices=("dev","policy","reserve","history"))
    parser.add_argument("--root",type=Path,default=HERE/"board")
    args=parser.parse_args()
    if not __debug__:
        raise ValueError("enable assertions")
    print(m.csv_text(series(args.root,args.phase)),end="")
