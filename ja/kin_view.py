"""Offline explorer for the 100 one-fact intervention tests."""
from kin_data import out,words
import json
page="""<!doctype html><html lang=ja><meta charset=utf-8><meta name=viewport content="width=device-width, initial-scale=1">
<title>4K WhiteMatter・持ち主の親はどこにいる？</title>
<style>
body{max-width:880px;margin:3% auto;padding:0 4% 50px;background:#f6f4ed;color:#143942;font:16px/1.65 system-ui,sans-serif}section{background:#fff;border:1px solid #d9ded5;border-radius:16px;padding:19px;margin:18px 0}small{color:#50676b}h1{font-size:clamp(24px,4vw,37px);margin:4px 0}h2{font-size:19px;margin:0 0 8px}button{border:1px solid #a6beb8;background:white;color:inherit;font:inherit;cursor:pointer;border-radius:8px;padding:6px 10px;margin:3px}button:hover{background:#eff6f3}button[aria-pressed=true]{background:#115e58;color:white}#path{display:flex;align-items:center;flex-wrap:wrap;gap:6px;margin:14px 0}#path b{font-size:20px;padding:10px;background:#e2f2ea;border-radius:8px}mark{background:#ffe4ac;color:inherit;border-radius:5px;padding:3px}#story{columns:2;column-gap:32px;font-size:15px;line-height:1.9}#story div{break-inside:avoid}#story small{display:inline-block;width:30px}#answers{display:flex;flex-wrap:wrap;gap:20px}#answers b{font-size:22px;color:#006b59}p{margin:10px 0}@media(max-width:610px){#story{columns:1}}
</style><small>WHITE​MATTER　/　4,484 PARAMETERS　/　3つの関係</small>
<h1 id=q></h1><button id=prev>前へ</button><small id=pos></small><button id=next>次へ</button>
<section><h2>事実を1件だけ変更</h2><div id=choices></div><p id=delta></p>
<small>教材の正解経路</small><div id=path></div>
<h2>モデルが答えた場所</h2><div id=answers></div>
<p><small>同じ質問と29件の事実をまとめて入力した推論記録。モデルに途中の正解は渡していません。</small></p></section>
<section><h2>入力した事実</h2><p>同じ人や物について複数の記録があれば、新しい記録を採用します。</p><div id=story></div></section>
<script>
const [words,cases]=DATA,get=id=>document.getElementById(id),types=['持ち主','場所','親'],modes=['元の場面','持ち主を変更','親を変更','場所を変更'];
let i=0,j=0;
function draw(){
 const {variants,q,answers,pred}=cases[i],v=variants[j],describe=([a,b,t])=>words[a]+'の'+types[t-12]+'は'+words[b]+'。',idx=v.findIndex((r,k)=>r[1]!==variants[0][k][1]);
 get('q').textContent=words[q]+'の持ち主の親はどこにいる？';
 get('pos').textContent='　'+(i+1)+' / '+cases.length+'　';
 get('choices').innerHTML=modes.map((s,k)=>'<button onclick="pick('+k+')" aria-pressed="'+(k===j)+'">'+s+'</button>').join('');
 get('delta').innerHTML=idx<0?'上のボタンで1件を差し替えます。':'記録 '+(idx+1)+'　'+describe(variants[0][idx])+' → <mark>'+describe(v[idx])+'</mark>';
 get('path').innerHTML=answers[j].map((id,k)=>(k?'<small> → '+['持ち主','親','場所'][k-1]+' → </small>':'')+'<b>'+words[id]+'</b>').join('');
 get('answers').innerHTML=pred.map((a,k)=>'<span>seed '+(41+k)+'　<b>'+words[a[j]]+(a[j]===answers[j][3]?' ○':' ×')+'</b></span>').join('');
 get('story').innerHTML=v.map((row,k)=>'<div><small>'+(k+1)+'</small>'+(k===idx?'<mark>'+describe(row)+'</mark>':describe(row))+'</div>').join('')
}
function pick(k){j=k;draw()}
get('prev').onclick=()=>{i=(i+cases.length-1)%cases.length;draw()};get('next').onclick=()=>{i=(i+1)%cases.length;draw()};draw();
</script></html>"""
(out/'index.html').write_text(page.replace('DATA',json.dumps([words,json.loads((out/'interventions.json').read_text())],ensure_ascii=False,separators=(',',':'))))
