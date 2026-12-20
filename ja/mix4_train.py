import sys,os,time,random,math
from mix4_base import model as make_model,mx,nn,filename,pools as training_pools
from train import optim
from identity_data import ico
from kin_data import local,out
from mlx.utils import tree_flatten

def train(tag,seed):
    t=time.monotonic()
    model=make_model(tag,seed)
    fixed=mx.array(ico(seed))
    model.embed.weight=mx.concatenate([fixed,model.embed.weight[12:]])

    steps=2025
    rng=random.Random(seed)
    pools=training_pools(tag)
    # Draw all three streams in the same order so A sees a balanced subset.
    streams=[training_pools(t) for t in 'OLP']
    rows=[]
    for i in range(64*steps):
        draws=[rng.choice(stream[i%4]) for stream in streams]
        rows.append(draws[i%3 if tag=='A' else 'OLP'.index(tag)])
    assert tag=='A' or len(set(r[2] for r in rows))==1
    batches=mx.array(rows).reshape(steps,64,-1)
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
    mx.eval(batches,codes)
    def loss(m,x):
        y=m.cyclic(x,True,warmup=warm)
        return nn.losses.cross_entropy(y,x[:,-1]).mean()
    for start,end,rate,warm in [(0,1755,.003,0),(1755,steps,.0006,1)]:
        opt=optim.AdamW(rate,weight_decay=.01)
        grad=nn.value_and_grad(model,loss)
        opt.init(model.trainable_parameters())
        state=[model.state,opt.state]
        def update(x,lr,table):
            model.embed.weight=mx.concatenate([table,model.embed.weight[12:]])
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
                print(tag,seed,i+1,round(v.item(),5),round(time.monotonic()-t,1),flush=True)
                assert math.isfinite(v.item())

    model.save_weights(filename(tag,seed))
if __name__=='__main__':
    for seed in map(int,sys.argv[1:]):
        for tag in 'OLPA':train(tag,seed)
