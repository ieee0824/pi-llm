"""Compare one-shot recursive inference with direction and composition controls."""
from recurrent_wm import mx,RecurrentWM
from multi_data import test,work
from pathlib import Path
import time,csv,json
from mlx.utils import tree_flatten
dest=Path('ja/recurrent')
(work.parent/'recurrent').mkdir(exist_ok=True)
grid=[(n,k) for n in range(3,7) for k in (0,1,2,4,8,16)]+[(6,k) for k in (64,256,1000)]
def evaluate(m,n,k):
    rows=test(n,k)
    # Gold labels are not part of the model input.
    x=mx.array([r[:-1] for r in rows])
    preds=[]
    conf=[]
    size=max(1,min(384,3000//(n+k)))
    if k<=16:
        for i in range(0,len(rows),size):
            p=m(x[i:i+size])
            preds.extend(mx.argmax(p,axis=-1).tolist())
            conf.extend(mx.max(p,axis=-1).tolist())
    else:
        # Same text for all six questions. Evaluate one common state per world.
        for i in range(0,len(rows),size*n):
            group=x[i:i+size*n].reshape(-1,n,x.shape[1])
            p=m(group[:,0,:],group[:,:,-1]).reshape(-1,24)
            preds.extend(mx.argmax(p,axis=-1).tolist())
            conf.extend(mx.max(p,axis=-1).tolist())
        # Also call the single-prompt interface with all six different suffixes.
        for j in range(n):
            assert mx.argmax(m(x[j:j+1]),axis=-1).item()==preds[j]
    ok=[r[-1]==y for r,y in zip(rows,preds,strict=True)]
    return [len(rows),sum(ok),sum(all(ok[i:i+n]) for i in range(0,len(rows),n)),min(conf)],preds
def controls(m,n,k):
    rows=test(n,k)
    scores=[0]*5
    for i in range(0,len(rows),96):
        x=mx.array(rows[i:i+96])
        y=x[:,-1]
        x=x[:,:-1]
        z=m.matrices(x)
        ps=[m.compose(x,z,order=0.),m.compose(x,z,order=.5),m.compose(x,z,order=1.),
            m.compose(x,z,reset=True),m.compose(x,z,scale=1.)]
        hits=mx.sum(mx.argmax(mx.stack(ps),axis=-1)==y,axis=1).tolist()
        scores=[a+b for a,b in zip(scores,hits)]
    return scores
with (dest/'results.csv').open('w') as f,(dest/'controls.csv').open('w') as g:
    w=csv.writer(f,lineterminator='\n')
    c=csv.writer(g,lineterminator='\n')
    w.writerow('seed people swaps questions correct perfect240 min_max_probability'.split())
    c.writerow('seed people swaps questions forward symmetric reverse no_composition unit_scale'.split())
    for seed in [41,42,43]:
        m=RecurrentWM()
        m.load_weights(str(dest/f'wm_{seed}.safetensors'))
        assert sum(p.size for _,p in tree_flatten(m.parameters()))==4484
        t=time.monotonic()
        dump={}
        for n,k in grid:
            stats,pred=evaluate(m,n,k)
            dump[f'{n}_{k}']=pred
            w.writerow([seed,n,k,*stats]);f.flush()
            if (n,k) in [(3,2),(6,16),(4,4)]:
                ab=controls(m,n,k)
                c.writerow([seed,n,k,stats[0],*ab]);g.flush()
                print('controls',ab,flush=True)
            if k>=16 or (n,k)==(3,2):
                print(seed,n,k,stats,round(time.monotonic()-t,1),flush=True)
        (work.parent/'recurrent'/f'result_{seed}.json').write_text(json.dumps(dump))
