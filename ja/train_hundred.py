"""Continue 10M with a new vocabulary and then widen every block."""
import json, math, time
from pathlib import Path
from ten_model import Ten
from train import B, STEPS, mx, nn, optim, dataset, out, chars, stage
from mlx.utils import tree_flatten
assert stage in ('base','wide')
wide=stage=='wide'
model=Ten()
if not wide:
    w=mx.load('build/ten/model.safetensors')
    old=json.loads(Path('ja/ten/tokens.json').read_text())
    ix={s:i for i,s in enumerate(old,3)}
    indices=[0,1,2]+[ix.get(s,0) for s in chars]
    emb=w['embed.weight'][mx.array(indices)]
    mask=mx.array([True]*3+[s in ix for s in chars])
    w['embed.weight']=mx.where(mask[:,None],emb,model.embed.weight)
    print('copied',sum(mask.tolist()),'embeddings')
    model.load_weights(list(w.items()))
else:
    from widen import widen
    model.load_weights(list(widen(mx.load(str(out/'base.safetensors'))).items()))
mx.eval(model.parameters())
print('parameters',sum(w.size for _,w in tree_flatten(model.parameters())),mx.default_device())
opt=optim.AdamW(learning_rate=.0003,weight_decay=.01)
def loss_fn(m,b):
    # Two parallel refinements during adaptation, strict recurrence for export.
    return m.cyclic(b)
grad=nn.value_and_grad(model,loss_fn)
def validate():
    n=64
    return sum(loss_fn(model,dataset[i:i+B]).item() for i in range(0,n,B))/(n//B)
t0=time.monotonic()
initial=validate()
print('initial',initial)
best=float('inf')
for step in range(1,STEPS+1):
    i=256+(step-1)*B
    batch=dataset[i:i+B]
    opt.learning_rate=(.000008 if wide else .00048)*min(step/(10 if wide else 60),1)*(.6+.4*math.cos(math.pi*step/STEPS))
    loss,grads=grad(model,batch)
    grads,_=optim.clip_grad_norm(grads,1.)
    opt.update(model,grads)
    mx.eval(model.parameters(),opt.state,loss)
    if step in (1,5,10) or step%20==0:
        print(step,round(loss.item(),4),round(time.monotonic()-t0,2),flush=True)
    if step%(32 if wide else 200)==0 or step==STEPS:
        val=validate()
        print('held out',step,val,flush=True)
        if not math.isfinite(val): raise ValueError("non-finite loss")
        if not wide or val<best:
            best=val
            model.save_weights(str(out/'next.safetensors'))
            (out/'next.safetensors').replace(out/('model.safetensors' if wide else 'base.safetensors'))
            (out/(stage+'.json')).write_text(json.dumps(dict(steps=step,initial=initial,validation=val,examples=B*step)))
