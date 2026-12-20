"""Synthetic name matching. Keep model dimensions and test prompts unchanged."""
import os,sys,random,time,math,json
from pathlib import Path
os.environ.update(PI_LLM_RELATION='8',PI_LLM_TRACE='1')
from relation_data import dataset
from train import B,mx,nn,optim,Model
from ten_model import Ten
from context_eval import logits
from relation_score import score
from mlx.utils import tree_flatten
from identity_data import exercise,codebook,ico
data=dataset()
extend=sys.argv[1]=='extra'
mode='ico' if extend else sys.argv[1]
assert mode in ('alias','sphere','drill','plain','ico','only')
folder=Path('build/identity')/sys.argv[1]
folder.mkdir(exist_ok=True,parents=True)
def label(r):
    p=int(r[10]==r[4])
    return r[:-1]+[22+p,22+(p^int(r[8]==20)),r[-1]]
train=mx.array([label(r) for r in data['train']])
drills=mx.array([exercise(r) for r in data['train']])
def run(tag,seed):
    if extend:
        prior=folder.parent/'ico'/f'{tag}_{seed}'
        original=json.loads(prior.with_suffix('.json').read_text())
        if original['train']['acc']>=.95:
            import shutil
            for ext in ('.json','.safetensors'):
                shutil.copy2(prior.with_suffix(ext),folder/ prior.with_suffix(ext).name)
            return
    mx.random.seed(seed)
    m=Model() if tag=='tf' else Ten()
    fixed=mx.array(ico(seed) if mode=='ico' else codebook(seed))
    if mode in ('sphere','ico'):m.embed.weight=mx.concatenate([fixed,m.embed.weight[12:]])
    if extend:m.load_weights(str(prior.with_suffix('.safetensors')))
    num=sum(p.size for _,p in tree_flatten(m.parameters()))
    assert num==(4120 if tag=='tf' else 4484)
    base=folder/f'{tag}_{seed}'
    print(base,num,flush=True)
    rng=random.Random(seed)
    start=time.monotonic()
    curves=[]
    schedule=[(1,810,.0015)] if extend else [(0,1620 if mode=='ico' else 1080,.003),(1,135,.0005)]
    for phase,steps,rate in schedule:
        if phase:rng=random.Random(seed+(1000 if extend else 500))
        ids=[]
        for _ in range(steps//27):
            ix=list(range(len(train)))
            rng.shuffle(ix)
            ids.extend(ix)
        batches=mx.array(ids).reshape(steps,B)
        # Each example has two independent aliases. The repeated name uses
        # exactly the same alias, including in the question.
        noise=mx.random.normal((steps,B,2,8),key=mx.random.key(7000+seed+100*phase+int(extend)*1000))
        if mode in ('sphere','ico'):
            dim=3 if mode=='ico' else 6
            a=noise[:, :, 0, :dim]
            b=noise[:, :, 1, :dim]
            unit=lambda v:v/mx.sqrt((v*v).sum(axis=-1,keepdims=True)+1e-10)
            a=unit(a)
            b=unit(b-(a*b).sum(axis=-1,keepdims=True)*a)
            c=mx.tanh(noise[:,:,0,6:7])*(.74 if mode=='ico' else .55)-.2
            b=c*a+mx.sqrt(1-c*c)*b
            z=mx.stack([a,b],axis=2)
            noise=mx.concatenate([z,mx.ones_like(z[...,:1])*.5,mx.zeros_like(noise[...,dim+1:])],axis=-1)
        mx.eval(batches,noise)
        if mode in ('sphere','drill','ico','only'):
            batchset=mx.where((mx.arange(B)<16)[None,:,None],drills[batches],train[batches])
        else:batchset=train[batches]
        mx.eval(batchset)
        def loss(m,x,z):
            ids=x[:,:-1]
            h=m.embed(ids)
            if mode in ('alias','sphere','drill','ico'):
                alias=mx.where((ids==ids[:,0:1])[:,:,None],z[:,0:1],z[:,1:2])
                mixed=alias if mode in ('sphere','ico') else h+alias*.42
                h=mx.where((ids<12)[:,:,None],mixed,h)
            if tag=='wm':
                y=m.cyclic(x,'trace',warmup=5*phase,inputs=h)
            else:
                for layer in m.layers:h=layer(h)
                y=logits(m,h[:,-3:])
            ce=nn.losses.cross_entropy(y,x[:,-3:])
            if mode in ('sphere','drill','ico','only'):
                return (ce[:,0].mean()+ce[16:,1:].mean()*2)/3
            return ce.mean()
        opt=optim.AdamW(rate,weight_decay=.01)
        grad=nn.value_and_grad(m,loss)
        opt.init(m.trainable_parameters())
        state=[m.state,opt.state]
        def step(x,z,lr):
            opt.learning_rate=lr
            val,g=grad(m,x,z)
            g,_=optim.clip_grad_norm(g,1.)
            opt.update(m,g)
            if mode in ('sphere','ico'):m.embed.weight=mx.concatenate([fixed,m.embed.weight[12:]])
            return val
        go=mx.compile(step,inputs=state,outputs=state)
        for i in range(steps):
            lr=rate*min(1,(i+1)/(8 if phase else 40))*(.6+.4*math.cos(math.pi*i/steps))
            v=go(batchset[i],noise[i],mx.array(lr))
            mx.eval(v,m.parameters(),opt.state)
            if (i+1)%135==0:
                assert math.isfinite(v.item())
                curves.append([phase,i+1,v.item()])
                print(tag,seed,phase,i+1,round(v.item(),4),round(time.monotonic()-start,1),flush=True)
    m.save_weights(str(base)+'.safetensors')
    result=dict(model=tag,seed=seed,params=num,curve=curves,mode=sys.argv[1])
    for k,rs in data.items():
        s=score(m,rs)
        s['person']=sum(t[0]==22+int(r[10]==r[4]) for t,r in zip(s['generated_steps'],rs))/len(rs)
        result[k]=s
    base.with_suffix('.json').write_text(json.dumps(result))
    print('final',base,[(k,round(result[k]['person'],4),round(result[k]['acc'],4)) for k in data],flush=True)
for seed in map(int,sys.argv[2:]):
    for tag in ['tf','wm']:run(tag,seed)
