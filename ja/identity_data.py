"""Make same-name exercises from training names only. No test IDs as pairs."""
from relation_data import dataset,names,lex
from pathlib import Path
import json,random
dest=Path('ja/identity')
dest.mkdir(exist_ok=True)
def exercise(r):
    a,b,q=r[0],r[4],r[10]
    assert a!=b and q in (a,b)
    return [a,19,19,19,b,19,19,19,19,19,q,18,22+int(q==b),19,19]
def codebook(seed):
    # Random assignment independent of the withheld pairs.
    codes=[[float(sign)*(i==j) for i in range(6)]+[.5,0.] for j in range(6) for sign in (-1,1)]
    random.Random(seed+1717).shuffle(codes)
    return codes
if __name__=='__main__':
    data=dataset()
    seen=set()
    with (dest/'identity.jsonl').open('w') as f:
        for k in ('train','pair'):
            for r in data[k]:
                row=exercise(r)
                if tuple(row) in seen:continue
                seen.add(tuple(row))
                a,b,q=[names[row[i]] for i in (0,4,10)]
                f.write(json.dumps(dict(split=k,prompt=f'一人目は{a}。二人目は{b}。{q}は何人目？',answer=row[12]-21,ids=row[:13]),ensure_ascii=False)+'\n')
            assert len(seen)==(240 if k=='train' else 264)

def ico(seed):
    # Twelve vertices, no dependence on labels, pairs, or sorted name order.
    phi=(1+5**.5)/2
    codes=[]
    for i in range(3):
        for a in [-1,1]:
            for b in [-1,1]:
                v=[0.,a,b*phi]
                codes.append([x/(1+phi**2)**.5 for x in v[i:]+v[:i]]+[.5]+[0.]*4)
    random.Random(seed+1717).shuffle(codes)
    return codes
