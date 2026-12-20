"""Fold 100M FFN copies, then adapt on literature from the training split."""
import json, math, random, time, sys
from pathlib import Path
from ten_model import Ten
from train import B, D, F, STEPS, mx, optim, nn, dataset, out, stage, rows
from mlx.utils import tree_flatten
from hundred_codec import ids
assert stage=='merged'
src=Path('build/hundred')
focused='--authors' in sys.argv
if focused:
    out=out/'authors'
    out.mkdir(exist_ok=True)

def literature():
    vocab=ids()
    rng=random.Random(45)
    windows=[]
    authors=['宮沢賢治','太宰治','芥川竜之介','夏目漱石','寺田寅彦']
    bins={name:[] for name in authors}
    for b in json.loads(Path('ja/hundred/manifest.json').read_text()):
        if b['split']!='train':continue
        if focused and b['author'] not in bins:continue
        text=(src/'books'/(b['id']+'.txt')).read_text().replace('\n','')
        start=b['start']
        for part in ([text] if focused else [text[:start], text[start+b['used']:]]):
            seq=[]
            i=0
            while i<len(part):
                pair=vocab.get(part[i:i+2]) if i+1<len(part) else None
                seq.append(pair or vocab.get(part[i],3))
                i+=2 if pair else 1
            for j in range(rng.randrange(63) if focused else 0,len(seq)-62,63):
                dst=bins[b['author']] if focused else windows
                dst.append([1]+seq[j:j+63]+[0])
    if focused:
        for name,parts in bins.items():
            rng.shuffle(parts)
            windows.extend(parts[:650])

    rng.shuffle(windows)
    seen={tuple(r[1:64]) for r in rows}
    data=[]
    for r in windows:
        key=tuple(r[1:64])
        if key in seen:continue
        data.append(r)
        seen.add(key)
        if len(data)==B*STEPS:break
    assert len(data)==B*STEPS
    print('training tokens',len(data)*63)
    return mx.array(data)
m=Ten()
w=mx.load(str(src/'model.safetensors'))
for i in range(5):
    for proj in ('up','gate','down'):
        name=f'layers.{i}.{proj}.weight'
        a=w[name]
        if proj=='down':
            w[name]=mx.pad(a,[(0,0),(0,4*F-a.shape[1])]).reshape(D,4,F).sum(axis=1)
        else:w[name]=a[:F]
m.load_weights(list(w.items()))
mx.eval(m.parameters())
del w
assert sum(x.size for _,x in tree_flatten(m.parameters()))==45357780
m.save_weights(str(out/'fold.safetensors'))
data=literature()
opt=optim.AdamW(learning_rate=1e-5,weight_decay=.01)
grad=nn.value_and_grad(m,lambda model,x:model.cyclic(x))
start=time.monotonic()
def validate():
    return sum(m.cyclic(dataset[i:i+B]).item() for i in range(0,64,B))*B/64
initial=validate()
best=float('inf')
print('merged loss',initial)
for step in range(1,STEPS+1):
    opt.learning_rate=1.4e-5*min(step/24,1)*(.55+.45*math.cos(math.pi*step/STEPS))
    loss,g=grad(m,data[(step-1)*B:step*B])
    g,_=optim.clip_grad_norm(g,1.)
    opt.update(m,g)
    mx.eval(m.parameters(),opt.state,loss)
    if step==1 or step%20==0:print(step,loss.item(),round(time.monotonic()-start,2))
    if step%40==0:
        val=validate()
        print('validation',step,val)
        if not math.isfinite(val):raise ValueError('non-finite loss')
        if val<best:
            best=val
            m.save_weights(str(out/'new.safetensors'))
            (out/'new.safetensors').replace(out/'model.safetensors')
            (out/'metrics.json').write_text(json.dumps(dict(steps=step,loss=val,initial=initial)))
