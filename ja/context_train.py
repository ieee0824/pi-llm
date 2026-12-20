"""Controlled comparison. Run from the project root with MLX."""
import os, time, json, math
from pathlib import Path
os.environ['PI_LLM_HUNDRED']='base'
import train as tr
from train import mx, nn, optim, Model, dataset, B, STEPS
from mlx.utils import tree_flatten
tr.D,tr.F,tr.H=128,384,16
tr.freq=mx.array([10000**(-2*i/tr.H) for i in range(tr.H//2)])
phase=mx.arange(tr.T)[:,None]*tr.freq
tr.cos,tr.sin=mx.cos(phase),mx.sin(phase)
from ten_model import Ten
out=Path('build/context')
out.mkdir(exist_ok=True,parents=True)
if __name__=='__main__':
    print('device',mx.default_device(), 'steps',STEPS,'B',B,'targets',int((dataset[256:,1:]!=0).sum().item()))
    for tag,cls in [('transformer',Model),('wm',Ten)]:
        mx.random.seed(450)
        m=cls()
        print(tag,'parameters',sum(x.size for _,x in tree_flatten(m.parameters())))
        opt=optim.AdamW(learning_rate=.001,weight_decay=.01)
        def fn(m,x):
            return m.cyclic(x) if tag=='wm' else m(x)
        grad=nn.value_and_grad(m,fn)
        t=time.monotonic()
        for i in range(1,STEPS+1):
            opt.learning_rate=.001*min(1,i/80)*(.55+.45*math.cos(i*math.pi/STEPS))
            x=dataset[256+(i-1)*B:256+i*B]
            loss,g=grad(m,x)
            g,_=optim.clip_grad_norm(g,1.)
            opt.update(m,g)
            mx.eval(loss,m.parameters(),opt.state)
            if i in (1,10,50,STEPS) or i%100==0:
                print(tag,i,round(loss.item(),4),round(time.monotonic()-t,1),flush=True)
                assert math.isfinite(loss.item())
            if i%400==0 or i==STEPS:
                m.save_weights(str(out/(tag+'.safetensors')))
                (out/(tag+'.step')).write_text(str(i))
