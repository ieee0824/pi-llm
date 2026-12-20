"""Diagnose unseen symbol-role combinations by exhaustive local enumeration."""
from kin_model import mx,KinWM
from kin_data import *
import csv
with (out/'audit.csv').open('w') as f:
    w=csv.writer(f,lineterminator='\n')
    w.writerow('seed source value relation asked query expected predicted'.split())
    for seed in (41,42,43):
        model=KinWM()
        model.load_weights(str(out/f'wm_{seed}.safetensors'))
        fs=[(a,b,t) for a,b,t in product(range(12),range(12),rels) if a!=b]
        pred=mx.argmax(model.encode(mx.array([fs])),axis=-1).reshape(-1).tolist()
        errors=0
        for ((a,b,t),u,q),y in zip(product(fs,rels,range(12)),pred,strict=True):
            ans=b if a==q and t==u else q
            if y!=ans:
                w.writerow([seed,a,b,t,u,q,ans,y])
                errors+=1
        print(seed,errors,len(pred))
