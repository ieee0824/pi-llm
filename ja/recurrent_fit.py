"""Fit tied controls with final labels only, using existing 4K local weights."""
from recurrent_wm import RecurrentWM,mx
from multi_data import work,direct_rows
from mlx.utils import tree_flatten
from pathlib import Path
import json,math
dest=Path('ja/recurrent')
dest.mkdir(exist_ok=True)
for seed in (41,42,43):
    m=RecurrentWM()
    m.load_weights(str(work/f'rotate_wm_{seed}.safetensors'))
    assert sum(p.size for _,p in tree_flatten(m.parameters()))==4484
    rows=mx.array(direct_rows(seed,128))
    original=m.embed.weight
    def assign(c):
        m.embed.weight=mx.concatenate([original[:23],mx.concatenate([c,original[23,2:]])[None,:]])
    def objective(c,batch,z):
        assign(c)
        y=m.compose(batch[:,:-1],z)
        return -mx.log(y[mx.arange(len(batch)),batch[:,-1]]+1e-20).mean()
    c=mx.zeros((2,))
    first=second=0.
    curve=[]
    grad=mx.value_and_grad(objective)
    for i in range(1,129):
        batch=rows[(i-1)*64:i*64]
        loss,g=grad(c,batch,m.matrices(batch[:,:-1]))
        first=.9*first+.1*g
        second=.999*second+.001*g*g
        c=c-.14*(first/(1-.9**i))/(mx.sqrt(second/(1-.999**i))+1e-8)
        mx.eval(loss,c,first,second)
        if i in (1,8,32,64,128):
            r=[i,loss.item(),mx.sigmoid(4*c[0]).item(),mx.exp(c[1]).item()]
            assert all(map(math.isfinite,r))
            curve.append(r)
            print(seed,*r,flush=True)
    assign(c)
    m.save_weights(str(dest/f'wm_{seed}.safetensors'))
    (dest/f'fit_{seed}.json').write_text(json.dumps(curve))
