"""Verify fixed-work microbenchmarks. TSC ticks need not equal core cycles."""
import csv
from itertools import product
from pathlib import Path
from statistics import median
import sys

FIRST = "stock gpr direct pipe shuffle fold expanded".split()
SECOND = FIRST[:-1]+["split","mix","expanded"]
LATEST = SECOND[:-1]+["split1","expanded"]
SETS = {"hot":(2048,33),"mid":(8192,6),"stream":(131072,128)}
WIDTHS = (1,2,4)


def order(variants):
    for trial in range(5):
        for i,size in enumerate(SETS):
            for j,n in enumerate(WIDTHS):
                for k in range(len(variants)):
                    yield (variants[(trial*3+i+j+k)%len(variants)],n,size)


def load(text, vm, *, cases=None):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    raw = [r.removeprefix("> ") for r in text.splitlines()]
    checks = [l for l in raw if l.startswith("MICROCHECK ")]
    variants = (FIRST if checks==["MICROCHECK 56 19208 63"] else
                SECOND if checks==["MICROCHECK 72 24696 81"] else LATEST)
    assert checks == [f"MICROCHECK {len(variants)*8} {len(variants)*2744} {len(variants)*9}"]
    assert ["NUC "+l for l in checks]==[l for l in raw if l.startswith("NUC MICROCHECK ")]
    if vm:
        assert raw.count("NUC PASS")==2 and raw.count("ERROR micro vector")==2
        assert raw.count("PONG")>=1 and "PASS" in raw
        assert [l for l in raw if l.startswith("ROUND ")]==[f"ROUND {i}" for i in range(1,6)]
    else:
        assert not any(l.startswith(("ERROR","NUC RAM:")) for l in raw)
        assert variants==LATEST and raw.count("DETACHED")==1
    data = {}
    messages = [l for l in raw if l.startswith("MICRO ")]
    decoded = [l for l in raw if l.startswith("NUC micro ")]
    schedule = list(order(variants) if cases is None else cases)
    for key,line,echo in zip(schedule,messages,decoded,strict=True):
        mode,n,size = key
        prefix = f"MICRO {mode} {n} {size} "
        assert line.startswith(prefix), (key,line)
        ticks,count,guards = map(int,line.removeprefix(prefix).split())
        assert ticks>0 and (count,guards)==SETS[size]
        assert echo==f"NUC micro {mode} {n} {size} ticks={ticks} panels={count} restores={guards}"
        data.setdefault(key,[]).append(ticks/count)
    assert set(data)==set(schedule)
    if cases is None:
        assert len(data)==len(variants)*len(SETS)*len(WIDTHS)
    return data, variants


def table(text,vm=True):
    data,variants=load(text,vm)
    yield ("mode","n","size","bytes_per_panel","trials","min_ticks","median_ticks","max_ticks",
           "median_per_position","stock_over_variant","paired_min","paired_max")
    for size,n,mode in product(SETS,WIDTHS,variants):
        values = data[mode,n,size]
        stock = data["stock",n,size]
        assert len(values)==5
        ratios = [a/b for a,b in zip(stock,values,strict=True)]
        yield (mode,n,size,288 if mode=="expanded" else 160,len(values),
               *(round(x,5) for x in [min(values),median(values),max(values),median(values)/n,
                 median(stock)/median(values),min(ratios),max(ratios)]))


if __name__=="__main__":
    csv.writer(sys.stdout,lineterminator="\n").writerows(table(Path(sys.argv[1]).read_text(),
                                                            "--board" not in sys.argv))
