"""Compare identical inputs before and after width expansion."""
from train import stage, out, dataset, mx, B, T, D, L
from experiment import WM
from mlx.utils import tree_flatten
m=WM(2)
if stage=='wide':
    from widen import widen
    m.load_weights(list(widen(mx.load(str(out/'probe.safetensors'))).items()))
else:
    m.load_weights(str(out/'probe.safetensors'))
print(stage,'parameters',sum(w.size for _,w in tree_flatten(m.parameters())))
x=m.embed(dataset[:B,:-1])
cache=m.pool(mx.broadcast_to(x[:,:,None],(B,T,L,D)))
for i in range(3):
    y,h=m.step(x,cache)
    cache=m.pool(h)
logits=m.embed.as_linear(m.final(y[:4]))
path=str(out/'probe.npy')
if stage=='base': mx.save(path,logits)
else:
    ref=mx.load(path)
    print('max_abs',mx.max(mx.abs(ref-logits)).item(),'top1',mx.mean(mx.argmax(ref,axis=-1)==mx.argmax(logits,axis=-1)).item())
    assert mx.max(mx.abs(ref-logits)).item()<.005
    m.save_weights(str(out/'probe_wide.safetensors'))
