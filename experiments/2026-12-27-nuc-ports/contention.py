"""Validate an APIC-to-core map and concurrent intervals. No VM speed claims."""
from collections import defaultdict
import csv
from itertools import product
from pathlib import Path
from statistics import median
import sys

MODES=("stock","fold","split","read")
GROUPS={"solo":(1,),"same":(1,2),"apart":(1,3),"all":(1,2,3)}
SETS={"hot":16384,"stream":131072}


def order(vm):
    for trial in range(1 if vm else 5):
        for size,idx in product(SETS,range(len(MODES))):
            mode=MODES[(idx+trial)%len(MODES)]
            for group in list(GROUPS)[::1 if trial%2==0 else -1]:
                yield mode,size,group


def topology(line):
    assert line.startswith("TOPO ")
    cpus=[tuple(map(int,w.split(":"))) for w in line.split()[1:]]
    assert len(cpus)==4 and all(len(c)==3 for c in cpus)
    ids,cores,threads=zip(*cpus)
    assert len(set(ids))==4 and min(ids)>=0 and max(ids)<256
    assert cores[0]==cores[3]!=cores[1]==cores[2]
    assert threads[0]!=threads[3] and threads[1]!=threads[2]
    return ids


def parse(text,vm,*,cases=None):
    cases=list(order(vm) if cases is None else cases)
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    raw=[s.removeprefix("> ") for s in text.splitlines()]
    if vm:
        assert raw.count("NUC PASS")==2 and "PASS" in raw
        assert raw.count("ERROR topology")==2 and raw.count("ERROR contend")==1
    else:
        assert not any(s.startswith(("ERROR","NUC RAM:")) for s in raw)
        assert raw.count("DETACHED")==1
    hosts=[s for s in raw if s.startswith("TOPO ")]
    assert len(hosts)==1+len(cases) and len(set(hosts))==1
    ids=topology(hosts[0])
    clocks=[s for s in raw if s.startswith("CLOCK ")]
    assert len(clocks)==1
    ticks=list(map(int,clocks[0].split()[1:]))
    assert len(ticks)==5 and min(ticks)>0
    hz=median(ticks)*50
    print("APIC:core:thread",hosts[0],"20ms TSC",min(ticks),median(ticks),max(ticks),file=sys.stderr)
    lines=[s for s in raw if s.startswith("CONTEND ")]
    assert ["NUC "+s for s in lines]==[s for s in raw if s.startswith("NUC CONTEND ")]
    for (mode,size,group),line in zip(cases,lines,strict=True):
        prefix=f"CONTEND {mode} {size} {group} {SETS[size]} "
        assert line.startswith(prefix),line
        lanes=[tuple(map(int,v.split(":"))) for v in line.removeprefix(prefix).split()]
        assert len(lanes)==len(GROUPS[group]) and all(len(l)==4 for l in lanes)
        assert [l[0] for l in lanes]==[ids[i] for i in GROUPS[group]]
        assert all(0<t<=end-start and 0<start<end for _,t,start,end in lanes)
        first=min(l[2] for l in lanes)
        last=max(l[3] for l in lanes)
        overlap=min(l[3] for l in lanes)-max(l[2] for l in lanes)
        assert overlap>0
        fraction=overlap/min(l[3]-l[2] for l in lanes)
        # End-to-end lane interval includes guards but not MP startup.
        # The other measure counts only the timed body on each AP.
        per=median(l[1] for l in lanes)/SETS[size]
        wall=(last-first)/(SETS[size]*len(lanes))
        yield (mode,size,group), (per,wall,fraction,0 if vm else 160*hz/wall/1e9)


def table(text,vm):
    data=defaultdict(list)
    for key,values in parse(text,vm):
        data[key].append(values)
    yield ("mode","size","group","runs","median_worker_ticks","wall_ticks_per_panel",
           "min_wall","max_wall","min_overlap","weak_overlap_count","speed_vs_solo","logical_GB_per_s")
    for mode,size,group in product(MODES,SETS,GROUPS):
        ds=data[mode,size,group]
        assert len(ds)==(1 if vm else 5)
        per,wall,overlap,bw=zip(*ds)
        base=median(v[1] for v in data[mode,size,"solo"])
        yield (mode,size,group,len(ds),
               *(round(v,5) for v in (median(per),median(wall),min(wall),max(wall),min(overlap))),
               sum(v<0.5 for v in overlap),round(base/median(wall),5),"" if vm else round(median(bw),4))


if __name__=="__main__":
    csv.writer(sys.stdout,lineterminator="\n").writerows(
        table(Path(sys.argv[1]).read_text(),"--board" not in sys.argv))
