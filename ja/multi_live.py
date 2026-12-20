"""Cross-check cached outputs by executing a 16-swap batch on the MLX models."""
import os,json
os.environ.update(PI_LLM_RELATION='8',PI_LLM_TRACE='1',PI_LLM_REL_LENGTH='4')
from train import mx,Model
from ten_model import Ten
from context_eval import logits,hidden
from multi_data import work,out,test
rs=test(6,16)[:120]
for path in sorted(out.glob('*_*_*.json')):
    mode,tag,seed=path.stem.split('_')
    m=(Model if tag=='tf' else Ten)()
    m.load_weights(str(work/(path.stem+'.safetensors')))
    states=[r[-2] for r in rs]
    lut={(a,b,q):y for a,b,q,y in json.loads(path.read_text())}
    for i in [*range(42,11,-2),*range(0,12,2)]:
        active=[j for j,q in enumerate(states) if 0<=q<12]
        if not active:break
        x=[[rs[j][i],rs[j][i+1],18,states[j]] for j in active]
        y=mx.argmax(logits(m,hidden(m,mx.array(x))),axis=-1).tolist()
        for j,v,(a,b,_,q) in zip(active,y,x):
            assert v==lut[a,b,q],(path,j,i,v,lut[a,b,q])
            states[j]=-1 if i>=12 and v>=12 else v
    print(path.stem,sum(s==r[-1] for s,r in zip(states,rs)),len(rs))
