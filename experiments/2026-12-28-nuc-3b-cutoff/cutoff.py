"""One-token proposals on development traces, separated from hindsight bounds."""
import argparse
import csv
from pathlib import Path

from host import HERE, WORK, p

BASE=("prefer",50)
RULES=("prefer","copy","blend","head")
GRID=[(rule,cut) for rule in RULES for cut in range(1,101)]
NONE=p.SKIP


def choose(row,rule,threshold):
    copied,first,blend=row
    token,score=blend if rule=="blend" else first
    offer=token if score>=p.f32(threshold/100) else NONE
    if rule=="copy":
        return copied if copied!=NONE else offer
    if rule=="prefer":
        return offer if offer!=NONE else copied
    assert rule in ("head","blend")
    return offer


def read(path):
    seqs=p.load()
    heads=p.read_heads(seqs)
    scores=iter(path.read_text().splitlines())
    assert next(scores)=="CUTOFF BEGIN"
    rows={}
    for q,seq in seqs.items():
        rows[q]=[]
        for i,entry in enumerate(seq):
            line=next(scores)
            if entry.token>=151643:
                assert line==f"STOP {q} {i}" and i==len(seq)-1
                continue
            tag,a,b,cp,*x=line.split()
            assert tag=="AT" and (q,i)==(int(a),int(b)) and len(x)==4
            row=int(cp),p.result(x[:2]),p.result(x[2:])
            assert row[0]==entry.copy and row[1]==heads[q,i][0],(q,i,entry.copy,row,heads[q,i][0])
            for rule in RULES:
                for t in p.m.decisions.CUTOFFS:
                    assert choose(row,rule,t)==entry.choose(rule,t),(q,i,rule,t)
            rows[q].append(row)
    assert next(scores)=="CUTOFF END 717" and not list(scores)
    assert sum(map(len,rows.values()))==710
    return {q:[v.token for v in seq] for q,seq in seqs.items()},rows


def walk(tokens,rows,config,limit=128):
    i=one=two=hits=0
    while i<len(tokens)-1:
        offer=choose(rows[i],*config) if i+2<limit else NONE
        i+=1
        if offer==NONE:
            one+=1
        else:
            two+=1
            if tokens[i]==offer:
                hits+=1
                i+=1
    assert i==len(tokens)-1==one+two+hits
    return one,two,hits


def prices():
    with (p.HERE/"widths/fits.csv").open() as f:
        rows=list(csv.DictReader(f))
    for label in ("all","1","2"):
        pair=[float(r["estimated_ms"]) for r in rows if r["trial"]==label and int(r["width"])<=2]
        assert len(pair)==2 and 0<pair[0]<pair[1]<2*pair[0]
        if label=="all":
            a,b=pair
        yield label,pair
    for f in (0.8,1.2):
        yield "delta"+str(f),(a,a+f*(b-a))


def cost(counts,pair):
    one,two,_=counts
    return one*pair[0]+two*pair[1]


def priority(key):
    rule,cut=key
    return RULES.index(rule),abs(cut-50),cut


def select(cases,qs,pair):
    def time(key):
        return cost(p.combine(cases[key][q] for q in qs),pair)
    return min(cases,key=lambda k:(time(k),*priority(k)))


def oracle(tokens,rows,mode,pair):
    # Only here may the idealized scheduler inspect whether the next token
    # would have been correct. The result is never used for live generation.
    n=len(tokens)
    best=[None]*n
    best[-1]=(0,0,0)
    for i in reversed(range(n-1)):
        one,two,hits=best[i+1]
        best[i]=(one+1,two,hits)
        if i+2>=n:
            continue
        if mode=="fixed50":
            offers={choose(rows[i],*BASE)}
        elif mode=="perfect":
            offers={tokens[i+1]}
        else:
            assert mode in ("head-copy","with-blend")
            offers={rows[i][0],choose(rows[i],"head",1)}
            if mode=="with-blend":
                offers.add(choose(rows[i],"blend",1))
        if tokens[i+1] in offers:
            one,two,hits=best[i+2]
            candidate=(one,two+1,hits+1)
            if cost(candidate,pair)<cost(best[i],pair):
                best[i]=candidate
    assert sum(best[0])==n-1
    return best[0]


def stats(counts,pair,base):
    assert sum(counts)==707
    t=cost(counts,pair)
    return dict(single=counts[0],double=counts[1],hits=counts[2],
                estimated_s=round(t/1000,8),estimated_pps=round(707000/t,6),
                output_ps=round(700000/t,6),speed_ratio=round(cost(base,pair)/t,8),
                saved_fraction=round(1-t/cost(base,pair),8))


def tables(tokens,rows):
    cases={key:{q:walk(seq,rows[q],key) for q,seq in tokens.items()} for key in GRID}
    qs=list(tokens)
    total={k:p.combine(v.values()) for k,v in cases.items()}
    assert total[BASE]==(149,323,235)
    for q,seq in p.load().items():
        for rule in RULES:
            for t in p.m.decisions.CUTOFFS:
                assert p.simulate(seq,rule,t)==cases[rule,t][q]
    grid,tests,folds,limits=[],[],[],[]
    for label,pair in prices():
        for k in GRID:
            if label=="all":
                grid.append(dict(rule=k[0],cutoff=k[1],**stats(total[k],pair,total[BASE])))
        best=select(cases,qs,pair)
        out=[]
        wins=0
        for q in qs:
            pick=select(cases,[i for i in qs if i!=q],pair)
            counts=cases[pick][q]
            out.append(counts)
            before,after=cost(cases[BASE][q],pair),cost(counts,pair)
            wins+=int(after<before)
            folds.append(dict(price=label,question=q,rule=pick[0],cutoff=pick[1],single=counts[0],
                              double=counts[1],hits=counts[2],baseline_ms=round(before,6),
                              selected_ms=round(after,6),ratio=round(before/after,8)))
        for test,k,counts in [("base",BASE,total[BASE]),("selected",best,total[best]),
                              ("leave-one-out",("mixed",""),p.combine(out))]:
            tests.append(dict(price=label,one_ms=round(pair[0],7),two_ms=round(pair[1],7),
                              selection=test,rule=k[0],cutoff=k[1],fold_wins=wins if test=="leave-one-out" else "",
                              **stats(counts,pair,total[BASE])))
        for mode in ("fixed50","head-copy","with-blend","perfect"):
            ceiling=p.combine(oracle(tokens[q],rows[q],mode,pair) for q in qs)
            limits.append(dict(price=label,policy=mode,**stats(ceiling,pair,total[BASE])))
    return dict(grid=grid,summary=tests,folds=folds,bounds=limits)


if __name__=="__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--build",action="store_true",help="read and write under build only")
    args=parser.parse_args()
    folder=WORK if args.build else HERE
    data=tables(*read(folder/"scores.log"))
    for name,rows in data.items():
        text=p.m.csv_text(rows)
        path=folder/(name+".csv")
        if args.build:
            path.write_text(text)
        assert text==path.read_text()
        print(name,len(rows))
