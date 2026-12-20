"""Independent audit of train/test separation, forward labels and saved answers."""
from kin_cases import *
import csv
def readlines(name):
    return [json.loads(l) for l in (out/name).read_text().splitlines()]
def scores(name):
    with (out/name).open() as f:return list(csv.DictReader(f))
train=readlines('train.jsonl')
assert len(train)==1476
for r in train:
    a,b,t,u,d,q,y=r['ids']
    assert not any(excluded(x,v) for x,v in [(a,b),(a,q),(b,q)])
    assert y==(b if t==u and a==q else q)
examples=readlines('test.jsonl')
assert len(examples)==1728
records=scores('results.csv')
perm=scores('permutation.csv')
preds=readlines('predictions.jsonl')
assert len(records)==len(perm)==len(preds)==36
doc=['# 4,484パラメータでの関係合成','','[構造と検証条件](README.md) ・ [1件だけ変えてみる](index.html)','','各課題は144問。ID変更は毎回12個のIDを無作為に置換した別検査の3試行合計。順序を等分では再帰の合成率を0.5で固定。','','|課題|41|42|43|ID変更 / 432|順序を等分 / 432|','|---|---:|---:|---:|---:|---:|']
for i,path in enumerate(paths):
    cases=examples[i*144:i*144+144]
    for case in cases:
        state=case['question'][-1]
        steps=[state]
        for t in case['question'][-2::-1]:
            state=next(b for a,b,r in reversed(case['facts']) if state==a and t==r)
            steps.append(state)
        assert len(case['facts'])==29 and case['question'][:-1]==list(reversed(path))
        assert words[state]==case['answer'] and [words[v] for v in steps]==case['chain']
        assert any(excluded(a,b) for a,b in zip(steps,steps[1:]))
    indices=[i,i+12,i+24]
    for j in indices:
        rec=records[j]
        assert rec['task']==perm[j]['task']==path_name(path)
        assert int(rec['seed'])==preds[j]['seed']==int(perm[j]['seed'])
        for z,key in enumerate(('correct','symmetric','reverse_query','wrong_tags')):
            assert int(rec[key])==sum(words[p[z]]==c['answer'] for c,p in zip(cases,preds[j]['outputs'],strict=True))
    doc.append('|'.join(['',path_name(path),*[records[j]['correct'] for j in indices],str(sum(int(perm[j]['random_ids']) for j in indices)),str(sum(int(records[j]['symmetric']) for j in indices)),'']))
v=json.loads((out/'interventions.json').read_text())
assert len(v)==100
for ex in v:
    for j,scene in enumerate(ex['variants']):
        assert sum(a!=b for a,b in zip(ex['variants'][0],scene))==int(j!=0)
        assert target(scene,ex['q'],(O,P,L))==ex['answers'][j]
        assert (ex['answers'][j][-1]!=ex['answers'][0][-1])==(j!=0)
        assert all(pred[j]==ex['answers'][j][-1] for pred in ex['pred'])
print('base',sum(int(r['correct']) for r in records),'permuted',sum(int(r['random_ids']) for r in perm))
(out/'summary.md').write_text('\n'.join(doc)+'\n')
