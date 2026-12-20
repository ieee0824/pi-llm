"""Freeze experts. Train only router scores and optional recurrent KV bridges."""
from mix4_base import *
from kin_data import facts
from context_eval import hidden,att,rot
from mlx.utils import tree_flatten
import json,math,sys,hashlib

def load(tag,seed):
    m=model(tag,seed)
    m.load_weights(filename(tag,seed))
    m.freeze()
    assert not tree_flatten(m.trainable_parameters())
    return m

def prefix(m,x):
    # [examples,K/V,channels,sequence,head dim]
    return hidden(m,x,return_prefix=True)[:,:,:,0,:,:].transpose(2,0,1,3,4)

def finish(m,x,cache):
    h=m.embed(x[:,-1])
    for i,layer in enumerate(m.layers):
        q=rot(layer.q(layer.att(h)).reshape(len(x),-1,1,4),5)
        a=att(q,cache[:,0,i%2][:,None],cache[:,1,i%2][:,None])
        h=h+layer.out(a.reshape(len(x),8))
        y=layer.ff(h)
        h=h+layer.down(nn.silu(layer.gate(y))*layer.up(y))
    return m.final(h)@m.embed.weight[:12].T

def exchange(kv,bridge,rounds=2):
    # 3 recipients x 2 donors x K/V x 4 x 4. Shared across both KV channels.
    h=kv
    for _ in range(rounds):
        new=[]
        for i in range(3):
            messages=[]
            for j in range(2):
                donor=h[:,(i+j+1)%3]
                messages.append(donor@bridge[i,j,:,None,:,:])
            new.append(kv[:,i]+.15*(messages[0]+messages[1]))
        h=mx.stack(new,axis=1)
    return h

def experts(ms,x,kv,bridge=None,rounds=2):
    if bridge is not None:kv=exchange(kv,bridge,rounds)
    scores=mx.stack([finish(m,x,kv[:,i]) for i,m in enumerate(ms)],axis=1)
    return mx.softmax(scores,axis=-1)

def combine(probs,x,router):
    # The router observes only the tag of the fact. It never sees the answer.
    weights=mx.softmax(router[x[:,2]-12],axis=-1)
    return (probs*weights[:,:,None]).sum(axis=1)

def fit(ms,seed):
    train=mx.array([row for pool in local() for row in pool])
    x=train[:,:-1]
    kv=mx.stack([prefix(m,x) for m in ms],axis=1)
    probs=experts(ms,x,kv)
    mx.eval(kv,probs)
    for j,m in enumerate(ms):
        ref=mx.softmax(m.final(hidden(m,x))@m.embed.weight[:12].T,axis=-1)
        assert mx.abs(probs[:,j]-ref).max().item()<2e-4
    # Balanced batches, identical schedule and initial router in C and D.
    rng=random.Random(seed+902)
    blocks=[]
    for t in range(3):
        for pool in local():
            ids=[i for i,row in enumerate([r for group in local() for r in group]) if row[2]==12+t and row in pool]
            assert ids
            blocks.append(ids)
    batches=mx.array([[rng.choice(g) for g in blocks for _ in range(8)] for _ in range(240)])
    for mode in ['C','D']:
        def obj(par,idx):
            z=probs[idx] if mode=='C' else experts(ms,x[idx],kv[idx],par[1])
            p=combine(z,x[idx],par[0])
            return -mx.log(p[mx.arange(len(idx)),train[idx,-1]]+1e-12).mean()
        par=[mx.zeros((3,3))]
        if mode=='D':par.append(mx.zeros((3,2,2,4,4)))
        grad=mx.value_and_grad(obj)
        def step(params,mom,vel,idx,b1,b2):
            loss,g=grad(params,idx)
            a=[.9*u+.1*v for u,v in zip(mom,g)]
            b=[.999*u+.001*v*v for u,v in zip(vel,g)]
            updated=[p-rate*(u/b1)/(mx.sqrt(v/b2)+1e-8) for p,u,v,rate in zip(params,a,b,[.08,.008])]
            return updated,a,b,loss
        go=mx.compile(step)
        mom=vel=[mx.zeros_like(p) for p in par]
        curve=[]
        for i in range(1,len(batches)+1):
            par,mom,vel,loss=go(par,mom,vel,batches[i-1],mx.array(1-.9**i),mx.array(1-.999**i))
            mx.eval(par,mom,vel,loss)
            if i in (1,60,120,240):
                curve.append([i,loss.item()])
                assert math.isfinite(loss.item())
        info=dict(scores=par[0].tolist(),weights=mx.softmax(par[0],axis=-1).tolist(),curve=curve)
        if mode=='D':info['bridge']=par[1].tolist()
        (dest/f'{mode}_{seed}.json').write_text(json.dumps(info))
        print(mode,seed,curve[-1],info['weights'],flush=True)
if __name__=='__main__':
    for seed in map(int,sys.argv[1:]):
        ms=[load(t,seed) for t in 'OLP']
        saved=[[mx.array(v) for _,v in tree_flatten(m.parameters())] for m in ms]
        fit(ms,seed)
        for m,params in zip(ms,saved):
            assert all(mx.array_equal(v,prev).item() for (_,v),prev in zip(tree_flatten(m.parameters()),params,strict=True))
