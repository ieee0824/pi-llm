"""Fit only a last-character router. Decode without role masks or gold tokens."""
from phrase_model import *
import json
def load(tag,seed):
    m=make(tag)
    m.load_weights(str(out/f'{tag}_{seed}.safetensors'))
    m.freeze()
    assert not tree_flatten(m.trainable_parameters())
    return m

def distributions(ms,x):
    return mx.stack([mx.softmax(m(x),axis=-1) for m in ms],axis=-2)

def gatefit(ms,seed):
    xs,roles=arrays(dataset('gate',1024))
    # Sufficient statistics for the likelihood of the target under each expert.
    blocks=[]
    for i in range(0,len(xs),128):
        x=xs[i:i+128]
        probs=distributions(ms,x[:,:-1])
        g=mx.take_along_axis(probs,x[:,N:,None,None],axis=-1)[...,0]
        mx.eval(g)
        blocks.append(g)
    gold=mx.concatenate(blocks)
    prev=xs[:,N-1:-1]
    mask=xs[:,N:]!=0
    def loss(z):
        p=(mx.softmax(z,axis=-1)[prev]*gold).sum(-1)
        return -(mx.log(p+1e-20)*mask).sum()/mask.sum()
    grad=mx.value_and_grad(loss)
    @mx.compile
    def update(z,m,v):
        l,g=grad(z)
        m=.9*m+.1*g
        v=.999*v+.001*g*g
        return z-.04*m/(mx.sqrt(v)+1e-8),m,v,l
    z=mx.zeros((len(chars),4))
    a=b=z
    for i in range(300):
        z,a,b,l=update(z,a,b)
        mx.eval(z,a,b,l)
    w=mx.softmax(z,axis=-1)
    (out/f'gate_{seed}.json').write_text(json.dumps(dict(zip(chars,w.tolist())),ensure_ascii=False,indent=1))
    print('router',l.item(),flush=True)
    return w

def decode(ms,w,prompts,mode):
    x=mx.array([encode(p) for p in prompts])
    assert x.shape[1]==N
    for _ in range(T-N+1):
        if mode in ('large','joint'):
            z=ms[mode](x)[:,-1]
        else:
            p=distributions(ms['experts'],x)[:,-1]
            weights=w[x[:,-1]]
            if mode=='equal':weights=mx.ones_like(weights)/4
            if mode=='soft':weights=.625*weights+.375/4
            z=(weights[...,None]*p).sum(axis=1)
        x=mx.concatenate([x,mx.argmax(z,axis=-1,keepdims=True).astype(mx.int32)],axis=1)
        mx.eval(x)
    def text(row):
        n=row.index(1) if 1 in row else len(row)
        return ''.join(chars[i] for i in row[:n])+('' if 1 in row else '[未完]')
    return list(map(text,x[:,N:].tolist()))

def run(seed):
    experts=[load(tag,seed) for tag in tags[:4]]
    w=gatefit(experts,seed)
    ms={'experts':experts,**{k:load(k,seed) for k in tags[4:]}}
    rows=dataset('test',960)
    results=[dict(prompt=p,answer=y) for p,y,_ in rows]
    for mode in ['gate','soft','equal','joint','large']:
        ys=[]
        for i in range(0,len(rows),120):
            ys+=decode(ms,w,[p for p,_,_ in rows[i:i+120]],mode)
        for r,y in zip(results,ys,strict=True):r[mode]=y
        print(mode,sum(r[mode]==r['answer'] for r in results),ys[:4],flush=True)
    for alt in ('person3','person_aux'):
        more=[experts[0],load(alt,seed),*experts[2:]]
        aw=gatefit(more,str(seed)+'_'+alt)
        for mode in ['gate','soft','equal']:
            key=mode+'_'+alt
            for i in range(0,len(rows),120):
                ys=decode({'experts':more},aw,[p for p,_,_ in rows[i:i+120]],mode)
                for r,y in zip(results[i:i+120],ys,strict=True):r[key]=y
            print(key,sum(r[key]==r['answer'] for r in results),flush=True)
    (out/f'generated_{seed}.jsonl').write_text(''.join(json.dumps(r,ensure_ascii=False)+'\n' for r in results))
if __name__=='__main__':run(int(sys.argv[1]))
