"""Train from scratch. Both models see exactly the same shuffled batches."""
import os,sys,random,time,math,json
width,seed=map(int,sys.argv[1:3])
os.environ['PI_LLM_RELATION']=str(width)
trace='--trace' in sys.argv
os.environ['PI_LLM_TRACE']=str(int(trace))
from relation_data import dataset,lex,O
from train import B,mx,nn,optim,Model
from ten_model import Ten
from context_eval import hidden,logits
from mlx.utils import tree_flatten
if '--cpu' in sys.argv:mx.set_default_device(mx.cpu)
data=dataset()
curriculum='--staged' in sys.argv
repair='--repair' in sys.argv
assert not repair or trace
schedule='refine' if repair else 'trace' if trace else 'staged' if curriculum else 'e'
assert not (trace and curriculum)
def labels(r):
    person=int(r[10]==r[4])
    source=person^int(r[8]==20)
    assert r[4*source+2]==r[-1]
    return r[:-1]+[22+person,22+source,r[-1]]

epochs=5 if repair else int(os.environ.get('REL_EPOCHS','40'))
folder=O/f'{schedule}{epochs}'
folder.mkdir(exist_ok=True)
rng=random.Random(seed+500 if repair else seed)
train=mx.array([labels(r) if trace else r for r in data['train']])
batches=[]
for i in range(epochs):
    ids=list(range(len(train)))
    if curriculum and i<epochs//2:
        ids=[j for j in ids if data['train'][j][8]==21]*2
    rng.shuffle(ids)
    batches.extend(ids[j:j+B] for j in range(0,len(ids),B))
indices=mx.array(batches)
mx.eval(train,indices)
def predict(m,x):
    if isinstance(m,Ten):return m.cyclic(x,answer_only='trace' if trace else True,warmup=5 if repair else 0)
    h=m.embed(x[:,:-1])
    for layer in m.layers:h=layer(h)
    return logits(m,h[:,-3:] if trace else h[:,-1])
def loss(m,x):return nn.losses.cross_entropy(predict(m,x),x[:,-3:] if trace else x[:,-1]).mean()
from relation_score import score
for tag,cls in [('tf',Model),('wm',Ten)]:
    if tag not in sys.argv[3:]:continue
    base=folder/f'{tag}_{width}_{seed}'
    mx.random.seed(seed)
    m=cls()
    if repair:
        m.load_weights(str(O/'trace40'/f'{tag}_{width}_{seed}.safetensors'))
    num=sum(p.size for _,p in tree_flatten(m.parameters()))
    opt=optim.AdamW(.003,weight_decay=.01)
    grad=nn.value_and_grad(m,loss)
    t=time.monotonic()
    print(base,num,mx.default_device(),flush=True)
    curves=[]
    def step(batch,lr):
        opt.learning_rate=lr
        val,g=grad(m,batch)
        g,_=optim.clip_grad_norm(g,1.)
        opt.update(m,g)
        return val
    if '--eager' not in sys.argv:
        opt.init(m.trainable_parameters())
        state=[m.state,opt.state]
        step=mx.compile(step,inputs=state,outputs=state)
    for i in range(len(batches)):
        lr=(.0005 if repair else .003)*min(1,(i+1)/(8 if repair else 40))*(.6+.4*math.cos(math.pi*i/len(batches)))
        val=step(train[indices[i]],mx.array(lr))
        mx.eval(val,m.parameters(),opt.state)
        if (i+1)%135==0 or i in (0,9) or i==len(batches)-1:
            assert math.isfinite(val.item())
            curves.append([i+1,val.item()])
            print(tag,width,seed,i+1,round(val.item(),4),round(time.monotonic()-t,1),flush=True)
    m.save_weights(str(base)+'.safetensors')
    result=dict(model=tag,width=width,seed=seed,params=num,epochs=epochs,device=str(mx.default_device()),curve=curves)
    for k,rs in data.items():result[k]=score(m,rs,trace)
    print('final',base,[(k,round(result[k]['acc'],4)) for k in data],flush=True)
    base.with_suffix('.json').write_text(json.dumps(result))
