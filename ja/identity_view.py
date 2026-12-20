"""Explore saved free-running answers on the unseen pairs."""
import json
from pathlib import Path
from identity_data import dest
from relation_data import dataset,lex
rs=dataset()['pair']
modes={'extra':'3次元・未収束時に追加学習','ico':'照合＋3次元の仮名','sphere':'照合＋6次元の仮名','drill':'照合＋仮名の加算','alias':'仮名の加算のみ','only':'照合問題のみ追加','base':'従来'}
runs=[]
for k in modes:
    for tag in ['tf','wm']:
        for seed in [41,42,43]:
            p=Path(f'build/identity/{k}/{tag}_{seed}.json' if k!='base' else f'build/relations/refine5/{tag}_8_{seed}.json')
            r=json.loads(p.read_text())['pair']
            runs.append([k,tag,seed,r['hits'],[step+[y] for step,y in zip(r['generated_steps'],r['predictions'],strict=True)]])
page="""<!doctype html><html lang=ja><meta charset=utf-8><meta name=viewport content="width=device-width, initial-scale=1"><title>4K 人物照合実験</title>
<style>
body{background:#f6f4ed;color:#12363b;font:16px/1.6 system-ui,sans-serif;max-width:1050px;margin:3% auto;padding:0 3%}section{background:white;padding:20px;border:1px solid #d8ded8;border-radius:12px;margin:18px 0;overflow:auto}
h1{font-size:clamp(24px,4vw,36px);margin:0}h2{font-size:19px;margin:0 0 8px}label,p{margin:8px 0}select,button{padding:6px 10px;font:inherit;color:inherit;background:#fff;border:1px solid #9bafac;border-radius:6px;cursor:pointer;margin:3px}button:hover,select:hover{background:#e8f4e9}table{border-collapse:collapse;font-variant-numeric:tabular-nums;white-space:nowrap;width:100%}td,th{text-align:right;border-bottom:1px solid #d8ded8;padding:7px}td:first-child,th:first-child{text-align:left}b{color:#007454}strong{color:#b34021}small{color:#486367}#q{font-size:19px;padding:12px;background:#f0f4f3;border-radius:6px}#top td:not(:first-child){background:linear-gradient(90deg,#d6eee4 var(--w),transparent var(--w))}
</style><small>PI-LLM　/　4K　/　人物照合</small><h1>初めて顔を合わせた二人の箱</h1>
<section><h2>未知の6組での最終正解率</h2><table id=top></table>
<small>各576問・初期値3通りの平均。3次元の仮名は65周、追加学習は学習正解率95%未満の場合にさらに30周。それ以外は45周。3次元と6次元の条件では評価時に固定の名前ベクトルを使う。</small></section>
<section><h2>保存した予測を比べる</h2><label>学習条件 <select id=mode></select></label><label>人物 <select id=pair></select></label>
<p id=q></p><button id=who>質問相手を変更</button><button id=swap>交換の有無</button><button id=color>色を交換</button><button id=order>登場順を反転</button><button id=next>別の色の組へ</button>
<p id=gold></p><table id=out></table>
<p><small>一人目・二人目は登場順。質問相手、箱の元の持ち主、色の順にモデルが生成。○はその段階の正解。右端は選択中のペア96問で最終色を当てた割合。</small></p></section>
<script>
const [rows,words,modes,runs]=DATA,get=id=>document.getElementById(id),tags=['tf','wm'],model=t=>t==='tf'?'Transformer':'WhiteMatter',pct=v=>(100*v).toFixed(1)+'%';
let i=0;
get('mode').innerHTML=Object.entries(modes).map(([k,v])=>'<option value="'+k+'">'+v+'</option>').join('');
get('pair').innerHTML=Array.from({length:6},(_,j)=>'<option value="'+j+'">'+words[2*j]+'・'+words[2*j+1]+'</option>').join('');
get('top').innerHTML='<tr><th>教材と名前表現</th><th>Transformer · 4,120</th><th>WhiteMatter · 4,484</th></tr>'+Object.keys(modes).reverse().map(k=>'<tr><td>'+modes[k]+'</td>'+tags.map(t=>{let s=pct(runs.filter(r=>r[0]===k&&r[1]===t).reduce((s,r)=>s+r[3],0)/1728);return '<td style="--w:'+s+'">'+s+'</td>'}).join('')+'</tr>').join('');
function draw(){
let a=Number(get('pair').value)*96,r=rows[a+i],gold=[22+Number(r[10]===r[4]),22+Number(r[12]===r[6]),r[12]];
get('q').textContent=r.slice(0,12).map(t=>words[t]).join('')+'＿＿。';
get('gold').textContent='正解　'+gold.map(y=>words[y]).join(' → ');
get('out').innerHTML='<tr><th>モデル</th><th>seed</th><th>質問相手</th><th>元の持ち主</th><th>最終色</th><th>このペア</th></tr>'+runs.filter(r=>r[0]===get('mode').value).map(([k,t,s,n,p])=>'<tr><td>'+model(t)+'</td><td>'+s+'</td>'+p[a+i].map((y,j)=>'<td>'+(y===gold[j]?'<b>'+words[y]+' ○</b>':'<strong>'+words[y]+' ×</strong>')+'</td>').join('')+'<td>'+pct(p.slice(a,a+96).filter((y,j)=>y[2]===rows[a+j][12]).length/96)+'</td></tr>').join('')}
for(let [id,n] of Object.entries({who:1,swap:2,color:4,order:13}))get(id).onclick=()=>{i^=n;draw()};
get('next').onclick=()=>{i=(i+16)%96;draw()};get('pair').onchange=get('mode').onchange=draw;draw()
</script></html>"""
(dest/'index.html').write_text(page.replace('DATA',json.dumps([rs,lex+['一人目','二人目'],modes,runs],ensure_ascii=False,separators=(',',':'))))
