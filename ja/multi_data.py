"""Balanced questions. Gold labels come from forward simulation only."""
from itertools import combinations,permutations,product
from pathlib import Path
import random,json
from relation_data import names,colors
out=Path('ja/multi')
work=Path('build/multi')
work.mkdir(parents=True,exist_ok=True)
def known(indices):
    people=set(i for i in indices if i<12)
    return len({i//2 for i in people})==len(people)
def local_rows():
    result=[]
    for a,b in permutations(range(12),2):
        if not known([a,b]):continue
        strangers=[x for x in range(12) if x not in (a,b) and known([a,b,x])]
        for x in strangers:
            result.extend([[a,b,18,a,b],[a,b,18,b,a],[a,b,18,x,x]])
    for a,c in product(range(12),range(12,18)):
        for q in range(12):
            if a!=q and known([a,q]):
                result.extend([[a,c,18,a,c],[a,c,18,q,q]]*2)
    assert all(known(r) for r in result)
    return result
def story(rng,n,k,held):
    groups=rng.sample(range(6),n-1 if held else n)
    ps=[2*g+rng.randrange(2) for g in groups]
    if held:ps.append(ps[0]^1)
    rng.shuffle(ps)
    cs=rng.sample(range(12,18),n)
    swaps=[]
    for j in range(k):
        a,b=rng.sample(ps,2)
        swaps.append((a,b))
    owners=dict(zip(ps,cs))
    for a,b in swaps:owners[a],owners[b]=owners[b],owners[a]
    prefix=sum(([a,c] for a,c in zip(ps,cs)),[])+sum(([a,b] for a,b in swaps),[])
    assert known(ps)!=held
    return [prefix+[18,q,owners[q]] for q in ps]
def direct_rows(seed,steps):
    rng=random.Random(8600+seed)
    return [rng.choice(story(rng,3,2,False)) for _ in range(steps*64)]
def test(n,k,worlds=240):
    rng=random.Random(91000+100*n+k)
    rows=[r for _ in range(worlds) for r in story(rng,n,k,True)]
    assert all(not known(r) for r in rows)
    return rows
def render(r,n):
    ps=r[:2*n:2]
    pairs=list(zip(r[2*n:-3:2],r[2*n+1:-3:2]))
    prompt=''.join(f'{names[p]}の箱は{colors[c-12]}。' for p,c in zip(ps,r[1:2*n:2]))
    prompt+=''.join(f'{names[a]}と{names[b]}が交換。' for a,b in pairs)
    return prompt+names[r[-2]]+'の箱は',colors[r[-1]-12]
if __name__=='__main__':
    print(len(local_rows()))
    with (out/'examples.jsonl').open('w') as f:
        for n,k in [(3,2),(4,4),(6,8)]:
            for r in test(n,k)[:n*3]:
                p,y=render(r,n)
                f.write(json.dumps(dict(n=n,k=k,prompt=p,answer=y,ids=r),ensure_ascii=False)+'\n')

def trace_labels(r):
    assert len(r)==13
    q=r[-2]
    labels=[]
    for i in [8,6]:
        a,b=r[i:i+2]
        q=b if q==a else a if q==b else q
        labels.append(q)
    assert dict(zip(r[:6:2],r[1:6:2]))[q]==r[-1]
    return r[:-1]+labels+[r[-1]]
