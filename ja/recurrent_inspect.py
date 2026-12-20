"""Save internal probability matrices for two contrasting runs, and test isolation."""
from recurrent_wm import mx,RecurrentWM
from multi_data import test,work
from relation_data import names,colors
from pathlib import Path
import json
dest=Path('ja/recurrent')
a=test(3,2)[0][:-1]
b=a[:6]+a[8:10]+a[6:8]+a[10:]
x=mx.array([a,b])
for seed in (41,42,43):
    m=RecurrentWM()
    m.load_weights(str(dest/f'wm_{seed}.safetensors'))
    old=RecurrentWM()
    old.load_weights(str(work/f'rotate_wm_{seed}.safetensors'))
    from mlx.utils import tree_flatten
    ref=dict(tree_flatten(old.parameters()))
    changed=sum((w!=ref[key]).sum().item() for key,w in tree_flatten(m.parameters()))
    assert changed==2
    y=m(x)
    assert mx.argmax(y,axis=-1).tolist()==[15,12]
    assert mx.max(mx.abs(m(x[::-1])[::-1]-y)).item()<1e-4
    for i in range(2):
        assert mx.max(mx.abs(m(x[i:i+1])[0]-y[i])).item()<1e-4
    # Independently compare local output projection with the old 4-token network.
    from context_eval import hidden,logits
    from itertools import permutations,product
    tokens=[[u,v,18,q] for u,v in permutations(range(12),2) for q in range(12)]
    tokens+=[[u,v,18,q] for u,v,q in product(range(12),range(12,18),range(12))]
    t=mx.array(tokens)
    exact=mx.argmax(logits(old,hidden(old,t)),axis=-1)
    z=m.matrices(t[::12])
    assert mx.all(mx.argmax(z,axis=-1).reshape(-1)==exact).item()
    print(seed,changed,'changed weights, 2448 outputs match')
    if seed!=41:continue
    # Rebuild the tree from the model’s intermediate output and
    # compare its root to the original call before exporting the visualization.
    z=m.matrices(x)
    p=mx.sigmoid(4*m.control()[0])
    h=mx.concatenate([mx.softmax(z*mx.exp(m.control()[1]),axis=-1),
                      mx.broadcast_to(mx.eye(24)[12:],z.shape)],axis=2)
    levels=[]
    while True:
        levels.append(h.tolist())
        if h.shape[1]==1:break
        new=[p*(h[:,j+1]@h[:,j])+(1-p)*(h[:,j]@h[:,j+1]) for j in range(0,h.shape[1]-1,2)]
        if h.shape[1]%2:new.append(h[:,-1])
        h=mx.stack(new,axis=1)
    assert mx.max(mx.abs(h[:,0,a[-1]]-y)).item()<1e-5
    view=[]
    for j,row in enumerate([a,b]):
        ids=row[:6:2]+row[1:6:2]
        view.append(dict(words=[(names+colors)[i] for i in ids],
            prompt=''.join(names[row[i]]+'の箱は'+colors[row[i+1]-12]+'。' for i in (0,2,4))+''.join(names[row[i]]+'と'+names[row[i+1]]+'が交換。' for i in (6,8))+names[row[-1]]+'の箱は',nodes=[[[[mat[r][c] for c in ids] for r in ids[:3]] for mat in level[j]] for level in levels]))
    (dest/'example.json').write_text(json.dumps(view,ensure_ascii=False))
