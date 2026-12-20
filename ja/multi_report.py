"""Render metrics from the model predictions. Run from the repository root."""
import csv
from statistics import mean
from multi_data import out
modes={'direct':'全文・色のみ','step':'分割・固定','rotate':'分割・回転'}
models={'tf':'Transformer','wm':'WhiteMatter'}
def read(k):
    with (out/f'{k}.csv').open() as f:return list(csv.DictReader(f))
def pct(x):return f'{x*100:.2f}%'
doc=['# 4Kモデルの複数回交換テスト','','[条件と実行方法](README.md) ・ [保存した予測で試す](index.html)','','## 3人・2回交換','','各試行の最終色の正解数。1試行720問、3試行で同じ問題を使用。全文・途中回答ではモデル自身が出力した2人の名前を使う。','','|方式|モデル|seed 41|42|43|平均|','|---|---|---:|---:|---:|---:|']
results={k:read(k) for k in modes}
trace=read('trace')
for mode,label in [('direct',modes['direct']),('trace','全文・途中回答'),('step',modes['step']),('rotate',modes['rotate'])]:
    for t,model in models.items():
        if mode=='trace':counts=[int(r['color']) for r in trace if r['model']==t]
        else:counts=[int(r['correct']) for r in results[mode] if r['model']==t and r['n']=='3' and r['swaps']=='2']
        assert len(counts)==3
        doc.append('|'.join(['',label,model,*map(str,counts),pct(mean(counts)/720),'']))
doc+=['','## 人数と交換回数ごとの平均正解率','','各場面で全員に質問。交換無視は常に元の色を答える基準。全文・色のみは3人・2回だけで学習したので、それ以外は入力形式や長さの変更を含む。','','|人数|交換|交換無視|全文 TF|全文 WM|固定 TF|固定 WM|回転 TF|回転 WM|','|---:|---:|---:|---:|---:|---:|---:|---:|---:|']
details=['## 6人・16回交換の内訳','','難問は質問相手から箱の来歴をたどって持ち主が2回以上変わり、最初と最後の色が異なる問題。未知同士は除外ペア同士の直接交換を含む場面。全員正解は場面内で全員の最終色を正解した割合。','','|方式|モデル|難問|未知同士|全員正解|','|---|---|---:|---:|---:|']
for n in (3,4,5,6):
    for k in (0,1,2,4,8,16):
        vals=[]
        for mode in modes:
            for t,model in models.items():
                rows=[r for r in results[mode] if int(r['n'])==n and int(r['swaps'])==k and r['model']==t]
                assert len(rows)==3
                def ratio(col,denom):
                    return pct(mean(int(r[col])/(int(r[denom]) if isinstance(denom,str) else denom) for r in rows))
                if not vals:vals.append(ratio('ignore_swaps','questions'))
                vals.append(ratio('correct','questions'))
                if (n,k)==(6,16):
                    details.append('|'.join(['',modes[mode],model,ratio('hard_correct','hard_n'),ratio('held_swap_correct','held_swap_n'),ratio('perfect240',240),'']))
        doc.append('|'.join(['',str(n),str(k),*vals,'']))
doc+=['']+details+['','## 1回分の入力の全件検査','','各行の値はseed 41、42、43の順。入力4トークンに対するモデルの最大確率出力を列挙した。','','|方式|モデル|交換 / 1,584|初期色の照合 / 864|','|---|---|---:|---:|']
for mode in ('step','rotate'):
    for t,model in models.items():
        rows=[r for r in results[mode] if r['model']==t and r['n']=='3' and r['swaps']=='0']
        doc.append('|'.join(['',modes[mode],model,*[' / '.join(r[c] for r in rows) for c in ('transition1584','lookup864')],'']))
doc+=['','## 6人で長い交換列を再生','','外部で逆順に提示し、モデルの保存済みの出力を順に使う。各条件1,440問。右端は1,000回のときの各試行の正解数。','','|方式|モデル|64回|256回|1,000回|正解数（41 / 42 / 43）|','|---|---|---:|---:|---:|---|']
for mode in ('step','rotate'):
    for t,model in models.items():
        vals=[]
        for k in (64,256,1000):
            counts=[int(r['correct']) for r in read('long') if r['mode']==mode and r['model']==t and int(r['swaps'])==k]
            assert len(counts)==3
            vals.append(pct(mean(counts)/1440))
        doc.append('|'.join(['',modes[mode],model,*vals,' / '.join(map(str,counts)),'']))
(out/'summary.md').write_text('\n'.join(doc)+'\n')
