"""Full scenes containing competing facts; every scored path uses a held-out edge."""
from kin_data import *
O,L,P=rels
paths=[(O,),(L,),(P,),(P,P),(P,)*3,(P,)*5,(O,L),(P,L),(O,P),(O,P,L),(O,P,P,L),(O,)+(P,)*5+(L,)]
def target(scene,q,path):
    current={(a,t):b for a,b,t in scene}
    chain=[q]
    for t in path:chain.append(current[chain[-1],t])
    return chain
def generate(path,count=144):
    rng=random.Random(8801+paths.index(path))
    accepted=0
    while accepted<count:
        family=rng.sample(people,6)
        q=rng.choice(items) if path[0]==O else family[0]
        if path==(L,) and accepted%2:q=rng.choice(items)
        owner=family[0] if path[0]==O else rng.choice(people)
        final=[(i,owner if i==q else rng.choice(people),O) for i in items]
        final+=[(a,b,P) for a,b in zip(family,family[1:])]
        final+=[(i,rng.choice(places),L) for i in range(9)]
        chain=target(final,q,path)
        if not any(excluded(a,b) for a,b in zip(chain,chain[1:])):continue
        if path[-1]==L and len(path)>1 and target(final,q,[L])[-1]==chain[-1]:continue
        # Old values for every ownership and location. Keep each old before new.
        older=[(a,rng.choice([x for x in (people if t==O else places) if x!=b]),t)
               for a,b,t in final if t!=P]
        scene=final+older
        rng.shuffle(scene)
        for a,b,t in older:
            i=scene.index((a,b,t))
            j=next(k for k,(x,y,r) in enumerate(scene) if x==a and r==t and y!=b)
            if i>j:scene[i],scene[j]=scene[j],scene[i]
        assert len(scene)==29 and target(scene,q,path)==chain
        accepted+=1
        yield scene,q,chain
def path_name(path):return '→'.join(label[t] for t in path)
def example(scene,q,path,chain):
    return dict(task=path_name(path),prompt=''.join(describe(*f) for f in scene)+words[q]+''.join('の'+label[t] for t in path)+'は？',
                answer=words[chain[-1]],chain=[words[i] for i in chain],facts=scene,question=[*reversed(path),q])
if __name__=='__main__':
    with (out/'test.jsonl').open('w') as f:
        for path in paths:
            for scene,q,chain in generate(path):
                f.write(json.dumps(example(scene,q,path,chain),ensure_ascii=False)+'\n')
