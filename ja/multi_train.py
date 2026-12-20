"""Same 4K models, local transition or direct final-color prediction."""
import sys,os,time,random,math
rotated=sys.argv[1]=='rotate'
mode='step' if rotated else sys.argv[1]
assert mode in ('step','direct','trace')
os.environ.update(PI_LLM_RELATION='8',PI_LLM_TRACE='1',PI_LLM_REL_LENGTH='4' if mode=='step' else ('14' if mode=='trace' else '12'))
from train import mx,nn,optim,Model
from ten_model import Ten
from context_eval import hidden,logits
from identity_data import ico
from multi_data import work,local_rows,direct_rows,test,trace_labels
from mlx.utils import tree_flatten

def train(tag,seed):
    t=time.monotonic()
    mx.random.seed(seed)
    model=(Model if tag=='tf' else Ten)()
    fixed=mx.array(ico(seed))
    model.embed.weight=mx.concatenate([fixed,model.embed.weight[12:]])
    count=sum(p.size for _,p in tree_flatten(model.parameters()))
    assert count==(4120 if tag=='tf' else 4484)
    steps=1755
    rng=random.Random(seed)
    if mode=='step':
        pool=local_rows()
        rows=rng.choices(pool,k=64*steps)
    else:rows=direct_rows(seed,steps)
    examples=[trace_labels(r) for r in rows] if mode=='trace' else rows
    batches=mx.array(examples).reshape(steps,64,-1)
    # Fresh orientation per batch for the auxiliary names. The same table
    # serves both input and output, and the original table is restored for eval.
    if rotated:
        rng2=random.Random(44000+seed)
        tables=[]
        for _ in range(steps):
            quat=[rng2.gauss(0,1) for j in range(4)]
            w,x,y,z=[a/math.hypot(*quat) for a in quat]
            mat=[[1-2*(y*y+z*z),2*(x*y-z*w),2*(x*z+y*w)],
                 [2*(x*y+z*w),1-2*(x*x+z*z),2*(y*z-x*w)],
                 [2*(x*z-y*w),2*(y*z+x*w),1-2*(x*x+y*y)]]
            tables.append([[sum(a*b for a,b in zip(row,v)) for row in mat]+v[3:] for v in ico(seed)])
        codes=mx.array(tables)
    else:codes=mx.broadcast_to(fixed,(steps,12,8))
    mx.eval(batches,codes)
    base=work/f'{sys.argv[1]}_{tag}_{seed}'
    print(base,count,flush=True)
    def loss(m,x):
        if tag=='wm':y=m.cyclic(x,'trace' if mode=='trace' else True,warmup=0 if mode=='step' else warm)
        else:
            h=m.embed(x[:,:-1])
            for layer in m.layers:h=layer(h)
            y=logits(m,h[:,-3:] if mode=='trace' else h[:,-1])
        return nn.losses.cross_entropy(y,x[:,-3:] if mode=="trace" else x[:,-1]).mean()
    for start,end,rate,warm in [(0,1620,.003,0),(1620,1755,.0005,5 if mode=="trace" else 4)]:
        opt=optim.AdamW(rate,weight_decay=.01)
        grad=nn.value_and_grad(model,loss)
        opt.init(model.trainable_parameters())
        state=[model.state,opt.state]
        def update(x,lr,table):
            if rotated:model.embed.weight=mx.concatenate([table,model.embed.weight[12:]])
            opt.learning_rate=lr
            v,g=grad(model,x)
            g,_=optim.clip_grad_norm(g,1.)
            opt.update(model,g)
            model.embed.weight=mx.concatenate([fixed,model.embed.weight[12:]])
            return v
        step=mx.compile(update,inputs=state,outputs=state)
        for i in range(start,end):
            lr=rate*min(1,(i-start+1)/(8 if start else 40))*(.6+.4*math.cos(math.pi*(i-start)/(end-start)))
            v=step(batches[i],mx.array(lr),codes[i])
            mx.eval(v,model.parameters(),opt.state)
            if (i+1)%405==0 or i+1==end:
                print(sys.argv[1],tag,seed,i+1,round(v.item(),5),round(time.monotonic()-t,1),flush=True)
                assert math.isfinite(v.item())
    model.save_weights(str(base)+'.safetensors')
    for key,rs in [('train',rows[:1024]),('probe',test(3,2) if mode!='step' else [[a,b,18,q,b if q==a else a if q==b else q] for a in range(12) for b in range(12) if a!=b for q in range(12)])]:
        x=mx.array(rs)
        ctx=x[:,:-1]
        for _ in range(3 if mode=='trace' else 1):
            y=mx.argmax(logits(model,hidden(model,ctx)),axis=-1)
            ctx=mx.concatenate([ctx,y[:,None].astype(mx.int32)],axis=1)
        print(base,key,mx.mean(y==x[:,-1]).item(),flush=True)
for seed in map(int,sys.argv[2:]):
    for tag in ('tf','wm'):train(tag,seed)
