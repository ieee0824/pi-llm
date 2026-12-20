"""Render the verified counts. Accuracies are unrounded for thresholds."""
from identity_data import dest
from relation_data import names
from statistics import mean
import csv,json
modes={'base':'従来','only':'照合問題のみ追加','alias':'仮名の加算のみ','drill':'照合＋仮名の加算','sphere':'照合＋6次元の仮名','ico':'照合＋3次元の仮名','extra':'同上・未収束時に追加学習'}
models={'tf':'Transformer','wm':'WhiteMatter'}
def pct(v):
    return f'{100*v:.1f}%'
doc=['# 4Kモデルと人物の同一性','', '[実験方法](README.md) ・ [問題の例とID](identity.jsonl) ・ [集計元](results.csv)','',
     '未知の人物6組で、箱の色を自力で答えた割合。各回576問、519問正解から90%以上。表の照合は箱の問題の最初の中間回答。単独は名前だけの24問。全組は既知の組も含む15,840問で、固定の名前ベクトルを使った条件で測定。','',
     '|方法|モデル|最終色の正解数（41 / 42 / 43）|最終色平均|90%以上|照合|単独|全組|','|---|---|---|---:|---:|---:|---:|---:|']
pairs=['## 未知ペアごとの箱の正解率','','各ペア96問、3回の平均。','','|方法|モデル|'+'|'.join(a+'・'+b for a,b in zip(names[::2],names[1::2]))+'|','|---|---|'+'---:|'*6]
allrows=[]
for mode,label in modes.items():
    with (dest/f'{mode}.csv').open() as f: rows=list(csv.DictReader(f))
    allrows+=rows
    for tag,name in models.items():
        rs=[r for r in rows if r['model']==tag]
        assert [int(r['seed']) for r in rs]==[41,42,43]
        def avg(k,n):
            return pct(mean(int(r[k])/n for r in rs))
        ys=[int(r['answer576']) for r in rs]
        doc.append('|'.join(['',label,name,' / '.join(map(str,ys)),avg('answer576',576),str(sum(y>=519 for y in ys))+'/3',avg('person576',576),avg('identity24',24),avg('full15840',15840) if rs[0]['full15840'] else '—','']))
        pairs.append('|'.join(['',label,name,*[avg(f'pair{i}_96',96) for i in range(6)],'']))
(dest/'summary.md').write_text('\n'.join(doc+['']+pairs)+'\n')
with (dest/'results.csv').open('w') as f:
    w=csv.DictWriter(f,fieldnames=list(allrows[0]))
    w.writeheader()
    w.writerows(allrows)
