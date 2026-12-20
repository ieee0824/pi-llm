"""Offline explorer of held-out prompts and saved greedy responses."""
from relation_data import O,dataset,lex
from pathlib import Path
import csv,json
out=Path('ja/relations')
rows=dataset()
runs=[]
for path in sorted(O.glob('*/*.json')):
    r=json.loads(path.read_text())
    run=dict(mode=path.parent.name,model=r['model'],width=r['width'],params=r['params'],seed=r['seed'])
    for k in rows:
        t=r[k]
        run[k]=dict(acc=t['acc'],answers=t['predictions'],steps=t.get('generated_steps',[]))
    runs.append(run)
probes=[]
for path in sorted(out.glob('probe_*.csv')):
    with path.open() as f:
        probes.extend(csv.DictReader(f))
blob=json.dumps(dict(probes=probes,runs=runs,rows=rows,words=lex+['一人目','二人目']),ensure_ascii=False,separators=(',',':'))
page="""<!doctype html><html lang="ja"><meta charset=utf-8><meta name=viewport content="width=device-width, initial-scale=1">
<title>箱の交換と未知の組み合わせ</title>
<style>
body{font:15px/1.7 system-ui,sans-serif;background:#f4f4ee;color:#1e3235;margin:auto;max-width:1080px;padding:30px 4vw}h1{font-size:clamp(24px,4vw,40px);margin:8px 0 5px}h2{font-size:20px;margin:0 0 10px}small{color:#4a6b71}section{background:white;border:1px solid #d7deda;border-radius:14px;margin-top:18px;padding:20px}label,select,button{font:inherit}button,select{background:#fff;border:1px solid #aebfbc;border-radius:6px;padding:6px;margin:4px;cursor:pointer;max-width:100%}button:hover{background:#e5efeb}#prompt{font-size:20px;line-height:1.8;font-weight:600;background:#f4f4ee;border-radius:8px;padding:16px}table{width:100%;border-collapse:collapse;white-space:nowrap;font-variant-numeric:tabular-nums}th,td{padding:8px 7px;border-bottom:1px solid #e3e7e5;text-align:right}th:first-child,td:first-child{text-align:left}b{color:#006859}strong{color:#a53e1d}.scroll{overflow:auto}.bar{background:linear-gradient(90deg,#d5eee6 var(--w),transparent var(--w))}p{margin:10px 0}.muted{color:#506264;font-size:14px}select{background:#fbfcfc}.tag{font:bold 12px monospace;letter-spacing:.1em;color:#12645b}
</style>
<main><div class=tag>PI-LLM　/　RELATIONS　/　MLX</div>
<h1>交換したあと、誰の箱が何色か</h1>
<p>12人・6色・交換あり／なし。文中の二色からランダムに選ぶと正解率は50%。モデルには全語彙から出力させた。</p>
<section><h2>正解率の比較</h2><label>教え方 <select id=mode><option value=refine5>中間回答＋追加学習5周（WMは反復7回）</option><option value=trace40>中間の答えも教える</option><option value=e40>色だけ教える</option><option value=staged40>交換なしから練習する</option></select></label>
<div class=scroll><table id=summary></table></div><p class=muted>数値は乱数条件ごとの正解率の平均。幅は埋め込み次元。既知の要素は、登場人物のペアと人物・色の対応は学習済みで、その組み合わせが新しい問題。未知の人物ペアは6組の出題を変えた576問。未知の人物ペア、未知の人物と色でそれぞれ90%以上を目安にした。</p></section>
<section><h2>どの人物ペアを区別できたか</h2><div class=scroll><table id=pairs></table></div>
<p class=muted>各組96問の平均正解率。人物名を押すとその組の最初の問題に移る。</p></section>
<section id=intervention><h2>質問された人が何人目かを教えると？</h2>
<p>未知の人物ペアで最初の中間回答だけを指定し、残りを自力で生成させた。追加学習後の診断で、上の成績には含めていない。</p>
<div class=scroll><table id=probe></table></div></section>
<section id=example><h2>一問ずつ結果を見る</h2>
<select id=part></select><button id=prev>前へ</button><button id=next>次へ</button><span id=count></span><div id=prompt></div>
<div><button id=who>質問相手を変える</button><button id=swap>交換の有無を変える</button><button id=colors>色を入れ替える</button></div>
<p id=gold></p><div class=scroll><table id=answers></table></div>
<p class=muted>保存した予測を表示。中間の答えは、質問された人の登場順と、最後にその人が持つ箱の元の持ち主の登場順。採点時は二つともモデル自身が生成した。</p></section>
</main>
<script>
const {probes,rows,words,runs}=VALUES, get=id=>document.getElementById(id), pct=v=>(100*v).toFixed(1)+'%', names={train:'学習',dev:'既知の要素',pair:'未知の人物ペア',color:'未知の人物と色',both:'両方未知'},parts=Object.keys(names);
let position=0;
get('part').innerHTML=parts.map(k=>'<option value="'+k+'">'+names[k]+'（'+rows[k].length+'問）</option>').join('');get('part').value='pair';
const caption=r=>(r.model==='tf'?'Transformer':'WhiteMatter')+'　'+r.width;
function draw(){
let filtered=runs.filter(r=>r.mode===get('mode').value).sort((a,b)=>a.width-b.width||a.model.localeCompare(b.model)||a.seed-b.seed);
let h='<tr><th>モデル・幅</th><th>パラメータ</th><th>試行数</th>'+parts.map(k=>'<th>'+names[k]+'</th>').join('')+'</tr>';
for(const title of new Set(filtered.map(caption))){
let rs=filtered.filter(r=>caption(r)===title);
h+='<tr><td>'+title+'</td><td>'+rs[0].params.toLocaleString()+'</td><td>'+rs.length+'</td>';
for(const k of parts){let v=rs.reduce((s,r)=>s+r[k].acc,0)/rs.length;h+='<td class=bar style="--w:'+pct(v)+'">'+pct(v)+'</td>'}h+='</tr>'}
get('summary').innerHTML=h;
let pairs='<tr><th>モデル・幅</th>'+Array.from({length:6},(_,i)=>'<th><button data-group="'+i+'">'+words[2*i]+'・'+words[2*i+1]+'</button></th>').join('')+'</tr>';
let probe='<tr><th>モデル・幅</th><th>指定なし</th><th>正しい順番を指定</th><th>逆の順番を指定</th></tr>';
for(const title of new Set(filtered.map(caption))){
 let rs=filtered.filter(r=>caption(r)===title),counts=Array(6).fill(0);
 for(const r of rs)rows.pair.forEach((row,i)=>{if(row[12]===r.pair.answers[i])counts[row[0]>>1]++});
 pairs+='<tr><td>'+title+'</td>'+counts.map(c=>'<td>'+pct(c/rs.length/96)+'</td>').join('')+'</tr>';
 let ps=probes.filter(p=>caption(p)===title);
 if(ps.length)probe+='<tr><td>'+title+'</td>'+['free_correct','given_person_correct','inverted_person_correct'].map(key=>'<td>'+pct(ps.reduce((s,p)=>s+p[key]/p.n,0)/ps.length)+'</td>').join('')+'</tr>';
}
get('pairs').innerHTML=pairs;get('probe').innerHTML=probe;
get('intervention').hidden=get('mode').value!=='refine5'||!probes.length;
get('pairs').onclick=e=>{let group=e.target.dataset.group;if(group===undefined)return;get('part').value='pair';position=rows.pair.findIndex(r=>(r[0]>>1)===Number(group));draw();get('example').scrollIntoView()};
let k=get('part').value,items=rows[k];position=(position+items.length)%items.length;
let r=items[position],gold=r[12];get('prompt').textContent=r.slice(0,12).map(t=>words[t]).join('')+'＿＿。';
get('count').textContent=(position+1)+' / '+items.length;
get('gold').innerHTML='正解　<b>'+words[gold]+'</b>　（質問は'+(r[10]===r[0]?1:2)+'人目、箱は元の'+(gold===r[2]?1:2)+'人目）';
get('answers').innerHTML='<tr><th>モデル・幅</th><th>seed</th><th>質問相手</th><th>元の持ち主</th><th>予測</th></tr>'+filtered.map(m=>{
let y=m[k].answers[position],st=m[k].steps[position]||[],tag=y===gold?'b':'strong';return '<tr><td>'+caption(m)+'</td><td>'+m.seed+'</td><td>'+(words[st[0]]||'—')+'</td><td>'+(words[st[1]]||'—')+'</td><td><'+tag+'>'+words[y]+(y===gold?' ○':' ×')+'</'+tag+'></td></tr>'}).join('')}
get('mode').onchange=draw;get('part').onchange=()=>{position=0;draw()};get('prev').onclick=()=>{position--;draw()};get('next').onclick=()=>{position++;draw()};
for(const [id,mask] of Object.entries({who:1,swap:2,colors:4}))get(id).onclick=()=>{position^=mask;draw()};draw()
</script></html>"""
(out/'index.html').write_text(page.replace('VALUES',blob))
