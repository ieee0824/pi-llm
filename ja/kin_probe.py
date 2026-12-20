"""Local exhaustive probe and counterfactual triples sharing the same question."""
from kin_model import KinWM,mx
from kin_cases import *
from mlx.utils import tree_flatten
import csv

def perturb(scene,q):
    owner,par,room=target(scene,q,(O,P,L))[1:]
    variants=[scene]
    for a,t,candidates in ((q,O,people),(owner,P,people),(par,L,places)):
        j=max(i for i,(s,b,r) in enumerate(scene) if (s,r)==(a,t))
        for b in candidates:
            if a==b:continue
            alt=scene[:]
            alt[j]=(a,b,t)
            try:new=target(alt,q,(O,P,L))[-1]
            except KeyError:continue
            # The owner of this item is the youngest member of the chain.
            # Its parent can be replaced by any other older member.
            if new!=room:
                variants.append(alt)
                break
    return variants
cases=[]
for scene,q,chain in generate((O,P,L),300):
    variants=perturb(scene,q)
    if len(variants)==4:
        cases.append((variants,q))
    if len(cases)==100:break
assert len(cases)==100
view=[dict(variants=v,q=q,answers=[target(f,q,(O,P,L)) for f in v],pred=[]) for v,q in cases]
with (out/'probes.csv').open('w') as f:
    w=csv.writer(f,lineterminator='\n')
    w.writerow('seed local2700 original100 owner100 parent100 location100 all_four100'.split())
    for seed in [41,42,43]:
        m=KinWM()
        m.load_weights(str(out/f'wm_{seed}.safetensors'))
        fs=list(facts())
        got=mx.argmax(m.encode(mx.array([fs])),axis=-1).reshape(-1).tolist()
        gold=[b if a==q and t==u else q for a,b,t in fs for u in rels for q in range(12)]
        assert len(gold)==2700
        total=sum(v==g for v,g in zip(got,gold,strict=True))
        ok=[]
        for i in range(0,len(cases),5):
            block=[(v,q) for vs,q in cases[i:i+5] for v in vs]
            x=mx.array([v for v,q in block])
            y=mx.argmax(m(x,mx.array([[L,P,O,q] for v,q in block])),axis=-1).tolist()
            for j in range(5):view[i+j]["pred"].append(y[j*4:j*4+4])
            ok+=[ans==target(v,q,(O,P,L))[-1] for ans,(v,q) in zip(y,block,strict=True)]
        record=[seed,total,*[sum(ok[j::4]) for j in range(4)],sum(all(ok[i:i+4]) for i in range(0,len(ok),4))]
        print(record,flush=True)
        w.writerow(record)

(out/'interventions.json').write_text(json.dumps(view,separators=(',',':')))
