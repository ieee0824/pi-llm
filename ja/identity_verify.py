"""Replay the saved models on the same held-out prompts and on identity alone."""
import os,sys,json,csv,math
from pathlib import Path
from itertools import combinations
os.environ.update(PI_LLM_RELATION='8',PI_LLM_TRACE='1')
from identity_data import exercise,codebook,ico,dest
from relation_data import dataset,cell
from train import mx,Model
from ten_model import Ten
from context_eval import hidden,logits
from relation_score import score
data=dataset()
# Check disjointness on name IDs, ignoring order, color, event and query.
pairs=lambda rs:{tuple(sorted((r[0],r[4]))) for r in rs}
assert len(pairs(data['train']))==60 and len(pairs(data['pair']))==6
assert not pairs(data['train']) & pairs(data['pair'])
solo=sorted({tuple(exercise(r)[:13]) for r in data['pair']})
assert len(solo)==24
universe=[r for a,b in combinations(range(12),2) for u,v in combinations(range(12,18),2) for r in cell((a,b,u,v))]
assert len(universe)==15840
def verify(mode):
    folder=Path('build/identity')/mode
    records=[]
    for tag in ['tf','wm']:
        for seed in (41,42,43):
            p=(Path('build/relations/refine5')/f'{tag}_8_{seed}' if mode=='base' else folder/f'{tag}_{seed}')
            d=json.loads(p.with_suffix('.json').read_text())
            m=(Model if tag=='tf' else Ten)()
            m.load_weights(str(p.with_suffix('.safetensors')))
            if mode in ('ico','sphere','extra'):
                fixed=mx.array((ico if mode in ('ico','extra') else codebook)(seed))
                assert mx.abs(m.embed.weight[:12]-fixed).max().item()<1e-6
            solo_guess=mx.argmax(logits(m,hidden(m,mx.array(solo)[:,:12])),axis=-1).tolist()
            direct=sum(y==r[12] for y,r in zip(solo_guess,solo,strict=True))
            s=score(m,data['pair'])
            assert s['predictions']==d['pair']['predictions'] and s['generated_steps']==d['pair']['generated_steps']
            person=sum(t[0]==22+int(r[10]==r[4]) for t,r in zip(s['generated_steps'],data['pair'],strict=True))
            groups=[sum(r[-1]==y for y,r in zip(s['predictions'],data['pair']) if r[0]//2==j) for j in range(6)]
            assert sum(groups)==s['hits']
            full=''
            if mode in ('ico','sphere','extra'):
                # All 66 possible code pairs and all 15 pairs of distinct colors.
                full=score(m,universe,batch_size=1024)['hits']
            record=[mode,tag,seed,d['params'],direct,person,s['hits'],s['all16'],d['color']['acc'],d['both']['acc'],d['train']['acc'],*groups,full]
            print(*record,flush=True)
            records.append(record)
    with (dest/f'{mode}.csv').open('w') as f:
        w=csv.writer(f)
        w.writerow('mode model seed params identity24 person576 answer576 all16 color both train pair0_96 pair1_96 pair2_96 pair3_96 pair4_96 pair5_96 full15840'.split())
        w.writerows(records)
for mode in sys.argv[1:]:verify(mode)
