"""Repeat short hot-cache cases with balanced position and predecessor counts."""
import argparse
from collections import Counter, defaultdict
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
from statistics import median, quantiles

import compare
import controls
import micro_pairs
import ports_board as b

ROUNDS = 20
WIDTHS = (1, 2, 4)
AP_MODES = (*b.PORTS, "read")


def orders(modes):
    assert len(modes) == len(set(modes)) == 10
    zigzag = (0, 1, 9, 2, 8, 3, 7, 4, 6, 5)
    rows = [[modes[(i+j) % 10] for j in zigzag] for i in range(10)]
    rows += [row[::-1] for row in rows]
    assert len(rows) == ROUNDS and all(set(row)==set(modes) for row in rows)
    for col in zip(*rows, strict=True):
        assert Counter(col) == Counter({m:2 for m in modes})
    pairs = Counter((x,y) for row in rows for x,y in zip(row,row[1:]))
    assert pairs == Counter({(x,y):2 for x in modes for y in modes if x!=y})
    return rows


def bsp_cases():
    for i, row in enumerate(orders(b.micro.LATEST)):
        for n in WIDTHS[i%3:]+WIDTHS[:i%3]:
            for mode in row:
                yield mode, n, "hot"


def ap_cases():
    return [(mode, "hot", "solo") for row in orders(AP_MODES) for mode in row]


def stats(data):
    for cpu, n, name in sorted(data):
        values = data[cpu,n,name]
        assert len(values) == ROUNDS and min(values)>0
        q1, mid, q3 = quantiles(values, method="inclusive")
        assert mid == median(values)
        base = data[cpu,n,"stock"]
        yield dict(cpu=cpu,n=n,mode=name,rounds=ROUNDS,min=round(min(values),6),
                   q1=round(q1,6),median=round(mid,6),q3=round(q3,6),
                   max=round(max(values),6),iqr=round(q3-q1,6),
                   above_125pct=sum(x>mid*1.25 for x in values),
                   stock_over_variant=round(median(base)/mid,6))


def contrasts(data):
    for cpu,n in (("BSP",1),("BSP",2),("BSP",4),("AP",1)):
        for tag, left, right in micro_pairs.PAIRS:
            if cpu=="AP" and right=="expanded":
                continue
            a, z = data[cpu,n,left], data[cpu,n,right]
            ratios = [x/y for x,y in zip(a,z,strict=True)]
            assert len(ratios)==ROUNDS
            yield dict(cpu=cpu,n=n,contrast=tag,baseline=left,candidate=right,
                       ratio=round(median(a)/median(z),6),paired_min=round(min(ratios),6),
                       paired_median=round(median(ratios),6),paired_max=round(max(ratios),6),
                       faster=sum(v>1 for v in ratios),rounds=ROUNDS)


def collect(root, live):
    folder = root/"repeat"
    if live:
        with redirect_stdout(StringIO()):
            controls.run(root, False)
        folder.mkdir(exist_ok=False)
    initial = b.context((root/"probe.log").read_text(), 3)
    assert initial[2] and initial[3], "a supported BSP context is required"
    cases = list(bsp_cases())
    cmds = ["/vstate", "/microcheck", *(f"/micro {m} {n} {s}" for m,n,s in cases), "/vstate"]
    trace = b.save(folder/"bsp.log", [], cmds, live)
    assert b.context(trace, 2)==initial
    values, variants = b.micro.load(trace, False, cases=cases)
    assert variants == b.micro.LATEST and len(values)==30
    data = {("BSP",n,m): series for (m,n,s),series in values.items()}
    assert all(len(series)==ROUNDS for series in data.values())
    cases = ap_cases()
    cmds = ["/vstate", "/topo", "/clock", *("/contend "+" ".join(row) for row in cases), "/vstate"]
    trace = b.save(folder/"ap.log", [], cmds, live)
    assert b.context(trace, 2)==initial
    topo = next(l.removeprefix("> ") for l in (root/"probe.log").read_text().splitlines()
                if l.removeprefix("> ").startswith("TOPO "))
    assert topo in [l.removeprefix("> ") for l in trace.splitlines()]
    ap = defaultdict(list)
    for (m,s,g), sample in b.contention.parse(trace, False, cases=cases):
        ap["AP",1,m].append(sample[0])
    assert len(ap)==10
    data.update(ap)
    for name, generate in (("summary",stats), ("pairs",contrasts)):
        path = folder/(name+".csv")
        out = StringIO()
        compare.save(generate(data),out)
        if live:
            with path.open("x") as f:
                f.write(out.getvalue())
        assert path.read_text()==out.getvalue()
    print("verified BSP", len(values)*ROUNDS, "AP", len(ap)*ROUNDS,
          "unchanged XCR0", hex(initial[0]))
    for row in contrasts(data):
        if row["contrast"]=="H1" and row["n"]==1:
            print(row)


if __name__=="__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root",type=Path)
    parser.add_argument("--live",action="store_true",help="add the repeat after the counter controls")
    args=parser.parse_args()
    collect(args.root,args.live)
