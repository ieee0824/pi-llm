"""Summarize all runs with variation and the separate intervention."""
import csv,statistics,json
from pathlib import Path
from relation_data import O,dataset,names
dest=Path('ja/relations')
data=dataset()
rows=list(csv.DictReader((dest/'results.csv').open()))
def group(mode,width,model,part):
    return sorted([r for r in rows if r['schedule']==mode and int(r['width'])==width and r['model']==model and r['split']==part],key=lambda r:r['seed'])
def fmt(x):
    return f'{x*100:.1f}%'
def avg(rs,key='accuracy'):
    return fmt(statistics.mean(float(r[key]) for r in rs))
models={'tf':'Transformer','wm':'WhiteMatter'}
doc=['# 箱の交換の実測値','','[実験条件と再実行](README.md) ・ [問題ごとの予測](index.html)','','## 中間回答を教え、さらに5周学習した結果','','各行の正解率は試行平均。通過数は未知の人物ペアと未知の人物・色の両区分で90%以上になった回数。「16問完答」は未知の人物ペアで、質問相手や交換の有無などを変えた16問に全問正解した組の割合。','','|モデル|パラメータ|未知の人物ペア（seed順）|同平均|未知の人物・色|両方未知|16問完答|通過数|','|---|---:|---|---:|---:|---:|---:|---:|']
diag=['## 質問相手の登場順だけを外から指定した診断','','未知の人物ペア576問で第1段階だけを置き換え、残り2段階をモデルが生成。正しい順番を教えた場合と、あえて逆を教えた場合の最終色正解率。通常の成績や通過判定には含めない。','','|モデル|幅|指定なし|正しい順番|逆の順番|','|---|---:|---:|---:|---:|']
per=['## 未知の人物ペア別の正解率','','各ペアは96問。表は追加学習後の試行平均。','','|モデル|幅|'+'|'.join(a+'・'+b for a,b in zip(names[::2],names[1::2]))+'|','|---|---:|'+'---:|'*6]
for width in [8,16,32,64]:
    probe=list(csv.DictReader((dest/f'probe_{width}.csv').open()))
    for tag,name in models.items():
        pair,color,both=[group('refine5',width,tag,k) for k in ('pair','color','both')]
        passes=sum(min(float(p['accuracy']),float(c['accuracy']))>=.9 for p,c in zip(pair,color,strict=True))
        doc.append('|'.join(['',name,f"{int(pair[0]['params']):,}",' / '.join(fmt(float(p['accuracy'])) for p in pair),avg(pair),avg(color),avg(both),avg(pair,'all16'),f'{passes}/{len(pair)}','']))
        pr=[r for r in probe if r['model']==tag]
        assert [(r['seed'],r['free_correct']) for r in pr]==[(r['seed'],r['correct']) for r in pair]
        diag.append('|'.join(['',name,str(width),*[fmt(statistics.mean(int(r[k])/int(r['n']) for r in pr)) for k in ('free_correct','given_person_correct','inverted_person_correct')],'']))
        groups=[[] for _ in range(6)]
        for p in pair:
            answers=json.loads((O/'refine5'/f"{tag}_{width}_{p['seed']}.json").read_text())['pair']['predictions']
            for row,y in zip(data['pair'],answers,strict=True):
                groups[row[0]//2].append(y==row[-1])
        assert all(len(g)==96*len(pair) for g in groups)
        per.append('|'.join(['',name,str(width),*[fmt(statistics.mean(g)) for g in groups],'']))
doc+=['','幅8、16、64はseed 41、42、43。幅32はseed 41のみ。','']+diag+['']+per
doc+=['','## 同じseed 41での教え方の比較','','未知の人物ペアの正解率。幅ごとに同じ教材・乱数条件で比較した。','','|モデル|幅|色だけ|中間回答あり|さらに5周|','|---|---:|---:|---:|---:|']
for width in [8,16,32,64]:
    for tag,name in models.items():
        doc.append('|'.join(['',name,str(width),*[fmt(float(group(k,width,tag,'pair')[0]['accuracy'])) for k in ('e40','trace40','refine5')],'']))
(dest/'summary.md').write_text('\n'.join(doc)+'\n')
