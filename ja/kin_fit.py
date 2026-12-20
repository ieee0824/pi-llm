"""Fit order and sharpness on one-hop episodes. No multi-hop label is used."""
from kin_model import KinWM,mx
from kin_data import *
from mlx.utils import tree_flatten
import sys
def episodes(seed,count):
    rng=random.Random(seed+6000)
    fs=[f for f in facts() if not excluded(*f[:2])]
    for i in range(count):
        # A change of location or owner, plus unrelated records. No excluded pair.
        while True:
            a,b,t=rng.choice(fs)
            if t==PARENT:continue
            pool=[f for f in fs if f[0]==a and f[2]==t and f[1]!=b]
            if not pool:continue
            newer=rng.choice(pool)
            extras=rng.sample([f for f in fs if f[0]!=a],2)
            story=[(a,b,t),newer,*extras]
            used={v for f in story for v in f[:2]}
            if any(excluded(x,y) for x in used for y in used):continue
            rng.shuffle(story)
            yield story,[t,a],next(y for x,y,r in reversed(story) if a==x and t==r)
            break
for seed in map(int,sys.argv[1:]):
    m=KinWM()
    m.load_weights(str(out/f'local_{seed}.safetensors'))
    assert sum(p.size for _,p in tree_flatten(m.parameters()))==4484
    c=mx.zeros((2,))
    def loss(c,z,x,y):
        pred=m.read(z,x,c)
        return -mx.log(pred[mx.arange(len(y)),y]+1e-16).mean()
    grad=mx.value_and_grad(loss)
    first=second=0.
    data=list(episodes(seed,1024))
    for i in range(1,65):
        f,q,y=map(mx.array,zip(*data[(i-1)*16:i*16]))
        v,g=grad(c,m.encode(f),q,y)
        first=.9*first+.1*g
        second=.999*second+.001*g*g
        c=c-.14*(first/(1-.9**i))/(mx.sqrt(second/(1-.999**i))+1e-8)
        mx.eval(v,c,first,second)
    m.embed.weight=mx.concatenate([m.embed.weight[:23],mx.concatenate([c,m.embed.weight[23,2:]])[None,:]])
    m.save_weights(str(out/f'wm_{seed}.safetensors'))
    print(seed,v.item(),mx.sigmoid(4*c[0]).item(),mx.exp(c[1]).item())
