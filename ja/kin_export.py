"""Export all 4484 FP32 parameters from the multilayer relation model."""
from pathlib import Path
import json,struct,math
from kin_data import words
with open('ja/kin/wm_42.safetensors','rb') as f:
    meta=json.loads(f.read(int.from_bytes(f.read(8),'little')))
    buf=f.read()
def get(k):
    d=meta.pop(k)
    assert d['dtype']=='F32'
    a,b=d['data_offsets']
    return struct.unpack('<%df'%((b-a)//4),buf[a:b])
def array(name,dim,values):
    assert math.prod(dim)==len(values)
    it=iter(values)
    def emit(d):
        if not d:return float(next(it)).hex()+'f'
        return '{'+','.join(emit(d[1:]) for _ in range(d[0]))+'}'
    print('static const float '+name+''.join('[%d]'%d for d in dim)+'='+emit(dim)+';')
def grouped(name,shape,keys):
    array(name,shape,[v for k in keys for v in get(k)])
array('embedding',[24,8],get('embed.weight'))
array('final_norm',[8],get('final.weight'))
array('boundary',[2,2,4],get('boundary'))
for k,n in [('att',8),('ff',8),('q',64),('out',64),('up',192),('gate',192),('down',192)]:
    grouped('layer_'+k,[5,n],[f'layers.{i}.{k}.weight' for i in range(5)])
for name,suffix,n in [('pre','pre.weight',8),('post','post.weight',8),('bias','router.bias',10),('router','router.weight',240)]:
    grouped(name,[2,n],[f'{k}mix.{suffix}' for k in 'kv'])
grouped('project',[2,2,32],[f'{k}mix.proj.{i}.weight' for k in 'kv' for i in range(2)])
grouped('kn',[2,4],[f'kn.{i}.weight' for i in range(2)])
assert not any(meta.values()) and len(buf)==4484*4
for name,func in [('rcos',math.cos),('rsin',math.sin)]:
    array(name,[6,2],[func(i*f) for i in range(6) for f in (1,.01)])
print('static const char *const labels[]={'+','.join(json.dumps(s,ensure_ascii=False) for s in words)+'};')
