import sys,os,time,random,math
os.environ.update(PI_LLM_RELATION='8',PI_LLM_TRACE='1',PI_LLM_REL_LENGTH='6')
from train import mx,nn,optim
from ten_model import Ten
from identity_data import ico
from kin_data import local,out
from mlx.utils import tree_flatten

def train(seed):
    t=time.monotonic()
    mx.random.seed(seed)
    model=Ten()
    fixed=mx.array(ico(seed))
    model.embed.weight=mx.concatenate([fixed,model.embed.weight[12:]])
    assert sum(p.size for _,p in tree_flatten(model.parameters()))==4484
    steps=2025
    rng=random.Random(seed)
    pools=local()
    rows=[rng.choice(pools[i%4]) for i in range(64*steps)]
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
                print(seed,i+1,round(v.item(),5),round(time.monotonic()-t,1),flush=True)
                assert math.isfinite(v.item())

    model.save_weights(str(out/f'local_{seed}.safetensors'))
for seed in map(int,sys.argv[1:]):train(seed)
