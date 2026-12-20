"""Stress-test the externally sequenced models, using their cached outputs."""
from multi_data import test,out
import json,csv
from itertools import product
n=6
with (out/'long.csv').open('w') as f:
    w=csv.writer(f,lineterminator='\n')
    w.writerow('mode model seed n swaps questions correct perfect240'.split())
    for k in [64,256,1000]:
        rows=test(n,k)
        for mode,tag,s in product(('step','rotate'),('tf','wm'),(41,42,43)):
            table=json.loads((out/f'{mode}_{tag}_{s}.json').read_text())
            lut={(a,b,q):y for a,b,q,y in table}
            hits=[]
            for r in rows:
                q=r[-2]
                for i in range(len(r)-5,2*n-1,-2):
                    q=lut[r[i],r[i+1],q]
                    if q>=12:
                        q=-1
                        break
                for i in range(0,2*n,2):
                    if q not in range(12):break
                    q=lut[r[i],r[i+1],q]
                hits.append(q==r[-1])
            w.writerow([mode,tag,s,n,k,len(rows),sum(hits),sum(all(hits[j:j+n]) for j in range(0,len(rows),n))])
