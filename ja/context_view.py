"""Build a self-contained, offline comparison in Japanese."""
from pathlib import Path
p=Path('ja/context')
template="""<!doctype html><html lang="ja"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>日本語モデルの文脈比較</title>
<style>
*{box-sizing:border-box}body{margin:0;background:#f7f6f0;color:#152e36;font:15px/1.7 system-ui,sans-serif}main{max-width:1040px;margin:auto;padding:38px 4vw}h1{font-size:clamp(26px,4vw,44px);letter-spacing:-.035em;line-height:1.35;margin:12px 0 15px}b{font-weight:650}small{color:#526970}header{border-bottom:1px solid #9aaaa8;padding-bottom:22px}nav,#series{display:flex;gap:8px;flex-wrap:wrap;margin:16px 0}button,select{font:inherit;background:#fff;color:inherit;border:1px solid #b3c0be;cursor:pointer;padding:7px 12px;border-radius:6px}button[aria-pressed=true]{background:#163841;color:white;border-color:#163841}section{background:white;border:1px solid #dfe3df;padding:18px;border-radius:12px;margin:20px 0}h2{font-size:20px;margin:0}label{cursor:pointer;font-size:14px;font-weight:600}svg{width:100%;display:block}table{width:100%;border-collapse:collapse;white-space:nowrap;font-size:14px;font-variant-numeric:tabular-nums}td,th{padding:7px;text-align:right;border-bottom:1px solid #e5eae8}th:first-child,td:first-child{text-align:left}p{margin:9px 0}#note{color:#44636d;font-size:14px}.scroll{overflow:auto}.k{letter-spacing:.15em;font:600 12px monospace;color:#24796d}a{color:#105d73}
</style>
<main><header><div class=k>PI-LLM　/　MAC ・ MLX　/　日本語</div>
<h1>どこまで前の言葉が予測に効くか</h1>
<b>青空文庫の5作品で6モデルを比較。</b> 自然文の予測と、名前や持ち物の二択を別々に測定した。</header>
<nav id=nav></nav>
<section><h2 id=title></h2><p id=note></p><div id=series></div><div id=chart></div><div class=scroll><table id=grid></table></div></section>
<p>通常TransformerとWhiteMatterは同じ324万トークンで学習した約200万パラメータのモデル。45Mは追加学習を経た既存のWhiteMatterで、参考値として表示している。全モデルで共通の8,192語彙を使用。</p>
<small>自然文のNLLは低いほど良く、二択正解率は高いほど良い。破線は二択の偶然水準。横軸は測定条件を等間隔に並べており、点の間は未測定。凡例のチェックで表示を切り替えられる。</small></main>
<script>
const data=DATASET, by=id=>document.getElementById(id);
const models=['2gram','4gram','8gram','transformer','wm','merged'], names=['2-gram','4-gram','8-gram','Transformer 2M','WhiteMatter 2M','WhiteMatter 45M'],colors=['#97703d','#965580','#606f85','#1a60bd','#00826a','#d24a28'];
const tests=[
['予測損失','直前の何トークンを見せるか','同じ2,048か所で、次トークンの負の対数尤度（NLL）を比較。','last',[1,3,7,15,31,55],'nll'],
['正解率','第1候補が正解だった割合','同じ2,048か所。NLLとは順位が異なることがある。','last',[1,3,7,15,31,55],'accuracy'],
['入れ替え','古い文脈を変えたときの損失','長さは55に固定。「交換7」は直前7トークンだけ残して前半を別区間に交換。「整列崩し」は古い48トークンを並べ替えた。','',['last55','swap31','swap7','shuffle7'],'nll',['元の文','交換31','交換7','整列崩し']],
['長さの外挿','学習時の64ステップを超えた場合','別に切り出した467か所。各点はこのパネル内で比較する。','long',[7,55,111],'nll'],
['名前','「私の名前は〇〇です」の再提示','横軸は挿入したトークン数。候補は太郎、一郎、次郎、三郎から2名。名前を入れ替え、各条件192問。','name',[0,8,24,40,96],'accuracy'],
['単一の色','太郎の箱の色を選ぶ','横軸は挿入したトークン数。正解の色を入れ替え、各条件128問。','echo',[0,8,24,40],'accuracy'],
['人物と色','誰の箱が何色か','太郎と花子の箱の色を入れ替え、両方を質問。横軸は挿入したトークン数で、各条件256問。','bind',[0,8,24,40],'accuracy']];
let active=0;const enabled=models.map(()=>true);
tests.forEach((t,i)=>{let a=document.createElement('button');a.textContent=t[0];a.onclick=()=>{active=i;draw()};by('nav').appendChild(a)});
models.forEach((m,i)=>{let a=document.createElement('label');a.style.color=colors[i];a.innerHTML='<input type=checkbox checked> '+names[i];a.onchange=e=>{enabled[i]=e.target.checked;draw()};by('series').appendChild(a)});
function draw(){
let [,title,note,prefix,keys,metric,labels]=tests[active],pct=metric=='accuracy',probe=active>=4;
by('title').textContent=title;by('note').textContent=note;
[...by('nav').children].forEach((a,i)=>a.setAttribute('aria-pressed',String(i===active)));
let vals=models.map(m=>keys.map(k=>data[m][prefix+k][metric])),all=vals.flat(),step=pct?(probe?5:2):.1,lo=probe?45:Math.floor(Math.min(...all)/step)*step,hi=probe?75:Math.ceil(Math.max(...all)/step)*step;
let x=i=>70+720*i/(keys.length-1),y=v=>25+240*(hi-v)/(hi-lo);
let s='<svg viewBox="0 0 850 320" role="img" aria-label="'+title+'" font-size="15" fill="#4a6269">',h='<tr><th>モデル</th>';
for(let a=lo;a<=hi+.0001;a+=step){s+='<text x="55" text-anchor="end" y="'+(y(a)+5)+'">'+a.toFixed(pct?0:1)+(pct?'%':'')+'</text><path d="M70 '+y(a)+'H790" stroke="'+(probe&&a==50?'#708a88':'#dfe6e6')+'" stroke-dasharray="'+(probe&&a==50?'7 4':'none')+'"/>'}
keys.forEach((k,i)=>{let l=labels?labels[i]:k;s+='<text x="'+x(i)+'" y="300" text-anchor="middle">'+l+'</text>';h+='<th>'+l+'</th>'});h+='</tr>';
vals.forEach((row,j)=>{if(!enabled[j])return;let c=colors[j];s+='<polyline fill="none" stroke="'+c+'" stroke-width="2.5" points="'+row.map((v,i)=>x(i)+','+y(v)).join(' ')+'"/>';h+='<tr><td style="color:'+c+'">'+names[j]+'</td>';row.forEach((v,i)=>{let t=v.toFixed(pct?2:4)+(pct?'%':'');s+='<circle cx="'+x(i)+'" cy="'+y(v)+'" r="4.5" fill="'+c+'"><title>'+names[j]+' '+t+'</title></circle>';h+='<td>'+t+'</td>'});h+='</tr>'});
by('chart').innerHTML=s+'</svg>';by('grid').innerHTML=h} draw()
</script></html>"""
(p/'index.html').write_text(template.replace('DATASET',(p/'summary.json').read_text()))
