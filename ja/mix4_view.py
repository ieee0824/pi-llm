"""Build an offline viewer from audited results."""
from mix4_report import d, rows, answers, tasks, words, json, doc

points=[line.split('|')[1:-1] for line in doc[-8:]]
data=json.dumps([tasks,words,[[r['prompt'],r['chain']] for r in rows],answers,points],ensure_ascii=False)
html="""<!doctype html><html lang="ja"><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>専門モデルの混合実験</title>
<style>
body{max-width:780px;margin:5vh auto;padding:0 4%;background:#f3f5f6;color:#142942;font:16px/1.8 system-ui}
section{background:white;padding:4%;border-radius:18px;margin:18px 0}
h1,h2{line-height:1.35;margin:6px 0 15px}h2{font-size:19px}
b{color:#007265}input{width:100%;accent-color:#007265}
select,button{padding:7px;max-width:100%;margin:4px;font-size:15px;border:1px solid #abc;border-radius:6px;background:white;color:inherit}
small{color:#486579}#pred{display:grid;grid-template-columns:repeat(2,1fr);gap:8px}
#pred div{background:#edf6f3;padding:10px;border-radius:8px}#pred .miss{background:#fff0e6;color:#96330d}
</style><small>WhiteMatter / Mac · MLX</small><h1>専門モデルをどこまで混ぜられるか</h1>
<section><h2>担当モデルに割り当てる平均比率と正解率</h2>
<small>異なる関係をつなぐ864問 × 3試行。スライダーは実測した8条件を切り替えます。</small>
<input id="alpha" type="range" min="0" max="7" value="7" oninput="plot()" aria-label="混合比">
<div id="mix"></div></section>
<section><h2>各問の予測を見る</h2><small>こちらは元の学習配分で固定。後から出た事実を優先します。</small><br>
<select id="task" onchange="show(0)" aria-label="経路"></select>
<select id="seed" onchange="show(n)" aria-label="試行"><option>41</option><option>42</option><option>43</option></select><br>
<button onclick="show(n-1)">前へ</button><span id="num"></span><button onclick="show(n+1)">次へ</button>
<p id="prompt"></p><p><b id="gold"></b></p><div id="pred"></div></section>
<script>
const [tasks,words,rows,answers,points]=DATA;
const el=id=>document.getElementById(id);
let n=0;
el('task').innerHTML=tasks.map((t,i)=>'<option value="'+i+'">'+t+'</option>').join('');
el('task').value=9;
function show(j){
 n=(j+144)%144;
 const i=144*Number(el('task').value)+n,[prompt,chain]=rows[i];
 el('num').textContent=(n+1)+' / 144';
 el('prompt').textContent=prompt;
 el('gold').textContent='正解経路　'+chain.join(' → ');
 el('pred').innerHTML=['単一','均等','学習配分','学習配分＋KV'].map((name,k)=>{
 const m='ABCD'[k],y=words[answers[el('seed').value][m][i]],hit=y===chain.at(-1);
 return '<div class="'+(hit?'hit':'miss')+'">'+m+' '+name+'<br>'+(hit?'○ ':'× ')+y+'</div>';
 }).join('');
}
function plot(){
 const [a,c,x,d,y]=points[el('alpha').value];
 el('mix').innerHTML='C　担当 '+c+' → 正解率 <b>'+x+'</b><br>D　担当 '+d+' → 正解率 <b>'+y+'</b>';
}
show(0);plot();
</script></html>"""
(d/'index.html').write_text(html.replace('DATA',data))
