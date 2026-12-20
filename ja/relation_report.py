"""Re-score saved greedy predictions against independent state labels."""
from relation_data import O,dataset,line,lex,split
from pathlib import Path
from collections import defaultdict
import csv,json,statistics
dest=Path('ja/relations')
dest.mkdir(exist_ok=True)
data=dataset()
def report():
    results=[];errors=[];logs=[]
    for f in sorted(O.glob('*/*.json')):
        d=json.loads(f.read_text())
        for part,examples in data.items():
            s=d[part]
            p=s['predictions']
            hits=[r[-1]==pred for r,pred in zip(examples,p,strict=True)]
            assert sum(hits)==s['hits'] and len(hits)==len(examples)
            valid=sum(pred in (r[2],r[6]) for r,pred in zip(examples,p))
            pos=s.get('generated_steps',[])
            middle=['','']
            if pos:
                middle=[statistics.mean(int(t[k]==22+(int(r[10]==r[4])^(k*int(r[8]==20)))) for t,r in zip(pos,examples,strict=True)) for k in range(2)]
            results.append([f.parent.name,d['model'],d['width'],d['params'],d['seed'],part,len(hits),sum(hits),s['acc'],s['keep'],s['swap'],valid/len(hits),s['all16'],*middle])
            for i,ex in enumerate(examples):
                if not hits[i]:
                    errors.append([f.parent.name,d['model'],d['width'],d['seed'],part,line(ex), (lex+['一人目','二人目'])[p[i]]])
                    break
        logs.append([f.parent.name,d['model'],d['width'],d['params'],d['seed'],*[round(d[k]['acc']*100,2) for k in data]])
    print('schedule model width params seed',*data)
    for row in logs:print(*row)
    for name,head,rs in [('results','schedule model width params seed split n correct accuracy stay swap either_color all16 person source',results),('mistakes','schedule model width seed split prompt_and_gold generated',errors)]:
        with (dest/(name+'.csv')).open('w') as f:
            w=csv.writer(f);w.writerow(head.split());w.writerows(rs)
    (dest/'splits.json').write_text(json.dumps(dict(tokens=lex+['一人目','二人目'],cells=split()),ensure_ascii=False))
    with (dest/'examples.jsonl').open('w') as f:
        for part,rs in data.items():
            for r in rs:
                person=int(r[10]==r[4])
                source=person^int(r[8]==20)
                f.write(json.dumps(dict(split=part,prompt=''.join(lex[t] for t in r[:-1]),question_person=person+1,original_box=source+1,answer=lex[r[-1]]),ensure_ascii=False)+'\n')
if __name__=='__main__':report()
