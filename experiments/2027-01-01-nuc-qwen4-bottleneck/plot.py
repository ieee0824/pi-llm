"""Render the two within-request boundary traces as a portable SVG."""
import json
from pathlib import Path
import statistics

HERE = Path(__file__).resolve().parent
data = json.loads((HERE / "run.json").read_text())
rows = [r for r in data["rows"] if r["name"] in ("b1", "b2")]
assert len(rows) == 2 and all(r["inputs"] == 1952 and len(r["gaps_ms"]) == 199 for r in rows)
print('''<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 940 420" width="940" height="420" role="img" aria-labelledby="title desc">
<title id="title">NUC Qwen4 • 2,052位置から増える継続予測時間</title>
<desc id="desc">1,952入力の同じ課題を2回測定。Macの受信間隔は2,052位置を境に、約106ミリ秒から114ミリ秒に増加した。</desc>
<rect width="940" height="420" fill="#ffffff"/>
<g font-family="system-ui, sans-serif" fill="#17263d">
<text x="36" y="39" font-size="22" font-weight="700">2,052位置から増える継続予測時間</text>
<text x="36" y="67" font-size="15">NUC 4スレッド・同じ1,952入力から200予測・Macでの受信間隔（ms）</text>
<rect x="86" y="104" width="394" height="231" fill="#eff7ff"/>
<rect x="480" y="104" width="398" height="231" fill="#fff4e3"/>''')
y = lambda ms: 335 - (ms-102)*11.55
x = lambda i: 86 + 4*i
for v in range(102,123,4):
    print(f'<path d="M86 {y(v)}h792" stroke="#ced7e2"/><text x="74" y="{y(v)+5}" font-size="14" text-anchor="end">{v}</text>')
for i in (0,49,99,149,198):
    print(f'<text x="{x(i)}" y="359" font-size="14" text-anchor="middle">{1953+i:,}</text>')
print('<path d="M480 104V335" stroke="#985307" stroke-dasharray="5 4" stroke-width="2"/>')
for j,(r,color) in enumerate(zip(rows, ("#1659a9","#be4432"))):
    gaps = r["gaps_ms"]
    points = " ".join(f"{x(i)},{y(v):.2f}" for i,v in enumerate(gaps))
    print(f'<polyline points="{points}" stroke="{color}" stroke-width="1.7" stroke-linejoin="round" fill="none" opacity=".86"/>')
    print(f'<text x="{727+81*j}" y="38" font-size="15" font-weight="600" fill="{color}">━ B{j+1}</text>')
for xpos,label,sl in ((282,"順位付け前",slice(0,99)),(680,"順位付け開始後",slice(99,None))):
    mean = statistics.mean(v for r in rows for v in r["gaps_ms"][sl])
    print(f'<text x="{xpos}" y="95" text-anchor="middle" font-size="15" font-weight="600">{label}　平均 {mean:.2f} ms</text>')
print('<text x="482" y="393" text-anchor="middle" font-size="15">予測時点の履歴長（位置）</text></g></svg>')
