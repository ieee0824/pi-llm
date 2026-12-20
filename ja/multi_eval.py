"""Evaluate generated states, never feeding ground truth after the query."""
import sys,os,json,csv
from itertools import permutations,product
os.environ.update(PI_LLM_RELATION='8',PI_LLM_TRACE='1',PI_LLM_REL_LENGTH='46')
from train import mx,Model
from ten_model import Ten
from context_eval import logits,hidden
from multi_data import test,render,work,out
from identity_data import ico
seeds=(41,42,43)
grid=[(n,k) for n in (3,4,5,6) for k in (0,1,2,4,8,16)]
def predict(m,rows):
    ret=[]
    for i in range(0,len(rows),768):
        ret.extend(mx.argmax(logits(m,hidden(m,mx.array(rows[i:i+768]))),axis=-1).tolist())
    return ret
def transitions(m):
    # Cache the model output, including mistakes, for each possible four-token call.
    keys=[(a,b,q) for a,b in permutations(range(12),2) for q in range(12)]
    keys+=[(a,c,q) for a,c,q in product(range(12),range(12,18),range(12))]
    values=predict(m,[[a,b,18,q] for a,b,q in keys])
    lut=dict(zip(keys,values,strict=True))
    assert len(lut)==2448
    hits=[sum(y==(b if q==a else a if q==b else q) for (a,b,q),y in lut.items() if (b>=12)==color) for color in (False,True)]
    return lut,hits
def rollout(lut,prefix,n):
    state=prefix[-1]
    path=[state]
    for i in reversed(range(2*n,len(prefix)-2,2)):
        state=lut[prefix[i],prefix[i+1],state]
        path.append(state)
        if not 0<=state<12:return -1,path
    for i in range(0,2*n,2):
        state=lut[prefix[i],prefix[i+1],state]
        path.append(state)
        if state>=12:break
    return state,path
def check(r,n):
    q=r[-2]
    moves=0
    unseen=False
    for a,b in reversed(list(zip(r[2*n:-3:2],r[2*n+1:-3:2]))):
        if a//2==b//2:unseen=True
        if q in (a,b):
            q=b if q==a else a
            moves+=1
    colors=dict(zip(r[:2*n:2],r[1:2*n:2]))
    assert colors[q]==r[-1]
    return moves>=2 and q!=r[-2],unseen,colors[r[-2]]==r[-1]
for mode in sys.argv[1:]:
    assert mode in ('direct','step','rotate')
    results=[]
    for tag in ('tf','wm'):
        for seed in seeds:
            m=(Model if tag=='tf' else Ten)()
            base=work/f'{mode}_{tag}_{seed}'
            m.load_weights(str(base)+'.safetensors')
            assert (mx.abs(m.embed.weight[:12]-mx.array(ico(seed))).max().item()<1e-6)
            stats=['','']
            if mode!='direct':
                lut,stats=transitions(m)
                (out/f'{mode}_{tag}_{seed}.json').write_text(json.dumps([list(key)+[y] for key,y in lut.items()],separators=(',',':')))
            records={}
            for n,k in grid:
                rs=test(n,k)
                flags=[check(r,n) for r in rs]
                if mode=='direct':pred=predict(m,[r[:-1] for r in rs])
                else:pred=[rollout(lut,r[:-1],n)[0] for r in rs]
                ok=[y==r[-1] for y,r in zip(pred,rs,strict=True)]
                records[f'{n}_{k}']=pred
                counts=[]
                for j in (0,1):
                    counts.extend([sum(f[j] for f in flags),sum(hit and f[j] for hit,f in zip(ok,flags))])
                results.append([mode,tag,seed,n,k,len(rs),sum(ok),sum(all(ok[i:i+n]) for i in range(0,len(rs),n)),sum(f[2] for f in flags),*counts,*stats])
            base.with_suffix('.json').write_text(json.dumps(records))
            print(base,stats,[(r[3],r[4],round(r[6]/r[5],3)) for r in results[-24:] if r[4]==16 or (r[3],r[4])==(3,2)],flush=True)
    with (out/(mode+'.csv')).open('w') as f:
        w=csv.writer(f,lineterminator='\n')
        w.writerow('mode model seed n swaps questions correct perfect240 ignore_swaps hard_n hard_correct held_swap_n held_swap_correct transition1584 lookup864'.split())
        w.writerows(results)
