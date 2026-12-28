"""Hindsight lower bounds on development time. Not a deployable policy."""
from collections import defaultdict
import argparse
import csv

import project as p
from widths import HERE, m


def offers(seqs, heads, table, all_first):
    # Build the same alternatives regardless of what follows the prompt.
    prompts = {i: ids for i, _, ids in m.question_set("policy")[0]}
    for q, seq in seqs.items():
        prefix = prompts[q].copy()
        for j, current in enumerate(seq[:-1]):
            prefix.append(current.token)
            first = {current.choose("prefer", 50)}
            if all_first:
                first.update((current.copy, current.head, current.blend))
            for token in sorted(first-{p.SKIP}):
                yield q,j,(token,),0.
                _, independent, conditional = heads[q,j]
                for second, third in (independent,conditional[token]):
                    if second[0] != p.SKIP:
                        yield q,j,(token,second[0]),.5
                        if third[0] != p.SKIP:
                            yield q,j,(token,second[0],third[0]),1.
                for lookup in (None,table):
                    second,_ = p.select(prefix+[token],lookup)
                    if second != p.SKIP:
                        yield q,j,(token,second),0.
                        third,_ = p.select(prefix+[token,second],lookup)
                        if third != p.SKIP:
                            yield q,j,(token,second,third),0.


def solve(tokens, opts, max_depth, costs):
    n = len(tokens)
    least = [None]*n
    least[-1] = (0.,0,0,0,0,0.)
    for i in reversed(range(n-1)):
        for draft, fee in [((),0.), *opts.get(i,())]:
            k = len(draft)
            end = i+k+1
            if end >= n or k > max_depth or tuple(tokens[i+1:end]) != draft:
                continue
            tail,*widths,paid = least[end]
            widths[k] += 1
            candidate = (costs[k]+fee+tail, *widths, paid+fee)
            if least[i] is None or candidate < least[i]:
                least[i] = candidate
    return least[0]


def bounds():
    seqs = p.load()
    heads = p.read_heads(seqs)
    table = p.training_index(HERE/"train.ids.json")
    prices = p.costs_from(HERE/"widths/fits.csv")
    for pool in ("prefer50","any"):
        options = defaultdict(lambda: defaultdict(list))
        for q, j, draft, fee in offers(seqs,heads,table,pool=="any"):
            options[q][j].append((draft,fee))
        for depth in (1,2,3):
            results = [solve([x.token for x in seq],options[q],depth,prices)
                       for q,seq in seqs.items()]
            ms,*w,fee = p.combine(results)
            n = sum(i*c for i,c in enumerate(w,1))
            assert n == 707 and abs(sum(a*b for a,b in zip(prices,w,strict=True))+fee-ms)<1e-6
            yield dict(pool=pool,depth=depth,w1=w[0],w2=w[1],w3=w[2],w4=w[3],
                       fees_ms=fee,milliseconds=round(ms,6),upper_pps=round(1000*n/ms,6))


def thresholds():
    with (HERE/"forecasts.csv").open() as f:
        rows = list(csv.DictReader(f))
    seqs = p.load()
    output = sum(len(a)-1-int(a[-1].token in (151643,151645)) for a in seqs.values())
    assert len(rows)==1801 and output==700
    prices = p.costs_from(HERE/"widths/fits.csv")
    base = rows[0]
    for mode in ("base",*p.METHODS):
        for cap in ((1,) if mode=="base" else (2,3)):
            def eligible(r):
                return r["mode"]==mode and (cap==3)==(int(r["third"])>0)
            best = max(filter(eligible,rows), key=lambda r:float(r["estimated_pps"]))
            counts = [int(best[k]) for k in ("w1","w2","w3","w4","extra_heads")]
            ms = p.elapsed(counts,prices,.5)
            target = int(best["continued"])
            assert round(target*1000/ms,6)==float(best["estimated_pps"])
            def cutoff(n):
                if not counts[2]:
                    return ""
                return round(prices[2]+(n*1000/25-ms)/counts[2],6)
            yield dict(mode=mode,limit=cap,**{k:best[k] for k in
                       ("first","second","third","w3","w4","hit1","hit2","hit3","passes",
                        "estimated_pps","direct_mean","fused_guess","leave_min","leave_max")},
                       ratio=round(float(best["estimated_pps"])/float(base["estimated_pps"]),6),
                       t3_ms_25=cutoff(target),t3_ms_25_noeos=cutoff(output))


if __name__ == "__main__":
    if not __debug__:
        raise ValueError("enable assertions")
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--thresholds",action="store_true")
    print(m.csv_text(thresholds() if cli.parse_args().thresholds else bounds()),end="")
