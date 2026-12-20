"""Intervene on one local logit vector identified by the exhaustive audit."""
from kin_model import KinWM,mx
from kin_cases import *
m=KinWM()
m.load_weights(str(out/'wm_41.safetensors'))
rng=random.Random(55222)
log=[]
for path in paths:
    for i,(scene,q,chain) in enumerate(generate(path)):
        perm=rng.sample(range(12),12)
        f=[(perm[a],perm[b],r) for a,b,r in scene]
        if path not in [(O,),(O,P)] or (7,8,O) not in f:continue
        x=mx.array([[*reversed(path),perm[q]]])
        z=m.encode(mx.array([f]))
        y=mx.argmax(m.read(z,x),axis=-1).item()
        if y==perm[chain[-1]]:continue
        for j,fact in enumerate(f):
            if fact==(7,8,O):
                z[0,j,0,0,:]=mx.array([50.]+[-50.]*11)
        fixed=mx.argmax(m.read(z,x),axis=-1).item()
        log.append(dict(task=path_name(path),index=i,start=perm[q],expected=perm[chain[-1]],predicted=y,after=fixed))
print(log)
(out/'diagnosis.json').write_text(json.dumps(log,ensure_ascii=False))
