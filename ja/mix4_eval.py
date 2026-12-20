"""Score fresh scenes. Cache all local network probabilities, never gold labels."""
from mix4_connect import load,experts,combine,prefix
from mix4_base import mx,dest
from kin_cases import paths,generate,example,facts,rels,path_name,excluded
from context_eval import hidden
import sys,json,csv,math
from itertools import product
from pathlib import Path

def cases():
    rows=[]
    for path in paths:
        for scene,q,chain in list(generate(path,288))[144:]:
            assert any(excluded(a,b) for a,b in zip(chain,chain[1:]))
            rows.append(example(scene,q,path,chain))
    return rows

def build(seed,all_pairs=False):
    a=load('A',seed)
    ms=[load(t,seed) for t in 'OLP']
    settings=[json.loads((dest/f'{k}_{seed}.json').read_text()) for k in 'CD']
    rc,rd=[mx.array(info['scores']) for info in settings]
    bridge=mx.array(settings[1]['bridge'])
    fs=[(i,j,t) for i,j,t in product(range(12),range(12),rels) if i!=j] if all_pairs else list(facts())
    x=mx.array([[i,j,t,u,18,q] for (i,j,t),u,q in product(fs,rels,range(12))])
    kv=mx.stack([prefix(m,x) for m in ms],axis=1)
    single=mx.softmax(a.final(hidden(a,x))@a.embed.weight[:12].T,axis=-1)
    base=experts(ms,x,kv)
    crossed=experts(ms,x,kv,bridge)
    assert mx.abs(base-crossed).max().item()>1e-6
    conditions=dict(A=single,B=base.mean(axis=1),C=combine(base,x,rc),D=combine(crossed,x,rd),
                    D_noKV=combine(base,x,rd),D_uniform=crossed.mean(axis=1),
                    O=base[:,0],L=base[:,1],P=base[:,2])
    # KinWM.read uses softmax(scale*z). Feed log probabilities and scale=1.
    tables={k:mx.log(v+1e-25).reshape(len(fs),3,12,12) for k,v in conditions.items()}
    mx.eval(tables)
    return a,dict(zip(fs,range(len(fs)))),tables

def evaluate(seed,rows):
    m,ids,tables=build(seed)
    # Previous architecture's common order prior, fixed for all four arms.
    c=mx.array([math.log(.9995/.0005)/4,0.])
    logs=[]
    answers={k:[] for k in [*tables,'final_mean']}
    for i,path in enumerate(paths):
        batch=rows[144*i:144*(i+1)]
        ix=mx.array([[ids[tuple(f)] for f in r['facts']] for r in batch])
        query=mx.array([r['question'] for r in batch])
        gold=[r['chain'][-1] for r in batch]
        from kin_data import words
        pred={k:m.read(table[ix],query,c) for k,table in tables.items()}
        pred['final_mean']=(pred['O']+pred['L']+pred['P'])/3
        matrix=mx.stack(list(pred.values()))
        choices=mx.argmax(matrix,axis=-1).tolist()
        indices=mx.array([words.index(y) for y in gold])
        losses=(-mx.log(mx.maximum(matrix[:,mx.arange(len(batch)),indices],1e-20))).mean(axis=1).tolist()
        hits=[]
        for k,ys,loss in zip(pred,choices,losses,strict=True):
            answers[k]+=ys
            correct=sum(words[y]==g for y,g in zip(ys,gold,strict=True))
            hits.append(correct)
            logs.append([seed,k,path_name(path),len(path),len(set(path)),len(batch),correct,loss])
        print(seed,path_name(path),*hits,flush=True)
    (dest/f'answers_{seed}.json').write_text(json.dumps(answers,separators=(',',':')))
    with (dest/f'results_{seed}.csv').open('w') as f:
        w=csv.writer(f,lineterminator='\n')
        w.writerow('seed method task hops relations n correct nll'.split())
        w.writerows(logs)

if __name__=='__main__':
    rows=cases()
    (dest/'test.jsonl').write_text(''.join(json.dumps(r,ensure_ascii=False,separators=(',',':'))+'\n' for r in rows))
    for seed in map(int,sys.argv[1:]):evaluate(seed,rows)
