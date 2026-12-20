from mix4_eval import build,cases
from mix4_base import dest,mx
from kin_data import words
import math,csv,random,sys
rows=cases()[6*144:]
c=mx.array([math.log(1999)/4,0.])
for seed in map(int,sys.argv[1:]):
    m,ids,tables=build(seed,True)
    rng=random.Random(36363)
    # Mix the learned expert weights with uniform weights on the same experts.
    with (dest/f'stress_{seed}.csv').open('w') as f:
        w=csv.writer(f,lineterminator='\n')
        w.writerow('seed condition task method alpha n correct'.split())
        for i in range(0,len(rows),144):
            batch=rows[i:i+144]
            task=rows[i]['task']
            for kind in ('regular','rekey'):
                indices=[];qs=[];gs=[]
                for ex in batch:
                    perm=rng.sample(range(12),12) if kind=='rekey' else list(range(12))
                    indices.append([ids[perm[a],perm[b],t] for a,b,t in ex['facts']])
                    qs.append(ex['question'][:-1]+[perm[ex['question'][-1]]])
                    gs.append(perm[words.index(ex['answer'])])
                ix,q,g=map(mx.array,(indices,qs,gs))
                def count(table):
                    return (mx.argmax(m.read(table[ix],q,c),axis=-1)==g).sum().item()
                for method in 'ABCD':
                    if kind=='rekey' or method in 'AB':
                        w.writerow([seed,kind,task,method,1,144,count(tables[method])])
                    else:
                        uniform=mx.exp(tables['B' if method=='C' else 'D_uniform'])
                        learned=mx.exp(tables[method])
                        for alpha in [0,.25,.375,.5,.625,.75,.875,1]:
                            table=mx.log((1-alpha)*uniform+alpha*learned)
                            w.writerow([seed,kind,task,method,alpha,144,count(table)])
            print(seed,task,flush=True)
