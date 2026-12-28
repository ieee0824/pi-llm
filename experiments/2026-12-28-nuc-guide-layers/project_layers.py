"""Replay development questions using a single causal proposal per eligible position."""
import sys
from layer_fit import HERE, BASE, SEEDS, MODES

sys.path.insert(0,str(BASE))
import project as p

CONFIGS = tuple((seed,mode) for seed in SEEDS for mode in MODES)
T1,T2 = p.costs_from(BASE/"widths/fits.csv")[:2]
CAPTURE = dict(F=0,E=.05,M=.05,D=.05,Z=.15,C=.15)


def load_rows(seqs, path):
    original = p.read_heads(seqs)
    lines = iter(path.read_text().splitlines())
    assert next(lines) == "LAYERS BEGIN"
    rows = {}
    for q, seq in seqs.items():
        for j,c in enumerate(seq):
            line = next(lines)
            if c.token >= 151643:
                assert line == f"STOP {q} {j}" and j == len(seq)-1
                continue
            tag,a,b,*values = line.split()
            assert tag == "ROW" and (int(a),int(b)) == (q,j) and len(values) == 24
            heads = [p.result(values[i:i+2]) for i in range(0,24,2)]
            assert heads[0] == original[q,j][0]
            rows[q,j] = dict(zip(CONFIGS,heads,strict=True))
    assert next(lines) == "LAYERS END 717"
    assert not list(lines) and len(rows) == 710
    return rows


def walk(q, seq, heads, cfg, threshold, limit=128):
    i = one = two = hits = calls = 0
    cutoff = p.f32(threshold/100)
    while i < len(seq)-1:
        proposal_id = p.SKIP
        if i+2 < limit:
            calls += 1
            candidate, confidence = heads[q,i][cfg]
            proposal_id = candidate if confidence >= cutoff else seq[i].copy
        i += 1
        if proposal_id == p.SKIP:
            one += 1
        else:
            assert 0 <= proposal_id < 151643
            two += 1
            if proposal_id == seq[i].token:
                hits += 1
                i += 1
    assert i == len(seq)-1 == one+two+hits and hits <= two <= calls <= one+two
    return one,two,hits,calls


def costs(mode, row):
    one,two,_,calls = row
    return one*T1 + two*T2, (one+two)*CAPTURE[mode]+(.4*calls if mode=="C" else 0)


def analyze(seqs, heads):
    rows, per_question = [], []
    assert sum(len(s)-1 for s in seqs.values()) == 707
    assert sum(c.token < 151643 for s in seqs.values() for c in s[1:]) == 700
    for seed,mode in CONFIGS:
        for threshold in p.CUTOFFS:
            cfg = (seed,mode)
            per = {q:walk(q,s,heads,cfg,threshold) for q,s in seqs.items()}
            if cfg == (42,"F"):
                for q,s in seqs.items():
                    assert per[q][:3] == p.simulate(s,"prefer",threshold)
            ctr = {q:walk(q,s,heads,(seed,"F"),threshold) for q,s in seqs.items()}
            orig = {q:walk(q,s,heads,(42,"F"),50) for q,s in seqs.items()}
            fixed = p.combine(orig.values())
            assert fixed[:3] == (149,323,235)
            prev = costs("F",fixed)[0]
            ref = costs("F",p.combine(ctr.values()))[0]
            total = p.combine(per.values())
            base,extra = costs(mode,total)
            net = base+extra
            key = dict(mode=mode,seed=seed,cut=threshold)
            loo, loo_ref = [], []
            for q,(one,two,hits,calls) in per.items():
                ms = sum(costs(mode,per[q]))
                omitted = (prev-costs("F",orig[q])[0])/(net-ms)
                control = (ref-costs("F",ctr[q])[0])/(net-ms)
                loo.append(omitted)
                loo_ref.append(control)
                per_question.append(dict(key,q=q,w1=one,w2=two,hits=hits,calls=calls,
                    estimated_ms=round(ms,6),omit_current=round(omitted,8),omit_control=round(control,8)))
            one,two,hits,calls = total
            rows.append(dict(key,w1=one,w2=two,hits=hits,passes=one+two,calls=calls,
                fee_ms=round(extra,3),estimated_s=round(net/1000,6),pps=round(707000/net,6),
                output_ps=round(700000/net,6),free_pps=round(707000/base,6),
                double_pps=round(707000/(base+2*extra),6),current=round(prev/net,8),
                control=round(ref/net,8),omit_min=round(min(loo),8),omit_max=round(max(loo),8),
                omit_control_min=round(min(loo_ref),8),omit_control_max=round(max(loo_ref),8)))
    assert len(rows)==108 and len(per_question)==1080
    return rows,per_question


def report(rows):
    for mode in MODES:
        both = [r for r in rows if r["mode"]==mode and r["cut"]==50]
        assert len(both)==2
        gain = sum(r["current"]-1 for r in both)*50
        passed = all(min(r["current"],r["control"],r["omit_min"],r["omit_control_min"])>1
                     for r in both) and gain>=3
        against = all(r["control"]<1 for r in both)
        label = "control" if mode=="F" else "advance" if passed else "against" if against else "open"
        print(mode,*(r["pps"] for r in both),f"{gain:+.3f}%",label)
    for field in ("pps","free_pps","double_pps"):
        print("exploratory",field, max(rows,key=lambda r:r[field]))


def main():
    if not __debug__:
        raise RuntimeError("enable assertions")
    if sys.argv[1:] not in ([], ["--check"]):
        raise SystemExit("use --check to verify saved files, no arguments to regenerate")
    seqs = p.load()
    heads = load_rows(seqs,HERE/"layers.log")
    rows,per = analyze(seqs,heads)
    report(rows)
    for name,data in (("results",rows),("questions",per)):
        path = HERE / (name + ".csv")
        payload = p.m.csv_text(data).encode()
        if sys.argv[1:]:
            assert path.read_bytes() == payload, path
        else:
            path.write_bytes(payload)


if __name__=="__main__":
    main()
