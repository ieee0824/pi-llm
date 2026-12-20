import json, math, random, time
from ten_model import Ten
from train import B, STEPS, mx, nn, optim, dataset, sequences, out

model=Ten()
opt=optim.AdamW(learning_rate=.00065,weight_decay=.01)
grad=nn.value_and_grad(model,lambda m,b:m.cyclic(b))
def validate():
    return sum(model.cyclic(dataset[i:i+B]).item() for i in range(0,256,B))/(256//B)
indices=sorted(range(256,len(sequences)),key=lambda i:len(sequences[i]))
batches=[indices[i:i+B] for i in range(0,len(indices),B)]
random.Random(409).shuffle(batches)
t0=time.monotonic()
initial=validate()
print('initial',initial)
for step,ids in enumerate(batches,1):
    n=8*((len(sequences[ids[-1]])+8)//8)
    batch=dataset[mx.array(ids),:n+1]
    opt.learning_rate=.00065*min(step/50,1)*(.55+.45*math.cos(math.pi*step/STEPS))
    loss,grads=grad(model,batch)
    grads,_=optim.clip_grad_norm(grads,1.)
    opt.update(model,grads)
    mx.eval(model.parameters(),opt.state,loss)
    if step in (1,5,10) or step%25==0:
        print(step,round(loss.item(),4),n,round(time.monotonic()-t0,2),flush=True)
    if step%128==0:
        val=validate()
        print('held out',val,flush=True)
        if not math.isfinite(val): raise ValueError("non-finite loss")
        model.save_weights(str(out/'next.safetensors'))
        (out/'next.safetensors').replace(out/'model.safetensors')
        (out/'metrics.json').write_text(json.dumps(dict(steps=step,initial=initial,validation=val,train=B*step,held_out=256)))
