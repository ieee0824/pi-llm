"""Dev-only forecasts. Replay each causal offer before using arrival intervals."""
import csv
from functools import lru_cache
from statistics import mean, median

import arrivals
import project as p
from widths import HERE, m, PORT

PREFER = "1:50:prefer"
D2 = "2:50:dep-90-70"
D3 = "3:50:dep-90-80-80"
IND3 = "3:50:ind-90-60-70"
WIDE = "3:50:dep-50-40-40"
TRIPLE = "zword3"
SWAP = "zswap"
PORTS = (TRIPLE,SWAP)
DEV = [(PORT,PREFER),(PORT,"2:80"),(TRIPLE,"2:80"),(PORT,D2),
       *((k,d) for d in (D2,PREFER,D3,WIDE,m.ONE) for k in PORTS)]
FEE = .5
LIMIT = 128


@lru_cache(maxsize=1)
def load():
    seqs = p.load()
    return seqs, p.read_heads(seqs)


@lru_cache(maxsize=10)
def offers(first):
    seqs,heads = load()
    return p.prepare(f"1:{first}:prefer",seqs,heads,None,methods=("dep","ind"))


def config(d):
    n,threshold,mode = d.split(":")
    if mode=="prefer":
        assert n=="1"
        return int(threshold), p.Config("base",0,0,0)
    kind,*values = mode.split("-")
    assert kind in ("dep","ind") and len(values)==int(n) in (2,3)
    return int(threshold),p.Config(kind,*map(int, values+["0"]*(3-int(n))))


def name(first, cfg):
    if cfg.mode=="base":
        return f"1:{first}:prefer"
    mode = f"{cfg.mode}-{cfg.first}-{cfg.second}"
    return f"3:{first}:{mode}-{cfg.third}" if cfg.third else f"2:{first}:{mode}"


def predict(q,d,prompt):
    seq=load()[0][q]
    if d in (m.ONE, "2:80"):
        depth=0 if d==m.ONE else 2
        return [(a,b,w,0) for a,b,w in arrivals.bursts(prompt,seq,depth,LIMIT)]
    first,cfg = config(d)
    trace=[]
    p.walk(q,[c.token for c in seq],offers(first)["ind" if cfg.mode=="ind" else "dep"],
           cfg,LIMIT,trace=trace)
    return trace


def events(qs, answers, path=None):
    stamps = [list(map(int,r.split())) for r in path.read_text().splitlines()] if path else [None]*len(qs)
    for (q,_,ids),row,ts in zip(qs,answers,stamps,strict=True):
        assert row["task"]==q and row["n"]==len(load()[0][q])
        trace=predict(q,row["draft"],ids)
        counts=[0]*4
        assert sum(b-a-1 for a,b,w,c in trace)==row["hits"]
        if ts is not None:
            assert len(ts)==row["n"] and ts[0]==0 and all(x<y for x,y in zip(ts,ts[1:]))
            row["drift_ms"]=round(ts[-1]/1e6-row["decode"]*1000,6)
        for a,b,w,c in trace:
            counts[w-1]+=1
            if ts is not None:
                yield dict(trial=row["trial"],port=row["port"],draft=row["draft"],task=q,
                           start=a,end=b,width=w,hits=b-a-1,extra_heads=c,elapsed_ns=ts[b]-ts[a])
        assert counts==[row[f"w{i}"] for i in range(1,5)],(row["port"],row["draft"],q,counts)


def fit(bursts):
    for k in PORTS:
        for width in (1,2,3,4):
            # 'single' omits the first proposal engine entirely. 2:80 uses
            # a different copy-first policy. Keep both as held-out contrasts.
            rows=[r for r in bursts if r["port"]==k and r["width"]==width
                  and r["draft"] in (PREFER,D2,D3,WIDE)]
            assert {r["trial"] for r in rows}=={1,2}
            raw=[r["elapsed_ns"]/1e6 for r in rows]
            adjusted=[x-FEE*r["extra_heads"] for x,r in zip(raw,rows,strict=True)]
            assert mean(adjusted)>0
            yield dict(port=k,width=width,count=len(rows),hits=sum(r["hits"] for r in rows),
                       fee_ms=FEE,mean_ms=round(mean(raw),6),median_ms=round(median(raw),6),
                       min_ms=round(min(raw),6),max_ms=round(max(raw),6),
                       estimated_ms=round(mean(adjusted),6))


def rank(root):
    # Choose the kernel by the three fixed code workloads, before threshold tuning.
    with (root/"dev/summary.csv").open() as f:
        data=list(csv.DictReader(f))
    def elapsed(k):
        base=[r for r in data if r["trial"]=="all" and r["port"]==k and r["draft"] in (PREFER,D2,D3)]
        assert len(base)==3 and sum(int(r["continued"]) for r in base)==3*596
        return sum(float(r["decode_s"]) for r in base)
    k=min(PORTS,key=elapsed)
    with (root/"dev/costs.csv").open() as f:
        costs=[float(r["estimated_ms"]) for r in csv.DictReader(f) if r["port"]==k]
    assert len(costs)==4 and min(costs)>0
    seqs=load()[0]
    tokens={q:[c.token for c in seq] for q,seq in seqs.items()}
    rows=[]
    for first in p.CUTOFFS:
        cand=offers(first)
        for cfg in p.configs():
            if cfg.mode not in ("base","dep","ind"):
                continue
            options=cand["ind" if cfg.mode=="ind" else "dep"]
            counts=p.combine(p.walk(q,ts,options,cfg) for q,ts in tokens.items())
            assert sum(counts[:7])==707
            ms=p.elapsed(counts,costs,FEE)
            d=name(first,cfg)
            assert config(d)==(first,cfg)
            rows.append(dict(port=k,draft=d,depth=int(d[0]),ms=round(ms,6),
                             pps=round(707000/ms,6),w1=counts[0],w2=counts[1],w3=counts[2],
                             w4=counts[3],hits=sum(counts[4:7]),extra_heads=counts[-1]))
    assert len(rows)==8109
    choices=[(PORT,PREFER),(k,m.ONE),(k,PREFER),(k,D2),(k,D3),(k,IND3)]
    for depth in (1,2,3):
        best=min((r for r in rows if r["depth"]==depth),key=lambda r:r["ms"])
        choices.append((k,best["draft"]))
    return rows,list(dict.fromkeys(choices))
