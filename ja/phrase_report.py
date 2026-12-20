"""Reconstruct reference sentences from prompts and audit the split."""
import json,re
from phrase_data import *
rows=list(map(json.loads,(out/'generated_41.jsonl').read_text().splitlines()))
assert len(rows)==len(set(r['prompt'] for r in rows))==960
seen=set()
for group,n in [('train',12000),('gate',1024)]:
    seen.update((y[2],y[0],y[4]) for p,y,_ in dataset(group,n))
for r in rows:
    p=r['prompt']
    who={p[0]:p[4],p[6]:p[10]}[p[28]]
    when=times[times.index(p[35])+(1 if p[37]=='次' else -1)]
    where=dict(zip(p[12:27:4],p[14:27:4]))[when]
    assert (who,when,where) not in seen
    assert r['answer']==when+'、'+who+'は'+where+'で'+acts[where]+('た。' if '日記' in p else 'る。')
lines=['# 生成の検証結果','','960入力、正解文は'+str(len(set(r['answer'] for r in rows)))+'種類。各欄は独立に一致した件数。文型は時刻・人名・場所・動作・語尾が所定の語彙と形式に収まるかを検査し、意味の整合性は問わない。','','|方式|全文|文型|時刻|人物|場所|動作と語尾|','|---|---:|---:|---:|---:|---:|---:|']
pat=re.compile(f'[{times}]、[{people}]は[{places}]で('+ '|'.join(acts.values())+')[たる]。')
for key in list(rows[0])[2:]:
    pairs=[(r[key],r['answer']) for r in rows]
    counts=[sum(x==y for x,y in pairs),sum(bool(pat.fullmatch(x)) for x,y in pairs)]
    counts.extend(sum(x[i:i+1]==y[i] for x,y in pairs) for i in (0,2,4))
    counts.append(sum(x[6:]==y[6:] for x,y in pairs))
    lines.append('|'+key+'|'+'|'.join(map(str,counts))+'|')
(out/'summary.md').write_text('\n'.join(lines)+'\n')
print(*lines,sep='\n')
