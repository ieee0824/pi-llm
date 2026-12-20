"""Exact minimum held-out accuracy over all permutations of the 12 name vectors."""
import os,itertools,functools,csv
from pathlib import Path
os.environ.update(PI_LLM_RELATION='8',PI_LLM_TRACE='1')
from relation_data import dataset,cell
from identity_data import dest
from train import Model
from ten_model import Ten
from relation_score import score
rows=dataset()['pair']
comb=itertools.combinations
universe=[r for a,b in comb(range(12),2) for u,v in comb(range(12,18),2) for r in cell((a,b,u,v))]
def bound(m):
    guesses=score(m,universe,batch_size=1024)['predictions']
    costs={(g,a,b):0 for g in range(3) for a,b in comb(range(12),2)}
    for r,y in zip(universe,guesses,strict=True):
        a,b=sorted((r[0],r[4]))
        for g in range(3):
            if all((r[i]-12)//2!=g for i in [2,6]):
                costs[g,a,b]+=int(y==r[-1])
    # Each successive two held-out pairs have the same allowed colors.
    # Order within each pair does not matter because both orders are scored.
    @functools.cache
    def worst(left):
        if not left:return 0
        g=(12-len(left))//4
        return min(costs[g,a,b]+worst(tuple(x for x in left if x!=a and x!=b)) for a,b in comb(left,2))
    return sum(costs[i//4,i,i+1] for i in range(0,12,2)),worst(tuple(range(12))),min(costs.values())
with (dest/'extra.csv').open() as f: rs=list(csv.DictReader(f))
with (dest/'bounds.csv').open('w') as f:
    w=csv.writer(f)
    w.writerow('model seed assigned576 worst576 worst_single96'.split())
    for r in rs:
        t,s=r['model'],r['seed']
        m=Model() if t=='tf' else Ten()
        m.load_weights(f'build/identity/extra/{t}_{s}.safetensors')
        got,lo,pair=bound(m)
        assert got==int(r['answer576']) and lo<=got
        w.writerow([t,s,got,lo,pair])
        print(t,s,got,lo,pair,flush=True)
