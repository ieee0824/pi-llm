"""Counterfactual diagnostic. Supply a correct or inverted first step only."""
import csv, json, os, sys
from pathlib import Path
from relation_data import dataset, O
width=int(sys.argv[1])
os.environ.update(PI_LLM_RELATION=str(width),PI_LLM_TRACE='1')
from train import mx, Model
from context_eval import hidden, logits, Ten

def roll(m,rs,flip):
    ctx=mx.array([r[:-1]+[22+(int(r[10]==r[4])^flip)] for r in rs])
    for _ in range(2):
        guess=mx.argmax(logits(m,hidden(m,ctx)),axis=-1)
        ctx=mx.concatenate([ctx,guess[:,None].astype(mx.int32)],axis=1)
    return guess.tolist()

rs=dataset()['pair']
out=Path(f'ja/relations/probe_{width}.csv')
with out.open('w') as f:
    writer=csv.writer(f)
    writer.writerow('model width seed n free_correct given_person_correct inverted_person_correct followed_first_step'.split())
    for path in sorted((O/'refine5').glob(f'*_{width}_*.json')):
        d=json.loads(path.read_text())
        m=(Ten if d['model']=='wm' else Model)()
        m.load_weights(str(path.with_suffix('.safetensors')))
        def count(pred):
            return sum(a==r[-1] for a,r in zip(pred,rs,strict=True))
        free=d['pair']['predictions']
        assert count(free)==d['pair']['hits']
        predictions=[roll(m,rs,i) for i in range(2)]
        followed=sum(y==r[2+4*((st[0]-22)^int(r[8]==20))] for y,st,r in
                     zip(free,d['pair']['generated_steps'],rs,strict=True) if st[0] in (22,23))
        row=[d['model'],width,d['seed'],len(rs),count(free),*map(count,predictions),followed]
        writer.writerow(row)
        print(*row,flush=True)
