"""Validate an entire paired run and tabulate per-position hardware measurements."""
import argparse
import csv
import json
import sys
from pathlib import Path
from statistics import median

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from body_run import replay, PORTS, LABELS, summary, schedule, require

BYTES=[rows*1280 for rows in (36*2560,36*2048,36*22016,36*11008,151936)]


def gather(src,stage,arms):
    runs=replay(src,stage,arms,report=False)
    passes=len(schedule(stage,arms))
    rows=[]
    timing=[]
    for arm in arms:
        groups=[runs[i,arm] for i in range(1,passes+1)]
        for trial,block in enumerate([sum(groups,[]),*groups]):
            s=summary(block)
            ticks=s.pop("times")
            hist=s.pop("widths")
            row=dict(trial=trial,port=PORTS[arm],**s)
            row.update({f"w{i}":v for i,v in enumerate(hist,1)})
            row.update(short2=sum(ticks[5:8])+ticks[9],down=sum(ticks[3::5]),both=sum(ticks[:10]))
            rows.append(row)
            for w,n in enumerate(hist,1):
                if not n:
                    continue
                for name,weight,time in zip(LABELS,BYTES,ticks[(w-1)*5:w*5],strict=True):
                    timing.append(dict(trial=trial,port=PORTS[arm],width=w,projection=name,
                                       n=n,seconds=time,ms=time/n*1000,
                                       bytes_per_step=weight,logical_GBps=n*weight/time*1e-9))
    return rows,timing


def describe(rows,reference):
    get=lambda arm:[r for r in rows if r["port"]==PORTS[arm]]
    a=get(reference)
    for row in rows:
        if row["trial"]==0:
            print("{port:<9} {out} displayed / {wall:.5f} s = {tps:.5f} tok/s | device {board_tps:.5f} "
                  "| full {full:.5f} | TTFT {ttft:.4f}s | two {two:.5f}s | non-MM {remainder:.4f}s".format(**row))
    for other in (m for m in PORTS if m!=reference and get(m)):
        b=get(other)
        for key in ("tps","two","total","short2","down","both"):
            def gain(x,y):
                return ((y[key]/x[key]-1) if key=="tps" else (1-y[key]/x[key]))*100
            diffs=[gain(x,y) for x,y in zip(a[1:],b[1:],strict=True)]
            print(f"{other}/{reference} {key:7s} pooled {gain(a[0],b[0]):+7.3f}% "
                  f"median {median(diffs):+7.3f}% wins {sum(v>0 for v in diffs)}/{len(diffs)}",
                  *(f"{v:+.3f}" for v in diffs))


def table(dst,records):
    with dst.open("w") as f:
        out=csv.DictWriter(f,fieldnames=records[0].keys(),lineterminator="\n")
        out.writeheader()
        for r in records:
            out.writerow({k:(f"{v:.9f}" if isinstance(v,float) else v) for k,v in r.items()})


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage")
    p.add_argument("modes")
    p.add_argument("path",type=Path)
    p.add_argument("--csv",type=Path)
    a=p.parse_args()
    data,times=gather(a.path,a.stage,a.modes)
    describe(data,a.modes[0])
    if a.csv:
        a.csv.mkdir(parents=True,exist_ok=True)
        table(a.csv/"passes.csv",data)
        table(a.csv/"projections.csv",times)
