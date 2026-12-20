"""Offline replay of actual step-model outputs."""
from multi_data import out,colors,names
import json
tables={p.stem:json.loads(p.read_text()) for p in sorted(out.glob('*_*_*.json'))}
assert len(tables)==12
page="""<!doctype html><html lang=ja><meta charset=utf-8><meta name=viewport content="width=device-width, initial-scale=1">
<title>箱の交換を逆からたどる</title>
<style>
body{margin:3% auto;padding:0 4%;max-width:960px;font:16px/1.6 system-ui,sans-serif;background:#f7f6ee;color:#163942}section{border:1px solid #dbdfd6;border-radius:14px;background:white;padding:18px;margin:16px 0;overflow:auto}h1{font-size:clamp(24px,4vw,36px);margin:0}h2{font-size:19px;margin:0 0 8px}button,select{background:white;padding:6px 10px;font:inherit;border:1px solid #9eb5b1;border-radius:8px;margin:4px;cursor:pointer;color:inherit}button:hover{background:#dcefed}small{color:#526969}p{margin:6px 0}#people{display:flex;flex-wrap:wrap;gap:5px}#people span{padding:8px;border-radius:10px;background:#f3f5f3}i{display:inline-block;vertical-align:middle;width:16px;height:16px;border:1px solid #aaa;border-radius:4px}table{width:100%;border-collapse:collapse;white-space:nowrap}td,th{padding:6px 12px;text-align:left;border-bottom:1px solid #dce5e4}b{color:#00785b}strong{color:#ad3b1d}#result{font-size:19px}#history{line-height:2.1}
</style>
<small>PI-LLM　 /　4K　 /　交換を1件ずつ処理</small>
<h1>最後に持っている箱は何色？</h1>
<p>初めの箱の色と交換の順番から、質問相手が受け取った箱を逆順にたどります。</p>
<section><h2>交換を組み立てる</h2>
<label>人数<select id=n></select></label><label>交換回数<select id=k></select></label><button id=new>別の問題</button>
<div id=people></div><div id=history></div>
<label>追加<select id=a></select></label>と<select id=b></select><button id=add>交換</button><button id=undo>末尾を取り消す</button></section>
<section><h2>モデルの答え</h2>
<label>質問相手<select id=q></select></label><select id=mode><option value=step>固定した名前</option><option value=rotate>名前を回転して学習</option></select><label>seed<select id=seed><option>41</option><option>42</option><option>43</option></select></label>
<p id=result></p>
<table><thead><tr><th>逆にたどる操作</th><th>正解</th><th>Transformer</th><th>WhiteMatter</th></tr></thead><tbody id=rows></tbody></table>
<p><small>学習済みモデルが全2,448入力に出した答えを保存して再生します。外部プログラムが交換を逆順に提示し、各モデルの答えをそのまま次の入力に使います。最後に初期の持ち物を順に提示し、色が出たら終了。正解の列は比較専用です。追加操作後の回数は一覧を参照してください。</small></p></section>
<script>
const [names,colors,tables]=DATA, el=id=>document.getElementById(id),options=(a,f=x=>x)=>a.map(x=>'<option value="'+x+'">'+f(x)+'</option>').join(''),word=x=>names[x]||colors[x-12]||'範囲外',palette=['#db4c42','#487dc5','#fff','#242c3c','#50ab83','#ffd85a'];
const maps=Object.fromEntries(Object.entries(tables).map(([id,rs])=>[id,new Map(rs.map(([a,b,q,y])=>[[a,b,q].join(),y]))]));
el('n').innerHTML=options([3,4,5,6]);el('k').innerHTML=options([0,1,2,4,8,16]);el('n').value='4';el('k').value='4';
let ps,cs,sw;
function shuffle(a){for(let i=a.length-1;i;i--){let j=Math.floor(Math.random()*(i+1));[a[i],a[j]]=[a[j],a[i]]}return a}
function fresh(){
let n=Number(el('n').value),groups=shuffle([0,1,2,3,4,5]).slice(0,n-1);ps=groups.map(g=>2*g+Math.floor(Math.random()*2));ps.push(ps[0]^1);shuffle(ps);
cs=shuffle([12,13,14,15,16,17]).slice(0,n);
sw=Array.from({length:Number(el('k').value)},()=>shuffle([...ps]).slice(0,2));
for(let id of ['a','b','q']){el(id).innerHTML=options(ps,word);el(id).value=ps[id==='b'?1:0]}
draw()}
function draw(){
el('people').innerHTML=ps.map((p,i)=>'<span>'+word(p)+'　<i style="background:'+palette[cs[i]-12]+'"></i> '+word(cs[i])+'</span>').join('');
el('history').textContent=sw.map(([a,b],i)=>(i+1)+'. '+word(a)+'↔'+word(b)).join('　')||'交換なし';
let q=Number(el('q').value),state=[q,q,q],log='',maps2=['tf','wm'].map(t=>maps[el('mode').value+'_'+t+'_'+el('seed').value]);
const display=(x,y)=>x===y?'<b>'+word(x)+'</b>':'<strong>'+word(x)+'</strong>';
const tr=label=>{log+='<tr><td>'+label+'</td><td>'+word(state[0])+'</td><td>'+display(state[1],state[0])+'</td><td>'+display(state[2],state[0])+'</td></tr>'};
tr('質問相手');
function move(a,b,last){
state=state.map((s,j)=>{
 if(s===-1||s>=12)return s;
 if(j===0)return s===a?b:s===b?a:s;
 let y=maps2[j-1].get([a,b,s].join());
 return y>=(last?18:12)?-1:y
})}
for(let i=sw.length-1;i>=0;i--){let [a,b]=sw[i];move(a,b,false);tr('交換 '+(i+1)+'　'+word(a)+'↔'+word(b))}
ps.forEach((a,i)=>{if(state.some(s=>s>=0&&s<12)){move(a,cs[i],true);tr('初期　'+word(a)+'・'+word(cs[i]))}});
state=state.map(s=>s<12?-1:s);
el('rows').innerHTML=log;
el('result').innerHTML='正解 '+word(state[0])+'　Transformer '+display(state[1],state[0])+'　WhiteMatter '+display(state[2],state[0]);
return state}
el('n').onchange=el('k').onchange=el('new').onclick=fresh;el('q').onchange=el('mode').onchange=el('seed').onchange=draw;
el('add').onclick=()=>{let a=Number(el('a').value),b=Number(el('b').value);if(a!==b){sw.push([a,b]);draw()}};
el('undo').onclick=()=>{sw.pop();draw()};fresh()
</script></html>"""
(out/'index.html').write_text(page.replace('DATA',json.dumps([names,colors,tables],ensure_ascii=False,separators=(',',':'))))
