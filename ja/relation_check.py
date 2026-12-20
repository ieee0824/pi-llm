"""Check the iterative WM approximation on supervised prefixes against exact KV."""
import sys,os,json
from pathlib import Path
os.environ['PI_LLM_RELATION']=sys.argv[1]
os.environ['PI_LLM_TRACE']='1'
from train import mx,B
from context_eval import Ten,hidden,logits
from relation_data import dataset,O
r=dataset()['train']
def reference(x):
    a=int(x[10]==x[4])
    return x[:-1]+[22+a,22+(a^int(x[8]==20)),x[-1]]
batch=mx.array([reference(x) for x in r[::27]])
assert len(batch)==B
m=Ten()
m.load_weights(str(O/'trace40'/('wm_'+sys.argv[1]+'_41.safetensors')))
correct=batch[:,-3:]
ref=logits(m,hidden(m,batch[:,:-1],True)[:,-3:])
print('exact',sys.argv[1],mx.mean(mx.argmax(ref,axis=-1)==correct,axis=0).tolist())
for k in (0,1,2,5):
    pred=m.cyclic(batch,'trace',warmup=k)
    err=mx.abs(ref-pred).max().item()
    print('sweeps',k+2,'teacher',mx.mean(mx.argmax(pred,axis=-1)==correct,axis=0).tolist(),'max err',err)
    if k==5:assert err<.005
