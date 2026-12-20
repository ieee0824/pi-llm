"""Recompute scores from predicted IDs and independently reconstructed test labels."""
from pathlib import Path
import csv,json,statistics,math,collections
from kin_data import words,held,local
d=Path('ja/mix4')
rows=[json.loads(s) for s in (d/'test.jsonl').read_text().splitlines()]
assert len(rows)==1728
old={r['prompt'] for r in map(json.loads,Path('ja/kin/test.jsonl').read_text().splitlines())}
assert len({r['prompt'] for r in rows}-old)==len(rows)
for pool in local():
    for a,b,t,u,sep,q,y in pool:
        assert all(tuple(sorted(pair)) not in held for pair in ((a,b),(a,q),(b,q)))
        assert y==(b if a==q and t==u else q)
for r in rows:
    state=r['question'][-1]
    unseen=False
    for t in r['question'][-2::-1]:
        dest=next(b for a,b,k in reversed(r['facts']) if a==state and k==t)
        unseen|=tuple(sorted((state,dest))) in held
        state=dest
    assert unseen and words[state]==r['answer']
seeds=(41,42,43)
def csvs(prefix):
    return [z for s in seeds for z in csv.DictReader((d/f'{prefix}_{s}.csv').open())]
logs=csvs('results')
stress=csvs('stress')
answers={s:json.loads((d/f'answers_{s}.json').read_text()) for s in seeds}
tasks=list(dict.fromkeys(r['task'] for r in rows))
methods=list(answers[41])
assert len(logs)==360 and len(tasks)==12
for r in logs:
    s=int(r['seed'])
    ys=answers[s][r['method']]
    ok=[words[y]==ex['answer'] for y,ex in zip(ys,rows,strict=True) if ex['task']==r['task']]
    assert len(ok)==144 and sum(ok)==int(r['correct'])
for r in stress:
    if r['condition']=='regular' and r['alpha']=='1':
        orig=next(z for z in logs if all(r[k]==z[k] for k in ['seed','method','task']))
        assert r['correct']==orig['correct']
def pct(x):return f'{100*x:.2f}%'
def rate(arr):return sum(int(r['correct']) for r in arr)/sum(int(r['n']) for r in arr)
def group(method,ts=tasks[6:],ss=seeds):
    return [r for r in logs if r['method']==method and r['task'] in ts and int(r['seed']) in ss]
doc=['# 独立学習した専門モデルの混合','','[方法・再現手順](README.md) ・ [予測を見る](index.html)','','## 3試行の比較','','異種は所有・場所・親のうち2種類以上を使う864問。3種類すべてを使うのはそのうち432問。対数損失は異種問題での正解確率の負の自然対数の平均で、小さいほどよい。','','|方式|1段階|親の反復|異種|3種類すべて|異種の対数損失|','|---|---:|---:|---:|---:|---:|']
for m in methods:
    mixed=group(m)
    doc.append('|'.join(['',m,*[pct(rate(group(m,t))) for t in (tasks[:3],tasks[3:6],tasks[6:],tasks[9:])],f"{statistics.mean(float(r['nll']) for r in mixed):.5f}",'']))
doc+=['','## 異種の正解数（各864問）','','|方式|41|42|43|IDを入れ替えた場合の平均|','|---|---:|---:|---:|---:|']
for m in 'ABCD':
    counts=[sum(int(r['correct']) for r in group(m,ss=[s])) for s in seeds]
    doc.append('|'.join(['',m,*map(str,counts),pct(rate([r for r in stress if r['condition']=='rekey' and r['method']==m])),'']))
doc+=['','## 経路別の正解率','','|経路|A|B|C|D|','|---|---:|---:|---:|---:|']
for t in tasks:doc.append('|'.join(['',t,*[pct(rate(group(m,[t]))) for m in 'ABCD'],'']))
doc+=['','## 混合比を変えた結果','','ルーターの重みと均等配分を補間。担当モデルの比率は3関係・3試行の平均。DはKV共有も行う。','','|学習配分の係数|担当比率 C|異種 C|担当比率 D|異種 D|','|---:|---:|---:|---:|---:|']
for a in [0,.25,.375,.5,.625,.75,.875,1]:
    line=[str(a)]
    for m in 'CD':
        weights=[json.loads((d/f'{m}_{s}.json').read_text())['weights'] for s in seeds]
        val=statistics.mean(w[i][i] for w in weights for i in range(3))
        z=[r for r in stress if r['condition']=='regular' and r['method']==m and float(r['alpha'])==a]
        assert len(z)==18
        line.extend([pct((1-a)/3+a*val),pct(rate(z))])
    doc.append('|'.join(['',*line,'']))
(d/'summary.md').write_text('\n'.join(doc)+'\n')
print('verified',len(logs),len(stress))
