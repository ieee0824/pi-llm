"""Role permutation test. Identical query and fact structure with re-keyed entities."""
from kin_model import mx,KinWM
from kin_cases import *
import csv
with (out/'permutation.csv').open('w') as f:
    w=csv.writer(f,lineterminator='\n')
    w.writerow('seed task n random_ids'.split())
    for seed in (41,42,43):
        m=KinWM()
        m.load_weights(str(out/f'wm_{seed}.safetensors'))
        rng=random.Random(55222)
        for path in paths:
            rs=[]
            for scene,q,chain in generate(path):
                perm=rng.sample(range(12),12)
                rs.append(([(perm[a],perm[b],r) for a,b,r in scene],[*reversed(path),perm[q]],perm[chain[-1]]))
            hits=0
            for j in range(0,len(rs),24):
                x,q,y=map(mx.array,zip(*rs[j:j+24]))
                hits+=(mx.argmax(m(x,q),axis=-1)==y).sum().item()
            w.writerow([seed,path_name(path),len(rs),hits])
            print(seed,path_name(path),hits,flush=True)
