"""Sequential SwiGLU comparisons. Without --live, replay existing logs only."""
import argparse
import csv
from math import isfinite
from pathlib import Path
from statistics import median
import sys

from static_probe import HERE, WORK
sys.path.insert(0, str(HERE.parent/"2026-12-28-nuc-attention"))
import attention_board as a
from attention_board import b, compare25, m, s


MODES = ("ref", "sse", "wide")


def micro(cap):
    order = [(i,k) for i in range(1,9) for k in MODES[::1 if i%2 else -1]]
    text = cap.query("micro", [], ["/vstate", *["/glumicro "+k for i,k in order], "/vstate"])
    assert b.context(text,2) == m.BASE_STATE
    direct = [r for r in m.lines(text) if r.startswith("GLUMICRO ")]
    assert [r for r in m.lines(text) if r.startswith("NUC GLUMICRO ")] == ["NUC "+r for r in direct]
    values = {k:[] for k in MODES}
    rows = []
    for (i,k),line in zip(order,direct,strict=True):
        fields = line.split()
        assert fields[:3] == ["GLUMICRO",k,"36"]
        ticks,checked,saves = map(int,fields[3:])
        assert ticks>0 and checked==407296 and saves==(37 if k=="wide" else 0)
        cost=ticks/(36*11008)
        values[k].append(cost)
        rows.append(dict(trial=i,swiglu=k,ticks=ticks,checked=checked,restored=saves,
                         ticks_per_element=round(cost,6)))
    cap.table("micro-raw",rows)
    out=[]
    for k,costs in values.items():
        assert len(costs)==8
        ratios=[x/y for x,y in zip(values["ref"],costs,strict=True)]
        row=dict(swiglu=k)
        for field,seq in [("ticks",costs),("paired",ratios)]:
            row.update({field+"_"+f.__name__:round(f(seq),6) for f in (min,median,max)})
        out.append(row)
        print(k,"ticks/element",row["ticks_median"],"paired",row["paired_median"],flush=True)
    cap.table("micro",out)


def receipts(text,mode,rows):
    lines=m.lines(text)
    assert [x for x in lines if x.startswith("SWIGLU ")] == ["SWIGLU "+mode]
    raw=[x for x in lines if x.startswith("GLUSTATS ")]
    assert [x for x in lines if x.startswith("NUC GLUSTATS ")] == ["NUC "+r for r in raw]
    for row,reply in zip(rows,raw,strict=True):
        tag,name,*fields=reply.split()
        assert (tag,name)==("GLUSTATS",mode)
        n,saves,compared,failed=map(int,fields)
        positions=row["inputs"]-row["reuse"]+row["n"]-1+row["proposed"]-row["hits"]
        assert not failed and n==(36*positions if mode!="ref" else 0)
        assert saves==(n if mode.removeprefix("check-")=="wide" else 0)
        assert compared==(n*11008 if mode.startswith("check-") else 0)
        row.update(swiglu=mode,glu_rows=n,glu_restored=saves,glu_compared=compared)


def verdict(first,second,both):
    if min(first,second)>1 and both>=1.01:
        return "supported"
    if max(first,second)<1:
        return "against"
    return "hold"


def contrasts(groups):
    # Never attribute a change of draft, matrix or attention to the gate.
    for p,d,attn,k in groups:
        if k=="ref":
            continue
        assert k=="wide"
        ref=groups[p,d,attn,"ref"]
        new=groups[p,d,attn,k]
        r=compare25.pairing(ref,new)
        ratios=[compare25.rate(new,i)/compare25.rate(ref,i) for i in (1,2,0)]
        r["verdict"]=verdict(*ratios)
        yield dict(port=p,draft=d,attention=attn,base_swiglu="ref",swiglu=k,**r)


def locked(root):
    with (root/"dev/summary.csv").open() as f:
        rows=[r for r in csv.DictReader(f) if r["trial"]=="all" and (r["port"],r["draft"])==s.CONTROL]
    assert [r["attention"] for r in rows]==list(a.MODES)
    assert all(int(r["continued"])==596 and isfinite(float(r["pps"])) and float(r["pps"])>0 for r in rows)
    return max(rows,key=lambda r:float(r["pps"]))["attention"]


def run(cap,stage,conditions):
    return a.run(cap,stage,conditions,gate_receipts=receipts,gate_pair=contrasts)


def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--until",choices=a.STAGES,required=True)
    parser.add_argument("--root",type=Path)
    parser.add_argument("--live",action="store_true")
    args=parser.parse_args()
    cap=m.Capture(args.root or (WORK if args.live else HERE)/"board",args.live,
                  exe=WORK/"pillm",vnni_ok=s.CHECK)
    cap.setup()
    if args.until=="setup": return
    run(cap,"shadow",[(*s.CONTROL,"ref",k) for k in ("ref","check-sse","check-wide")])
    if args.until=="shadow": return
    micro(cap)
    if args.until=="micro": return
    run(cap,"dev",[(*pd,"ref",k) for pd in (a.SINGLE,s.CONTROL) for k in ("ref","wide")])
    if args.until=="dev": return
    matrix=a.locked((s.WORK if args.live else a.STEPS)/"board")
    attn=locked((a.WORK if args.live else a.HERE)/"board")
    print("locked matrix, draft, attention",matrix,attn,flush=True)
    for stage in ("unseen","history"):
        groups=run(cap,stage,[(*matrix,attn,k) for k in ("ref","wide")])
        print(stage,next(contrasts(groups)),flush=True)
        if args.until==stage: return


if __name__=="__main__":
    main()
