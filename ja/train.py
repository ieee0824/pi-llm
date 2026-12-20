"""Train a tiny character transformer from random weights using Apple MLX."""
import math, random, os, time, json
from pathlib import Path
import mlx.core as mx
import mlx.nn as nn
import mlx.optimizers as optim
from corpus import stories

D, F, L, H, V, T = 128, 384, 5, 16, 256, 112
B, STEPS = 16, 1400
large = os.environ.get("PI_LLM_TEN")=="1"
stage=os.environ.get("PI_LLM_HUNDRED")
if os.environ.get("PI_LLM_RELATION"):
    D=int(os.environ['PI_LLM_RELATION'])
    F,H,V,T,B=3*D,4,22,12,64
    if os.environ.get('PI_LLM_TRACE')=='1':
        V,T=24,int(os.environ.get('PI_LLM_REL_LENGTH','14'))
    assert D%8==0
    out=Path('build/relations')
    rows=[]; chars=[]
elif stage:
    out=Path("build/hundred")
    D,F,H,V,B,T=384,1152,32,8192,32,64
    STEPS=json.loads((out/'data.json').read_text())['steps']
    if stage=="wide":
        D,F,B,STEPS=1152,4352,4,128
    if stage=="merged":
        D,F,B,STEPS=1152,1152,8,320
    mx.random.seed(100)
    chars=json.loads((out/'tokens.json').read_text())
    rows=json.loads((out/'dataset.json').read_text())
    if stage=='merged':
        out=Path('build/merged')
        out.mkdir(exist_ok=True,parents=True)
elif large:
    D,F,H,V,B,STEPS=384,1152,32,4096,64,768
    mx.random.seed(42)
    out=Path("build/ten")
    sequences=json.loads((out/'rows.json').read_text())
    assert len(sequences)==256+B*STEPS
    # Pad once; the trainer trims the padding for length-bucketed batches.
    T=64
    rows=[[1]+s+[2]+[0]*(T-1-len(s)) for s in sequences]
    assert max(map(len,rows))==T+1
    chars=json.loads((out/'tokens.json').read_text())
else:
    expanded = os.environ.get("PI_LLM_WM") == "1"
    if expanded:
        from wm_corpus import expanded as corpus
        V, B, STEPS = 576, 32, 1024
    rng = random.Random(42)
    mx.random.seed(42)
    out = Path("build/wm" if expanded else "build/ja")
    out.mkdir(exist_ok=True, parents=True)
    texts = sorted(set(corpus() if expanded else stories(20000,42)))
    rng.shuffle(texts)
    if expanded:
        texts = texts[:256+B*STEPS]
    chars = ''.join(sorted(set(''.join(texts))))
    if expanded:
        old = Path(__file__).with_name('vocab.txt').read_text()
        chars = old + ''.join(c for c in chars if c not in old)
        assert set(chars) == set(''.join(texts[256:]))
    assert len(chars)+3 <= V and max(map(len,texts))+1 <= T
    ids = {c:i+3 for i,c in enumerate(chars)}
    (out/'vocab.txt').write_text(chars)
    rows = [[1]+[ids[c] for c in s]+[2]+[0]*(T-1-len(s)) for s in texts]
dataset = mx.array(rows)
mx.eval(dataset)
if rows: print(len(rows)-256, 'train, 256 held out;',len(chars),'vocabulary entries')
freq = mx.array([10000**(-2*i/H) for i in range(H//2)])
angle = mx.arange(T)[:,None]*freq
cos, sin = mx.cos(angle), mx.sin(angle)
def rotate(x):
    a,b = x[...,::2], x[...,1::2]
    return mx.stack([a*cos-b*sin,b*cos+a*sin],axis=-1).reshape(x.shape)

class Block(nn.Module):
    def __init__(self):
        super().__init__()
        self.att, self.ff = nn.RMSNorm(D,eps=1e-5),nn.RMSNorm(D,eps=1e-5)
        for name, size in [('q',D),('k',D//2),('v',D//2),('out',D),('gate',F),('up',F)]:
            setattr(self,name,nn.Linear(D,size,bias=False))
        self.down = nn.Linear(F,D,bias=False)
    def __call__(self,x):
        y = self.att(x)
        def heads(z):
            return z.reshape(B,T,-1,H).transpose(0,2,1,3)
        q,k,v = rotate(heads(self.q(y))),rotate(heads(self.k(y))),heads(self.v(y))
        z = mx.fast.scaled_dot_product_attention(q,k,v,scale=H**-0.5,mask='causal')
        x = x+self.out(z.transpose(0,2,1,3).reshape(B,T,D))
        y = self.ff(x)
        return x+self.down(nn.silu(self.gate(y))*self.up(y))

class Model(nn.Module):
    def __init__(self):
        super().__init__()
        self.embed = nn.Embedding(V,D)
        self.layers = [Block() for _ in range(L)]
        self.final = nn.RMSNorm(D,eps=1e-5)
    def __call__(self,tokens):
        x = self.embed(tokens[:,:-1])
        for block in self.layers:
            x = block(x)
        logits = self.embed.as_linear(self.final(x))
        targets = tokens[:,1:]
        mask = targets!=0
        return (nn.losses.cross_entropy(logits,targets)*mask).sum()/mask.sum()

def export(model):
    # The exact serialized order is shared with the C Model struct.
    with (out/'weights.bin').open('wb') as f:
        for name in ['embed','att','q','k','v','out','ff','gate','down','up','final']:
            for layer in ([model] if name in ('embed','final') else model.layers):
                w = getattr(layer,name).weight
                if w.ndim==2:
                    scale = mx.maximum(mx.max(mx.abs(w),axis=1),1e-9)/127
                    q = mx.round(w/scale[:,None]).astype(mx.int8)
                    f.write(bytes(memoryview(q)))
                    w = scale
                f.write(bytes(memoryview(w.astype(mx.float32))))

def train(model,steps,save):
    opt = optim.AdamW(0.0015,weight_decay=0.01)
    grad = nn.value_and_grad(model,lambda m,batch:m(batch))
    def validate():
        return sum(model(dataset[i:i+B]).item() for i in range(0,256,B))/(256//B)
    # Identical minibatches independent of model initialization.
    if not save: mx.random.seed(123)
    t0 = time.monotonic()
    start = validate()
    print('initial loss',start)
    for i in range(1,steps+1):
        opt.learning_rate = .0015 * min(i/50,1) * (.55+.45*math.cos(math.pi*i/STEPS))
        idx = mx.arange(256+(i-1)*B,256+i*B) if expanded else mx.random.randint(256,len(rows),(B,))
        loss, grads = grad(model,dataset[idx])
        opt.update(model,grads)
        mx.eval(model.parameters(),opt.state,loss)
        if i in (1,10,50) or i%100==0:
            print(i,round(loss.item(),4),round(time.monotonic()-t0,2),flush=True)
        if i%(256 if expanded else 350)==0:
            val = validate()
            print('held out',val)
            if not save: continue
            if expanded:
                model.save_weights(str(out/'model.safetensors'))
            else:
                export(model)
            (out/'metrics.json').write_text(json.dumps(dict(steps=i,initial=start,validation=val,train=len(rows)-256,held_out=256)))

if __name__ == "__main__":
    train(Model(),STEPS,True)
