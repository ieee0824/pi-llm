"""Two-owner world. Every cell expands to all 16 counterfactuals."""
from itertools import combinations,product
from pathlib import Path
from collections import Counter
import json,random
names='太郎 花子 一郎 美咲 翔 葵 健 さくら 優 蓮 直樹 結衣'.split()
colors=list('赤青白黒緑黄')
lex=names+colors+['の箱は','。','二人は箱を交換した','二人は箱を交換しなかった']
O=Path('build/relations')
O.mkdir(parents=True,exist_ok=True)
def line(r):return ''.join(lex[t] for t in r[:-1])+'【'+lex[r[-1]]+'】'
def split():
    parts={k:[] for k in ('train','dev','pair','color','both')}
    for a,b in combinations(range(12),2):
        # A perfect matching within each group; no training orientation allowed.
        unseen=a//2==b//2
        for u,v in combinations(range(6),2):
            forbidden={a//4,b//4}
            if u//2 in forbidden or v//2 in forbidden:
                if a//4!=b//4 or not (u//2==v//2==a//4):continue
                key='both' if unseen else 'color'
            else:
                key='pair' if unseen else 'train'
            parts[key].append((a,b,u+12,v+12))
    # Reserve whole cells, not individual wordings, for in-domain validation.
    within=[c for c in parts['train'] if c[0]//4==c[1]//4]
    held=set()
    for g in range(3):
        pairs=sorted({c[:2] for c in within if c[0]//4==g})
        allowed=[i for i in range(12,18) if (i-12)//2!=g]
        for j,p in enumerate(pairs):
            held.add((*p,*sorted((allowed[j],allowed[(j+1)%4]))))
    parts['dev']=sorted(held)
    parts['train']=[x for x in parts['train'] if x not in held]
    return parts
def cell(c):
    a,b,u,v=c
    for order,assignment,swap,query in product(range(2),repeat=4):
        i,j=(b,a) if order else (a,b)
        x,y=(v,u) if assignment else (u,v)
        owners={i:x,j:y}
        if swap:owners[i],owners[j]=owners[j],owners[i]
        who=(i,j)[query]
        yield [i,18,x,19,j,18,y,19,20 if swap else 21,19,who,18,owners[who]]
def dataset():
    data={k:[r for c in cells for r in cell(c)] for k,cells in split().items()}
    assert len(set(tuple(r[:-1]) for d in data.values() for r in d))==sum(map(len,data.values()))
    seen={tuple(sorted([r[0],r[4]])) for r in data['train']}
    bindings={(r[i],r[j]) for r in data['train'] for i,j in [(0,2),(4,6),(10,12)]}
    assert len(bindings)==48
    for k,rs in data.items():
        assert len(set(Counter(r[-1] for r in rs).values()))==1
        for r in rs:
            assert (tuple(sorted([r[0],r[4]])) not in seen)==(k in ('pair','both'))
            assert all(((r[i],r[j]) not in bindings)==(k in ('color','both')) for i,j in [(0,2),(4,6),(10,12)])
            assert r[-1]==r[2 if ((r[10]==r[0])==(r[8]==21)) else 6]
    return data
if __name__=='__main__':
    data=dataset()
    for k,rs in data.items():
        print(k,len(rs),line(rs[3]))
        (O/(k+'.jsonl')).write_text(''.join(json.dumps(dict(prompt=''.join(lex[i] for i in r[:-1]),answer=lex[r[-1]],ids=r),ensure_ascii=False)+'\n' for r in rs))
