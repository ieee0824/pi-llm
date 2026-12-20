"""Independent reverse audit of model outputs, with no MLX dependency."""
from pathlib import Path
from multi_data import test
import json,csv,statistics
dest=Path('ja/recurrent')
def read(name):
    with (dest/name).open() as f:return list(csv.DictReader(f))
results=read('results.csv')
controls=read('controls.csv')
pairs=read('order.csv')
expect={(n,k) for n in range(3,7) for k in (0,1,2,4,8,16)}|{(6,64),(6,256),(6,1000)}
assert len(results)==3*len(expect) and len(controls)==len(pairs)==9
doc=['# 再帰版の検証結果','','[実験条件](README.md) ・ [2つの入力の内部状態](index.html)','','## 最終色の正解数','','同じテストを3種類の重みで実行。各条件240場面。右端は箱の来歴を2回以上たどり、答えが最初の色と異なる場合に限った3試行の正解数。','','|人数|交換回数|各試行の問数|41|42|43|難問の正解数 / 延べ問数|','|---:|---:|---:|---:|---:|---:|---:|']
pred={s:json.loads(Path(f'build/recurrent/result_{s}.json').read_text()) for s in (41,42,43)}
for n,k in sorted(expect):
    rows=test(n,k)
    hard=[]
    for r in rows:
        q=r[-2]
        moves=0
        for j in range(len(r)-5,2*n-1,-2):
            a,b=r[j:j+2]
            if q==a or q==b:
                q=b if q==a else a
                moves+=1
        assert dict(zip(r[:2*n:2],r[1:2*n:2]))[q]==r[-1]
        hard.append(moves>=2 and q!=r[-2])
    counts=[]
    subset=0
    for seed in pred:
        y=pred[seed][f'{n}_{k}']
        ok=[a==r[-1] for a,r in zip(y,rows,strict=True)]
        record,=[z for z in results if (int(z['people']),int(z['swaps']),int(z['seed']))==(n,k,seed)]
        assert sum(ok)==int(record['correct']) and len(ok)==int(record['questions'])
        assert sum(all(ok[j:j+n]) for j in range(0,len(ok),n))==int(record['perfect240'])
        counts.append(str(sum(ok)))
        subset+=sum(a and b for a,b in zip(ok,hard))
    ratio=f'{subset} / {3*sum(hard)}' if any(hard) else '—'
    doc.append('|'.join(['',str(n),str(k),str(len(rows)),*counts,ratio,'']))
doc+=['','## 同じ重みで計算方法を変えたときの正解率','','順序と状態表現以外は同じ。正方向は左から先に作用、逆方向は右から先に作用。合成なしでは行列積を使わず2件の重み付き平均を取る。','','|人数|交換|正方向|等分|逆方向|合成なし|鋭さを1に固定|','|---:|---:|---:|---:|---:|---:|---:|']
for n,k in [(3,2),(4,4),(6,16)]:
    rs=[r for r in controls if int(r['people'])==n and int(r['swaps'])==k]
    assert len(rs)==3
    doc.append('|'.join(['',str(n),str(k),*[f"{statistics.mean(100*int(r[c])/int(r['questions']) for r in rs):.2f}%" for c in ('forward','symmetric','reverse','no_composition','unit_scale')],'']))
doc+=['','## 交換の順番だけを入れ替えた対照試験','','各試行の483組は161場面×3人。答えが変わる2つの順序で、両方の色が当たった組数を記録した。','','|順序の設定|41|42|43|','|---|---:|---:|---:|']
for tag,name in [('learned','学習値'),('symmetric','等分'),('forward','正方向')]:
    doc.append('|'.join(['',name,*[r['both_correct'] for r in pairs if r['condition']==tag],'']))
(dest/'summary.md').write_text('\n'.join(doc)+'\n')
print(len(results),'conditions verified',sum(int(r['correct']) for r in results),'/',sum(int(r['questions']) for r in results))
