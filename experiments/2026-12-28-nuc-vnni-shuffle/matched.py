"""Exploratory width attribution on the same speculative verification events."""
from collections import Counter,defaultdict
import csv
from pathlib import Path
from statistics import median
import sys

HERE=Path(__file__).resolve().parent
STEPS=HERE.parent/"2026-12-28-nuc-3b-multistep"
sys.path.insert(0,str(STEPS))
import calibrate as c

T,S=c.TRIPLE,c.SWAP
PRIMARY=(c.PREFER,c.D2,c.D3)
MODES=(*PRIMARY,c.WIDE,c.m.ONE)
BYTES=1928560640
GROUPS=BYTES//320
assert GROUPS*512==3085697024


def records(path):
    with path.open() as stream:
        return list(csv.DictReader(stream))


def limits():
    """Bandwidth is a two-channel hypothetical, not a measurement."""
    bandwidth=3.2*2*8
    for r in records(HERE/"floors.csv"):
        cycles=float(r["core_cycles_per_16_floor"])
        for ghz in (3,4.1):
            ms=GROUPS*cycles/(2*1e6*ghz)
            yield dict(loop=r["loop"],width=r["width"],core_ghz=ghz,physical_cores=2,
                       minimum_core_cycles=cycles,compute_ms=round(ms,5),
                       ddr_theoretical_gbps=bandwidth,weight_ms=round(BYTES/(bandwidth*1e6),5),
                       equal_gbps=round(BYTES/(ms*1e6),5))


def gather(folder):
    rows=records(folder/"answers.csv")
    meta={}
    def session(r):
        return (r["port"],r["draft"],int(r["trial"]),int(r["task"]))
    for r in rows:
        if r["port"] in (T,S) and r["draft"] in MODES:
            key=session(r)
            assert key not in meta
            meta[key]=r
    assert len(meta)==2*len(MODES)*2*4
    by_task=defaultdict(list)
    for r in records(folder/"bursts.csv"):
        if session(r) in meta:
            by_task[session(r)].append(r)
    assert meta.keys()==by_task.keys()
    paired=defaultdict(dict)
    for (port,draft,trial,q),chunk in by_task.items():
        ans=meta[port,draft,trial,q]
        count=Counter()
        elapsed=end=0
        for row in chunk:
            start,stop,w,hits,extra,ns=(int(row[k]) for k in
                ("start","end","width","hits","extra_heads","elapsed_ns"))
            assert start==end and stop==start+1+hits and 0<=hits<w<=4 and ns>0
            end=stop
            count[w]+=1
            elapsed+=ns
            slot=draft,trial,q,start,stop,w,extra
            assert port not in paired[slot]
            paired[slot][port]=ns
        assert end==int(ans["n"])-1
        assert all(count[w]==int(ans[f"w{w}"]) for w in range(1,5))
        drift=elapsed/1e6-float(ans["decode"])*1e3
        assert abs(drift-float(ans["drift_ms"]))<.0000011
    for (draft,trial,q,start,stop,w,extra),times in paired.items():
        assert set(times)=={T,S},(draft,trial,q,start,w)
        yield draft,trial,q,w,times[T],times[S]


def compare(name,width,events):
    def ratio(group):
        base=sum(row[4] for row in group)
        test=sum(row[5] for row in group)
        return round(base/test,7) if test else None
    nt=sum(r[4] for r in events)
    ns=sum(r[5] for r in events)
    loo=[ratio([r for r in events if r[2]!=q]) for q in sorted(set(r[2] for r in events))]
    trials=[ratio([r for r in events if r[1]==j]) for j in (1,2)]
    ms=len(events)*1e6
    return dict(sample=name,width=width,pairs=len(events),
                T_mean_ms=round(nt/ms,6),S_mean_ms=round(ns/ms,6),
                T_logical_gbps=round(BYTES*len(events)/nt,5),
                S_logical_gbps=round(BYTES*len(events)/ns,5),
                saved_ms=round((nt-ns)/1e6,6),ratio=ratio(events),trial1=trials[0],trial2=trials[1],
                median_ratio=round(median(r[4]/r[5] for r in events),7),
                loo_min=min(loo) if None not in loo and len(loo)==4 else None,
                loo_max=max(loo) if None not in loo and len(loo)==4 else None)


def breakdown(events):
    for name,modes in [("main",PRIMARY),("all",MODES),*((m,(m,)) for m in MODES)]:
        group=[r for r in events if r[0] in modes]
        assert group
        yield compare(name,"all",group)
        for w in range(1,5):
            selected=[r for r in group if r[3]==w]
            if selected:
                yield compare(name,w,selected)


if __name__=="__main__":
    if not __debug__:
        raise SystemExit("enable assertions")
    if sys.argv[1:]==["--limits"]:
        rows=limits()
    else:
        path=Path(sys.argv[1]) if len(sys.argv)>1 else STEPS/"board/dev"
        rows=breakdown(list(gather(path)))
    print(c.m.csv_text(rows),end="")
