from kin_model import KinWM,mx
from kin_cases import *
from mlx.utils import tree_flatten
import csv,time
def predict(m,scene,x):
    z=m.encode(scene)
    vals=[m.read(z,x),m.read(z,x,order=.5),m.read(z,x,reverse_path=True)]
    # Interchange the relation tags of all facts, leaving the question unchanged.
    other=scene.at[:,:,2].add(mx.where(scene[:,:,2]==P,-2,1))
    vals.append(m(other,x))
    return mx.argmax(mx.stack(vals),axis=-1).T.tolist()
with (out/'results.csv').open('w') as f,(out/'predictions.jsonl').open('w') as g:
    w=csv.writer(f,lineterminator='\n')
    w.writerow('seed task hops n correct symmetric reverse_query wrong_tags'.split())
    for seed in (41,42,43):
        model=KinWM()
        model.load_weights(str(out/f'wm_{seed}.safetensors'))
        assert sum(p.size for _,p in tree_flatten(model.parameters()))==4484
        for path in paths:
            rs=list(generate(path))
            preds=[]
            for i in range(0,len(rs),24):
                scene,q,chain=zip(*rs[i:i+24])
                preds+=predict(model,mx.array(scene),mx.array([[*reversed(path),v] for v in q]))
            hits=[sum(p[j]==r[2][-1] for p,r in zip(preds,rs,strict=True)) for j in range(4)]
            w.writerow([seed,path_name(path),len(path),len(rs),*hits]);f.flush()
            print(seed,path_name(path),*hits,flush=True)
            g.write(json.dumps(dict(seed=seed,path=path,outputs=preds))+'\n')
