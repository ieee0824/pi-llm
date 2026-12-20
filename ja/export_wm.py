"""Export MLX weights in ja/int8.h order and check strict causal predictions."""
import os
os.environ["PI_LLM_WM"] = "1"
from experiment import WM
from train import B,T,L,D,mx,out,dataset

if os.environ.get('PI_LLM_HUNDRED')=='merged' and os.environ.get('PI_LLM_AUTHORS')=='1':
    out=out/'authors'
if os.environ.get('PI_LLM_HUNDRED')=='merged' and os.environ.get('PI_LLM_FOLD')=='1':
    out=out/'fold'
    out.mkdir(exist_ok=True)
m = WM(2)
if out.name=='fold':
    m.load_weights(str(out.parent/'fold.safetensors'))
else:
    m.load_weights(str(out/('probe_wide.safetensors' if os.getenv('PI_LLM_PROBE') else 'model.safetensors')))
mx.eval(m.parameters())
with (out/'weights.bin').open('wb') as f:
    def fp(x):
        f.write(bytes(memoryview(mx.contiguous(x.astype(mx.float32)))))
    def matrix(w):
        scale = mx.maximum(mx.abs(w).max(axis=1),1e-9)/127
        q = mx.round(w/scale[:,None]).astype(mx.int8)
        f.write(bytes(memoryview(mx.contiguous(q))))
        fp(scale)
    matrix(m.embed.weight)
    for name in ['att','q','out','ff','gate','down','up']:
        for layer in m.layers:
            w = getattr(layer,name).weight
            (matrix if w.ndim == 2 else fp)(w)
    fp(m.final.weight)
    for mixer in (m.kmix,m.vmix):
        fp(mixer.pre.weight)
        fp(mixer.router.weight)
        fp(mixer.router.bias)
        fp(mixer.post.weight)
        for p in mixer.proj:
            matrix(p.weight)
    for norm in m.kn:
        fp(norm.weight)
    fp(m.boundary)
    print('bytes',f.tell())

# Each parallel pass resolves one more position exactly. Compare the same
# teacher-forced token sequence in the ARM build after quantization.
hundred=os.environ.get("PI_LLM_HUNDRED") in ("wide","merged")
batch = dataset[64:64+B] if hundred else dataset[:B]
x = m.embed(batch[:,:-1])
cache = m.pool(mx.broadcast_to(x[:,:,None],(B,T,L,D)))
for i in range(T):
    y,h = m.step(x,cache)
    cache = m.pool(h)
    mx.eval(cache)
logits = m.embed.as_linear(m.final(y))
pred = mx.argmax(logits,axis=-1)
valid = batch[:,1:] != 0
print('offset 64,' if hundred else 'first',B,'exact FP32 correct', ((pred == batch[:,1:]) & valid).sum().item(), "/", valid.sum().item())
index = int(mx.argmax(valid.sum(axis=1)).item())
with (out/'reference.h').open('w') as f:
    for name,values in [('inputs',batch[index,:-1]),('expected',pred[index])]:
        arr = values.tolist()
        if hundred:
            arr = arr[:int(valid[index].sum().item())]
        print('static const int '+name+'[] = {'+','.join(map(str,arr))+'};',file=f)
