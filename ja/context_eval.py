"""Exact left-to-right MLX evaluation with incremental shared KV."""
import sys,os,time,math
from context_data import cases,save,out,long_cases
long_mode="--long" in sys.argv
big=sys.argv[1:2]==['merged']
if os.environ.get("PI_LLM_RELATION"):
    pass
elif big:
    os.environ['PI_LLM_HUNDRED']='merged'
else:
    import context_train
from train import mx,nn,Model,D,L,H,rows,cos,sin,B,T
from ten_model import Ten
from pathlib import Path
def rot(x,p):
    a,b=x[...,::2],x[...,1::2]
    c,s=cos[p],sin[p]
    return mx.stack([a*c-b*s,a*s+b*c],axis=-1).reshape(x.shape)
def att(q,k,v,causal=False):
    return mx.fast.scaled_dot_product_attention(q,k,v,scale=H**-.5,mask='causal' if causal else None)
def hidden(m,data,allpos=False,return_prefix=False):
    x=m.embed(data)
    batch,n=data.shape
    if not isinstance(m,Ten):
        def heads(z):
            return z.reshape(batch,n,-1,H).transpose(0,2,1,3)
        for layer in m.layers:
            y=layer.att(x)
            q=rot(heads(layer.q(y)),slice(n))
            k=rot(heads(layer.k(y)),slice(n))
            v=heads(layer.v(y))
            x=x+layer.out(att(q,k,v,True).transpose(0,2,1,3).reshape(batch,n,D))
            y=layer.ff(x)
            x=x+layer.down(nn.silu(layer.gate(y))*layer.up(y))
        return x if allpos else x[:,-1]
    kv=mx.broadcast_to(m.boundary,(2,2,batch,D//(2*H),1,H))
    outputs=[]
    for pos in range(n):
        if return_prefix and pos==n-1:
            return kv
        h=x[:,pos]
        states=[]
        for i,layer in enumerate(m.layers):
            states.append(h)
            q=rot(layer.q(layer.att(h)).reshape(batch,-1,1,H),pos)
            a=att(q,kv[0,i%2],kv[1,i%2])
            h=h+layer.out(a.reshape(batch,D))
            y=layer.ff(h)
            h=h+layer.down(nn.silu(layer.gate(y))*layer.up(y))
        if allpos:outputs.append(h)
        if pos==n-1:break
        s=mx.stack(states,axis=1)
        branches=[]
        for j,mix in enumerate((m.kmix,m.vmix)):
            z=mix.pre(s)
            weight=mix.router(z[:,::2].reshape(batch,-1)).reshape(batch,2,L)
            z=mix.post(weight@z)
            channels=[]
            for i,proj in enumerate(mix.proj):
                a=proj(z[:,i]).reshape(batch,-1,1,H)
                if j==0:a=rot(m.kn[i](a),pos)
                channels.append(a)
            branches.append(mx.stack(channels))
        kv=mx.concatenate([kv,mx.stack(branches)],axis=-2)
        if pos%8==7:mx.eval(kv)
    return mx.stack(outputs,axis=1) if allpos else h
def logits(m,h):
    return m.embed.as_linear(m.final(h))
def check(m):
    # Independent parallel reference: each iteration resolves one more position.
    data=mx.array(rows[64:64+B])[:,:T]
    x=m.embed(data)
    if isinstance(m,Ten):
        cache=m.pool(mx.broadcast_to(x[:,:,None],(B,T,L,D)))
        for _ in range(10):
            y,state=m.step(x,cache)
            cache=m.pool(state)
            mx.eval(cache)
    else:
        y=x
        for layer in m.layers:y=layer(y)
    ref=logits(m,y[:,:10])
    inc=logits(m,hidden(m,data[:,:10],True))
    err=mx.max(mx.abs(ref-inc)).item()
    print('reference max logit error',err,flush=True)
    assert err<.003
def run(tag):
    if tag=='merged':path=Path("build/merged/authors/model.safetensors")
    else:
        assert (out/(tag+'.step')).read_text()=='1640'
        path=out/(tag+'.safetensors')
    m=Model() if tag=='transformer' else Ten()
    m.load_weights(str(path))
    mx.eval(m.parameters())
    check(m)
    result={}
    start=time.monotonic()
    if long_mode:
        global cos,sin
        angles=mx.arange(112)[:,None]*mx.array([10000**(-2*i/H) for i in range(H//2)])
        cos,sin=mx.cos(angles),mx.sin(angles)
    for name,g in (long_cases() if long_mode else cases(rows)):
        records=[]
        size=256
        for i in range(0,len(g),size):
            xx,yy,zz=zip(*g[i:i+size])
            batch=mx.array([[1]+x for x in xx])
            scores=logits(m,hidden(m,batch))
            idx=mx.arange(len(xx))
            good=scores[idx,mx.array(yy)]
            if zz[0]:
                records.extend((good-scores[idx,mx.array(zz)]).tolist())
            else:
                loss=mx.logsumexp(scores,axis=-1)-good
                hit=mx.argmax(scores,axis=-1)==mx.array(yy)
                mx.eval(loss,hit)
                records.extend(zip(loss.tolist(),hit.tolist()))
        result[name]=records
        save(tag+("_long" if long_mode else ""),result)
        print(tag,name,round(sum((x[0] if isinstance(x,tuple) else x) for x in records)/len(records),5),round(time.monotonic()-start,2),flush=True)
if __name__=="__main__":run(sys.argv[1])
