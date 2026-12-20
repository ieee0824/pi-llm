"""Self-contained inspector for measured internal tree states."""
from pathlib import Path
d=Path('ja/recurrent')
html="""<!doctype html><html lang=ja><meta charset=utf-8><meta name=viewport content="width=device-width,initial-scale=1"><title>交換の順序とWhiteMatterの内部状態</title>
<style>
*{box-sizing:border-box}body{max-width:980px;margin:4% auto;padding:0 18px 50px;font:16px/1.65 system-ui,sans-serif;color:#193943;background:#f5f4ed}
small{color:#456469}h1{font-size:clamp(22px,4vw,35px);margin:0 0 18px}h2{font-size:18px;margin:0}section{border:1px solid #dce0d6;border-radius:15px;background:white;padding:20px;margin:14px 0}button{background:#fff;color:inherit;padding:8px 12px;border:1px solid #afbfba;border-radius:7px;cursor:pointer;font:inherit}button:hover{background:#eef4ee}button[aria-pressed=true]{color:#fff;background:#125e5b}#question{font-size:19px}b{color:#00665d}#tree{min-width:590px;display:grid;gap:8px;grid-template-columns:repeat(5,1fr);margin:12px 0}#tree button{font-size:15px;padding:9px 1px}.scroll{overflow:auto}table{width:100%;border-spacing:3px;min-width:550px;font-variant-numeric:tabular-nums}td,th{text-align:center;padding:10px 4px;border-radius:5px}td{font-size:14px}th{font-size:15px}p{margin:12px 0 4px}
</style>
<small>PI-LLM　 /　 WhiteMatter　 /　 4,484 parameters　 /　 seed 41</small>
<h1>交換の順番で、さくらの箱はどう変わる？</h1>
<section><button id=ab>翔と葵 → 翔とさくら</button> <button id=ba>翔とさくら → 翔と葵</button>
<p id=question></p><p id=answer></p></section>
<section><h2>どの範囲の状態を見る？</h2>
<small>上が入力、下が隣り合う範囲をまとめた結果。ボタンを選ぶと、下の表が切り替わります。</small>
<div class=scroll><div id=tree></div></div>
<h2 id=title></h2><div class=scroll><table id=matrix></table></div>
<small>各行の人から、その範囲の冒頭へさかのぼったときに予測した人または色。色が出たらその状態を保ちます。24列中、登場する3人と3色を抜粋。数値はモデル内部の確率で、正解率ではありません。</small>
</section><small>全文を1回入力した際の推論記録を表示。順番を変えた2例の実測データを内蔵しています。</small>
<script>
const data=DATA,get=id=>document.getElementById(id),pct=v=>(100*v).toFixed(2)+'%';
let example=0,depth=3,index=0;
function draw(){
let {words:w,prompt,nodes}=data[example],last=nodes[3][0],names=w.slice(0,3);
get('ab').setAttribute('aria-pressed',example===0);get('ba').setAttribute('aria-pressed',example===1);
get('question').textContent=prompt+'？';
get('answer').innerHTML=last.map((r,i)=>names[i]+' → <b>'+w[r.indexOf(Math.max(...r))]+'</b>').join('　　 ');
const labels=['さくら・緑','葵・黒','翔・赤',example?'翔↔さくら':'翔↔葵',example?'翔↔葵':'翔↔さくら'];
const label=(l,i)=>{let a=i*2**l+1,b=Math.min(5,a+2**l-1);return a===b?labels[a-1]:b-a===4?'全文の状態':'入力 '+a+'〜'+b};
get('tree').innerHTML=nodes.map((row,l)=>row.map((m,i)=>'<button style="grid-column:span '+Math.min(2**l,5-i*2**l)+'" aria-pressed="'+(depth===l&&index===i)+'" onclick="selectNode('+l+','+i+')">'+label(l,i)+'</button>').join('')).join('');
get('title').textContent=label(depth,index);
get('matrix').innerHTML='<tr><th>質問相手</th>'+w.map(y=>'<th>'+y+'</th>').join('')+'</tr>'+nodes[depth][index].map((r,i)=>'<tr><th>'+w[i]+'</th>'+r.map(y=>'<td style="background:rgba(118,201,174,'+(.06+.68*y)+')">'+pct(y)+'</td>').join('')+'</tr>').join('');
}
function selectNode(l,i){depth=l;index=i;draw()}
get('ab').onclick=()=>{example=0;draw()};get('ba').onclick=()=>{example=1;draw()};draw();
</script></html>"""
(d/'index.html').write_text(html.replace('DATA',(d/'example.json').read_text()))
