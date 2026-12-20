"""Recompute step-model scores with standard Python, without MLX or the trainer."""
import csv,json
from itertools import product
from multi_data import out,test,trace_labels,local_rows,known
assert all(known(r) for r in local_rows())
for r in test(3,2):trace_labels(r)
for mode in ('step','rotate'):
    with (out/f'{mode}.csv').open() as f:rows=list(csv.DictReader(f))
    assert len(rows)==144
    for tag,s in product(('tf','wm'),(41,42,43)):
        table=json.loads((out/f'{mode}_{tag}_{s}.json').read_text())
        lut={(a,b,q):y for a,b,q,y in table}
        assert len(lut)==2448
        for row in rows:
            if row['model']!=tag or int(row['seed'])!=s:continue
            n,k=int(row['n']),int(row['swaps'])
            answers=[]
            for r in test(n,k):
                initial=list(zip(r[:2*n:2],r[1:2*n:2]))
                events=list(zip(r[2*n:-3:2],r[2*n+1:-3:2]))
                assert len(events)==k and len(initial)==n
                actual=q=r[-2]
                for a,b in events[::-1]:
                    actual={a:b,b:a}.get(actual,actual)
                    q=lut.get((a,b,q),-1)
                    if q>=12:q=-1
                assert dict(initial)[actual]==r[-1]
                for a,c in initial:
                    if q not in range(12):break
                    q=lut[a,c,q]
                answers.append(q==r[-1])
            assert len(answers)==n*240 and sum(answers)==int(row['correct'])
            assert sum(all(answers[j:j+n]) for j in range(0,len(answers),n))==int(row['perfect240'])
    print(mode,'checked',len(rows),'rows')
