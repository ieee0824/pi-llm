"""No external reversal during inference. The two intermediate names are generated."""
import os,csv,json
os.environ.update(PI_LLM_RELATION='8',PI_LLM_TRACE='1',PI_LLM_REL_LENGTH='14')
from train import Model
from ten_model import Ten
from relation_score import score
from multi_data import work,test,out,trace_labels
rs=test(3,2)
with (out/'trace.csv').open('w') as f:
    w=csv.writer(f,lineterminator='\n')
    w.writerow('model seed n first second color'.split())
    for tag in ['tf','wm']:
        for seed in (41,42,43):
            m=(Model if tag=='tf' else Ten)()
            base=work/f'trace_{tag}_{seed}'
            m.load_weights(str(base)+'.safetensors')
            s=score(m,rs)
            pred=[a+[y] for a,y in zip(s['generated_steps'],s['predictions'])]
            row=[tag,seed,len(rs),*[sum(p[i]==trace_labels(r)[12+i] for p,r in zip(pred,rs)) for i in range(3)]]
            base.with_suffix('.json').write_text(json.dumps(pred))
            w.writerow(row)
            print(*row)
