from phrase_data import *
import mlx.core as mx
import mlx.nn as nn
import mlx.optimizers as optim
from mlx.utils import tree_flatten
import sys,math,time
def count(m):return sum(p.size for _,p in tree_flatten(m.parameters()))
class Block(nn.Module):
    def __init__(self,d,f):
        super().__init__()
        self.offset=0
        self.att=nn.RMSNorm(d)
        self.ff=nn.RMSNorm(d)
        self.qkv=nn.Linear(d,3*d,bias=False)
        self.proj=nn.Linear(d,d,bias=False)
        self.up=nn.Linear(d,f,bias=False)
        self.down=nn.Linear(f,d,bias=False)
    def __call__(self,x):
        b,t,d=x.shape
        q,k,v=self.qkv(self.att(x)).reshape(b,t,3,3,d//3).transpose(2,0,3,1,4)
        if self.offset:
            # Give one head a causal relative offset between keys and values.
            s=self.offset
            prev=mx.concatenate([mx.zeros_like(k[:,:1,:s]),k[:,:1,:-s]],axis=2)
            k=mx.concatenate([prev,k[:,1:]],axis=1)
        h=mx.fast.scaled_dot_product_attention(q,k,v,scale=(d//3)**-.5,mask='causal')
        x=x+self.proj(h.transpose(0,2,1,3).reshape(b,t,d))
        return x+self.down(nn.gelu(self.up(self.ff(x))))
class LM(nn.Module):
    def __init__(self,d=12,f=30,l=2):
        super().__init__()
        self.emb=nn.Embedding(len(chars),d)
        self.pos=mx.random.normal((T,d))*.22
        self.layers=[Block(d,f) for _ in range(l)]
        self.norm=nn.RMSNorm(d)
    def __call__(self,x,aux=False):
        h=self.emb(x)+self.pos[:x.shape[1]]
        for layer in self.layers:h=layer(h)
        z=self.emb.as_linear(self.norm(h[:,N-1:]))
        if aux:return z,self.emb.as_linear(self.norm(h[:,28]))
        return z
def arrays(rows):
    xs=[];ms=[]
    for p,y,t in rows:
        assert len(p)==N
        xs.append(encode(p+y)+[1]+[0]*(T-len(p+y)))
        ms.append(t+[-1]*(T-N+1-len(t)))
    return mx.array(xs),mx.array(ms)
tags=['grammar','person','time','lex','joint','large']
def make(tag):
    if tag=='time_shift':
        m=LM(12,12,3)
        for layer in m.layers:layer.offset=2
        return m
    if tag=='large3':return LM(24,42,3)
    if tag in ('person3','time3'):return LM(12,12,3)
    return LM(24,72,2) if tag=='large' else LM()
def train(tag,seed,steps,xs,ms):
    j=1 if tag.startswith("person") else tags.index(tag.removesuffix("3").removesuffix("_shift"))
    mx.random.seed(seed*10+j)
    m=make(tag)
    print(tag,count(m),N,T,len(chars),flush=True)
    def loss(m,x,roles):
        if tag=='person_aux':
            z,a=m(x[:,:-1],True)
            extra=nn.losses.cross_entropy(a,x[:,N+2]).mean()
        else:
            z=m(x[:,:-1])
            extra=0
        ce=nn.losses.cross_entropy(z,x[:,N:])
        mask=roles==j if j<4 else roles>=0
        return (ce*mask).sum()/mask.sum()+extra
    opt=optim.AdamW(.005,weight_decay=.01)
    opt.init(m.trainable_parameters())
    state=[m.state,opt.state]
    grad=nn.value_and_grad(m,loss)
    def update(x,roles,rate):
        opt.learning_rate=rate
        v,g=grad(m,x,roles)
        g,_=optim.clip_grad_norm(g,1.)
        opt.update(m,g)
        return v
    step=mx.compile(update,inputs=state,outputs=state)
    rng=random.Random(seed)
    indices=mx.array([[rng.randrange(len(xs)) for _ in range(64)] for _ in range(steps)])
    mx.eval(indices,xs,ms)
    start=time.monotonic()
    for i in range(steps):
        lr=.004*min(1,(i+1)/60)*(.6+.4*math.cos(math.pi*i/steps))
        ix=indices[i]
        v=step(xs[ix],ms[ix],mx.array(lr))
        mx.eval(v,m.parameters(),opt.state)
        if (i+1)%500==0 or i+1==steps:
            print(tag,i+1,v.item(),round(time.monotonic()-start,1),flush=True)
    m.save_weights(str(out/f'{tag}_{seed}.safetensors'))
if __name__=='__main__':
    rows=dataset('train',12000)
    if sys.argv[3:] in (['time3'],['time_shift']):
        rng=random.Random(175)
        rows=[(p[:12]+'、'.join(rng.sample(p[12:27].split('、'),4))+p[27:],y,t) for p,y,t in rows]
    x,y=arrays(rows)
    for tag in sys.argv[3:] or tags:train(tag,int(sys.argv[1]),int(sys.argv[2]),x,y)
