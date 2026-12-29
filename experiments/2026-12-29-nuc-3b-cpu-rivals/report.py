"""Validate an entire paired run and tabulate per-position hardware measurements."""
import argparse
import csv
import json
import sys
from pathlib import Path
from statistics import median

HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
from rivals import replay, MODES, summary, order
from body_run import LABELS

BYTES=[rows*1280 for rows in (36*2560,36*2048,36*22016,36*11008,151936)]


def gather(src,stage,arms):
    runs=replay(src,stage,arms,report=False)
    passes=len(order(stage,arms))
    rows=[]
    timing=[]
    for arm in arms:
        groups=[runs[i,arm] for i in range(1,passes+1)]
        for trial,block in enumerate([sum(groups,[]),*groups]):
            s=summary(block)
            ticks=s.pop("times")
            hist=s.pop("widths")
            row=dict(trial=trial,arm=arm,**s)
            row.update({f"w{i}":v for i,v in enumerate(hist,1)})
            row.update(short2=sum(ticks[5:8])+ticks[9],down=sum(ticks[3::5]),both=sum(ticks[:10]))
            row.update(proposed=sum(r["proposed"] for r in block),
                       steps=sum(hist), saves=sum(r["saves"] for r in block))
            for key in ("head_guards","guards","converted"):
                row[key]=sum(r[key] for r in block)
            for k,name in enumerate(("guide","inputs","rank","send")):
                row[name+"_calls"]=sum(r["aux_calls"][k] for r in block)
                row[name]=sum(r["aux_time"][k] for r in block)
            if "sending" in block[0]:
                gaps=sorted(v for r in block for v in r["gaps_ms"])
                for name in ("packets","early","sending","waited"):
                    row[name]=sum(r[name] for r in block)
                row.update(gap50_ms=median(gaps),gap95_ms=gaps[(len(gaps)*95-1)//100],
                           gap99_ms=gaps[(len(gaps)*99-1)//100],gap_max_ms=gaps[-1],
                           under_100us=sum(g<.1 for g in gaps),
                           tail_ms=median(r["tail_ms"] for r in block),
                           all_mm=sum(ticks),tokens=sum(r["n"] for r in block),
                           fast_q=sum(r["converted"]-r.get("special",0)-r.get("overflow",0) for r in block),
                           q_special=sum(r.get("special",0) for r in block),
                           q_overflow=sum(r.get("overflow",0) for r in block))
            if "gqa" in block[0]:
                row.update(gqa=sum(r["gqa"] for r in block),
                           gqa_pre=sum(r["gqa_pre"] for r in block),
                           gqa_layers=sum(r["gqa_layers"] for r in block),
                           gqa_id=block[0]["peer"])
            rows.append(row)
            for w,n in enumerate(hist,1):
                if not n:
                    continue
                for name,weight,time in zip(LABELS,BYTES,ticks[(w-1)*5:w*5],strict=True):
                    timing.append(dict(trial=trial,arm=arm,width=w,projection=name,
                                       n=n,seconds=time,ms=time/n*1000,
                                       bytes_per_step=weight,logical_GBps=n*weight/time*1e-9))
    return rows,timing


def describe(rows,reference):
    get=lambda arm:[r for r in rows if r["arm"]==arm]
    a=get(reference)
    for row in rows:
        if row["trial"]==0:
            print("{arm} {out} displayed / {wall:.5f} s = {tps:.5f} tok/s | device {board_tps:.5f} "
                  "| full {full:.5f} | TTFT {ttft:.4f}s | non-MM {remainder:.4f}s | accept {hits}/{proposed} "
                  "| aux {guide:.5f} inputs {inputs:.5f} rank {rank:.5f} send {send:.5f}".format(**row))
            if "sending" in row:
                print("{arm} early {early}/{tokens} | all sends {sending:.5f} ACK poll {waited:.5f}s "
                      "| end {tail_ms:.3f}ms | gap median, p95, p99, max ms {gap50_ms:.3f}, "
                      "{gap95_ms:.3f}, {gap99_ms:.3f}, {gap_max_ms:.3f} | <100us {under_100us} "
                      "| MM {all_mm:.5f}s".format(**row))
            if "gqa" in row:
                print("{arm} GQA APIC {gqa_id} | prefill {gqa_pre:.5f}s | continuation {gqa:.5f}s "
                      "across {gqa_layers} layers".format(**row))
    for other in (m for m in MODES if m!=reference and get(m)):
        b=get(other)
        keys=["tps","total","guide","inputs","rank","send","remainder"]
        if "sending" in a[0]:
            keys+=["sending","all_mm","gap95_ms"]
        if "gqa" in a[0]:
            keys+=["gqa","gqa_pre"]
        for key in keys:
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
