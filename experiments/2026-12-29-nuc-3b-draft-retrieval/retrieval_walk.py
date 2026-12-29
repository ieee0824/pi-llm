"""Exact causal greedy walk on the two older suites. No model code is run."""
import csv
from collections import Counter, defaultdict
from functools import cache
from math import exp
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from dataset import data, teacher, old, P, CFG

SUITES = ("coding","policy")
FEES = (0., .1, .5)


def continuation(prefix):
    """Return a unique longest previous suffix, capped at 16, no control IDs."""
    best, times, src = 2, 0, 0
    for j in range(3, len(prefix)):
        if prefix[j-3:j] != prefix[-3:]:
            continue
        k = 3
        while k < min(j,16) and prefix[j-k-1] == prefix[-1-k]:
            k += 1
        if k > best:
            best, times, src = k, 1, j
        elif k == best:
            times += 1
    if times != 1:
        return 0, ()
    ids = []
    for t in prefix[src:src+3]:
        if t >= 151643:
            break
        ids.append(t)
    return best, tuple(ids)


def original(row, capacity):
    out, calls = [], 0
    if row is not None and capacity:
        out.append(row.first)
        if capacity>=2 and row.confidence>=P.f32(.8):
            calls += 1
            if row.second[1] >= P.f32(.7):
                out.append(row.second[0])
                if capacity>=3:
                    calls += 1
                    if row.third[1]>=P.f32(.7):
                        out.append(row.third[0])
    return tuple(out), calls


@cache
def setup(name):
    prompts, seqs, base, limit = data(name)
    originals, copies = {}, {}
    for q,seq in seqs.items():
        prefix = list(prompts[q])
        for i,row in enumerate(seq[:-1]):
            prefix.append(row.token)
            cap = min(3, limit-i-2)
            originals[q,i] = (*original(base.get((q,i)),cap), cap)
            copies[q,i] = continuation(prefix)
    return prompts, {q:[x.token for x in seq] for q,seq in seqs.items()}, originals, copies


@cache
def prices():
    sizes = {q:len(p) for q,p in setup("policy")[0].items()}
    return old.cost.baseline(sizes),old.cost.coefficients()


def walk(name, offers=None, cutoff=0, extend=0, hook=None, *, variants=None):
    prompts, truth, originals, copies = setup(name)
    if variants is not None:
        originals = variants
    cuts = {}
    for q, tokens in truth.items():
        i=0
        hist=Counter()
        hist.update(dict.fromkeys(("w1","w2","w3","w4","h1","h2","h3","heads","keys",
                                   "queries","offered","adopted","extra","extended"),0))
        while i+1<len(tokens):
            draft,calls,cap=originals[q,i]
            hist["heads"] += calls
            m=0
            if offers is not None and not draft and cap:
                hist["queries"] += 1
                t, score = offers.get((q,i), (P.SKIP,0))
                if t<151643 and score>=cutoff:
                    draft = (t,)
                    m=1
                    hist["offered"]+=1
            start = len(draft)
            if extend and start and start<cap:
                k, tail = copies[q,i]
                if k>=extend and tail[:start]==draft:
                    draft=tail[:cap]
                    hist["extra"]+=len(draft)-start
            if hook is not None:
                draft = hook(q,i,draft,cap,hist)
            assert len(draft)<=cap and all(0<=x<151643 for x in draft)
            width = len(draft)+1
            hist["w"+str(width)] += 1
            hist["keys"] += old.cost.keys(len(prompts[q]),i,width)
            i+=1
            for j,t in enumerate(draft):
                if t!=tokens[i]:
                    break
                hist["h"+str(j+1)]+=1
                hist["adopted"]+=int(m and not j)
                hist["extended"]+=int(j>=start)
                i+=1
        counts = tuple(hist[k] for k in ("w1","w2","w3","w4","h1","h2","h3","heads"))
        assert sum(counts[:7])==len(tokens)-1==i
        hist["passes"]=sum(counts[:4])
        hist["ms"]=old.cost.weigh(counts,hist["keys"],*prices()).elapsed(1.,.5)
        cuts[q] = hist
    return cuts


def validate(name):
    prompts,seqs,base,limit=data(name)
    results=walk(name)
    for q, seq in seqs.items():
        want=P.walk(q,[x.token for x in seq],base,CFG,limit=limit)
        row=results[q]
        assert want==tuple(row[k] for k in ("w1","w2","w3","w4","h1","h2","h3","heads"))
    if name=="coding":
        a=sum(results.values(),Counter())
        assert [a["w"+str(w)] for w in range(1,5)]==[229,259,11,17]
    return results


def neighbors(src):
    scores=defaultdict(lambda:defaultdict(list))
    for r in csv.DictReader((src/"neighbors.csv").open()):
        name=SUITES[int(r["suite"])]
        q,i,t,k,label=(int(r[x]) for x in ("q","i","token","k","label"))
        assert t==setup(name)[1][q][i] and 0<=label<151936
        rows=scores[(name,r["mode"])][q,i]
        assert k==len(rows)
        rows.append((label,float(r["cosine"])))
    return scores


def voters(scores,k):
    out={}
    for key, hits in scores.items():
        votes=Counter()
        for token,c in hits[:k]:
            votes[token]+=exp((c-hits[0][1])*32)
        winner=max(votes, key=votes.get)
        out[key]=winner,(hits[0][1] if k==1 else votes[winner]/sum(votes.values()))
    return out


def frequent(name):
    model=defaultdict(Counter)
    for seq in teacher():
        for t,y in zip(seq,seq[1:]):
            model[t][y]+=1
    answers={}
    for q,seq in setup(name)[1].items():
        for i,t in enumerate(seq):
            group=model[t]
            if group:
                label=min(group,key=lambda a:(-group[a],a))
                answers[q,i]=label,group[label]/(sum(group.values())+1)
    return answers


def configurations(name,scores):
    for minimum in (0,3,4,5,6):
        yield f"base-{minimum}",walk(name,extend=minimum)
    freq=frequent(name)
    for c in (0,10,20,30,40,50):
        yield f"freq-{c}",walk(name,freq,c/100)
    for mode in ("raw","z","rp","pca"):
        for k in (1,4,8):
            offers=voters(scores[name,mode],k)
            cuts=range(0,101,5) if k==1 else range(0,101,10)
            for c in cuts:
                for minimum in (0,3,5):
                    yield f"{mode}-{k}-{c}-{minimum}",walk(name,offers,c/100,minimum)


def row(label, name, result, base, fee):
    a,b=Counter(),Counter()
    for r in result.values():
        a.update(r)
    for r in base.values():
        b.update(r)
    time=a["ms"]+fee*a["queries"]
    win=sum(r["ms"]+fee*r["queries"]<base[q]["ms"] for q,r in result.items())
    return dict(mode=label,suite=name,fee=fee,**a,
                forecast_ms=round(time,5),saved=round(100*(1-time/b["ms"]),5),wins=win)


def write(file,rows):
    with file.open("w") as f:
        out=csv.DictWriter(f,fieldnames=list(rows[0]),lineterminator="\n")
        out.writeheader()
        for r in rows:
            out.writerow({k:(round(v,6) if isinstance(v,float) else v) for k,v in r.items()})


def main(src):
    scores=neighbors(src)
    allrows=[]
    for suite in SUITES:
        base=validate(suite)
        for label,res in configurations(suite,scores):
            allrows.extend(row(label,suite,res,base,fee) for fee in FEES)
    write(src/"grid.csv",allrows)
    short=[]
    for fee in FEES:
        index={(r["suite"],r["mode"]):r for r in allrows if r["fee"]==fee}
        for suite in SUITES:
            for method in ("base-0","base-","freq","raw-","z-","rp-","pca-"):
                candidates=[v for (s,mode),v in index.items() if s==suite and mode.startswith(method)]
                best=min(candidates,key=lambda r:r["forecast_ms"])
                short.append(best)
                if fee==.1:
                    print(suite,best["mode"],best["passes"],best["adopted"],best["offered"],
                          best["extended"],best["extra"],best["saved"],best["wins"])
    write(HERE/"screen.csv",short)
    code=[r for r in allrows if r["fee"]==.1 and r["suite"]=="coding"]
    other={r["mode"]:r for r in allrows if r["fee"]==.1 and r["suite"]=="policy"}
    for r in sorted(code,key=lambda x:-x["saved"])[:3]:
        print("code selected",r["mode"],r["saved"],other[r["mode"]]["saved"])


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    main(Path(sys.argv[1]))
