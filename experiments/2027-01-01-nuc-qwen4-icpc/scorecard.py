"""Self-contained, offline HTML report with escaped, inert Python listings."""
from html import escape as esc
from pathlib import Path

from inputs import YEARS

LABELS = {"AC": "全件正解", "WA": "出力不一致", "CE": "構文エラー", "RE": "実行時エラー",
          "TLE": "時間超過", "OLE": "出力超過"}
STYLE = """
:root{font-family:system-ui,sans-serif;color:#162b39;background:#f7f8f6;line-height:1.6}
body{max-width:1080px;margin:0 auto;padding:36px 16px 64px}
header{border-top:5px solid #126853;padding-top:20px}
h1{font-size:clamp(24px,4vw,36px);margin:4px 0;letter-spacing:-.03em}
h2{font-size:21px;margin:32px 0 12px}
p{margin:8px 0 16px}small,.note{color:#526572;font-size:14px}
a{color:#0a5d65} .grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(160px,1fr));gap:10px}
.metric{padding:14px 18px;border:1px solid #dce2de;border-radius:9px;background:white}
.metric b{display:block;font-size:26px;line-height:1.4} .scroll{overflow-x:auto}
table{width:100%;font-variant-numeric:tabular-nums;border-spacing:4px;text-align:center;white-space:nowrap}
th{font-weight:600;font-size:14px}td a{display:block;border-radius:6px;padding:8px;text-decoration:none;font-weight:650;font-size:14px}
td a:hover,td a:focus-visible{outline:2px solid #1a3146}
.AC{background:#116a54;color:white}.WA{background:#f9e2d0;color:#8a3b11}
.CE,.RE,.TLE,.OLE{background:#e9e3f6;color:#483477}
.tag{display:inline-block;border-radius:5px;text-align:center;font-weight:650;padding:2px 8px;font-size:13px}
details{background:#fff;border-bottom:1px solid #dce2de;scroll-margin-top:16px}
summary{padding:12px;cursor:pointer;font-size:15px}
details:target{outline:2px solid #147e70;outline-offset:-2px}
.detail{display:none;padding:0 14px 12px;font-size:14px}
details[open] .detail{display:block}pre{margin:10px 0;padding:16px;overflow:auto;background:#132935;color:#e9f3f5;
font:14px/1.55 ui-monospace,monospace;border-radius:6px;tab-size:4}
sub{vertical-align:baseline}a.return{float:right} .times{float:right;font-size:14px;color:#526572}
@media(max-width:680px){.times{display:none}body{padding:20px 10px}.grid{grid-template-columns:1fr 1fr}.metric{padding:10px}.metric b{font-size:21px}}
"""
NAV = """
function reveal(){
 const obj=document.getElementById(location.hash.slice(1));
 if(obj && obj.tagName==="DETAILS"){obj.open=true;obj.scrollIntoView()}
}
window.addEventListener("hashchange",reveal);reveal()
"""


def write(path: Path, stats, rows, codes):
    all_ = stats["all"]
    total = all_["total_s"]
    html = ['<!DOCTYPE html><html lang="ja"><meta charset="utf-8">',
            '<meta name="viewport" content="width=device-width,initial-scale=1">',
            '<meta http-equiv="Content-Security-Policy" content="default-src \'none\'; '
            'style-src \'unsafe-inline\'; script-src \'unsafe-inline\'; base-uri \'none\'">',
            '<title>ICPC国内予選 2022–2026 ｜ Qwen4 実機評価</title>',
            f'<style>{STYLE}</style><body><header><small>PI-LLM　/　INTEL NUC　/　2022–2026</small>',
            '<h1>ICPC 国内予選でのコード生成</h1>',
            '<p>Qwen4-35B-A3B Q4_K_M　·　Python 3　·　各問1回　·　日本語の問題文と入出力例</p></header>',
            '<div class="grid">']
    for label, value in [
            ("公開データで全件正解", f"{all_['solved']} / {all_['n']} 問"),
            ("サンプル通過", f"{all_['sample']} / {all_['n']} 問"),
            ("1問の所要時間の中央値", f"{all_['wall_median_s']:.1f} 秒"),
            ("継続生成", f"{all_['tps']:.2f} tok/s")]:
        html.append(f'<div class="metric"><small>{label}</small><b>{value}</b></div>')
    html.append('</div><h2 id="table">年度別の結果</h2><div class="scroll"><table><thead><tr><th>年度</th>')
    letters = "ABCDEFGHIJ"
    html.extend(f"<th>{x}</th>" for x in letters)
    html.append("<th>正解数</th></tr></thead><tbody>")
    by_id = {r["problem"]: r for r in rows}
    for year in YEARS:
        if str(year) not in stats:
            continue
        html.append(f"<tr><th>{year}</th>")
        for letter in letters:
            key = str(year) + letter
            if key not in by_id:
                html.append("<td>—</td>")
                continue
            r = by_id[key]
            v = r["verdict"]
            star = "*" if r["limit_hit"] else ""
            html.append(f'<td><a href="#p{key}" class="{v}" title="{esc(r["title"])}">{v}{star}</a></td>')
        year_stats = stats[str(year)]
        html.append(f'<th>{year_stats["solved"]} / {year_stats["n"]}</th></tr>')
    html.append('</tbody></table></div><p class="note">各セルから解答を開けます。* は1,024予測の上限到達。<br>')
    html.extend(f"{k} {v}　" for k, v in LABELS.items() if k in all_["statuses"])
    html.append("</p>")
    for key, text in (("AB", "A・B"), ("other", "C以降")):
        sub = stats[key]
        html.append(f'<strong>{text}</strong>　{sub["solved"]} / {sub["n"]} 問（{sub["percent"]:.1f}%）　')
    html.append(f'<p>所要時間の合計は{int(total//60)}分{int(total%60)}秒。先頭予測までの中央値は'
                f'{all_["first_median_s"]:.1f}秒。上限到達は{all_["limit"]}問です。</p>')
    html.append('<p class="note">NUC11PAHi3のCPU 4スレッドとMacの0.5B先読みを使用。'
                '継続速度は初回予測から最終予測までで集計し、所要時間には入力処理を含めます。'
                'Macで公式公開データを使い、最初の失敗でその問の採点を終了しました。'
                '各入力ファイル10秒、RSS監視512 MiB。公式ジャッジへの提出は行っていません。'
                ' <a href="https://icpc.jp/about/history/">ICPC日本の大会一覧</a></p>')
    html.append('<h2>生成された解答</h2><p class="note">生成したコードのまま掲載しています。誤りや途中で切れた解答も含みます。</p>')
    for r in rows:
        v, key = r["verdict"], r["problem"]
        status = "　上限到達" if r["limit_hit"] else ""
        fail = "　最初の失敗 " + esc(r["failed_file"]) if r["failed_file"] else ""
        html.append(f'<details id="p{key}"><summary><span class="times">{r["wall_s"]:.1f}秒</span>'
                    f'<span class="tag {v}">{v}</span>　{key}　{esc(r["title"])}{status}</summary>'
                    f'<div class="detail"><a class="return" href="#table">一覧に戻る</a>'
                    f'サンプル {r["sample"]}　公式データ通過 {r["passed"]}/{r["cases"]}{fail}<br>'
                    f'入力 {r["input_tokens"]}　出力 {r["visible"]} トークン　先頭 {r["first_s"]:.1f}秒　'
                    f'所要 {r["wall_s"]:.1f}秒<pre><code>{esc(codes[key])}</code></pre></div></details>')
    html.append(f"<script>{NAV}</script></body></html>")
    path.write_text("\n".join(html), encoding="utf-8")
