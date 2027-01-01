"""Package the two experiments locally without copying statements or test data."""
from html import escape
from pathlib import Path
from zipfile import ZipFile, ZIP_DEFLATED
import hashlib
import json
import sys

HERE = Path(__file__).resolve().parent
WORDS = {"AC": "正解", "WA": "誤答", "NO_ANSWER": "未回答"}


def combine(root):
    rows = json.loads((HERE / "results.json").read_text())
    content = ['<h2 id="effort">思考設定の追加比較　·　選定した4問</h2>',
               '<p>通常の44問はすべて off。既正解2問と既誤答2問だけで、先読みを0.5Bに固定し、'
               'Qwen4を xhigh に変更しました。時間は入力の再計算を含みます。</p>',
               '<div class="scroll"><table><thead><tr><th>問題</th><th>off</th><th>off 秒</th>'
               '<th>xhigh 1,024</th><th>xhigh 最大4,096</th><th>xhigh 秒</th></tr></thead><tbody>']
    codes = {}
    for row in rows:
        name = row["problem"]
        item = row["intervals"][-1]
        link = WORDS[row["xhigh_final"]]
        if "file" in item["grade"]:
            code = (HERE / item["grade"]["file"]).read_bytes()
            if hashlib.sha256(code).hexdigest() != item["grade"]["code_sha256"]:
                raise ValueError(name)
            codes[name] = code
            link = f'<a href="#x{name}" class="{row["xhigh_final"]}">{link}</a>'
        content.append(f'<tr><th>{name}</th><td>{WORDS[row["off"]]}</td><td>{row["off_s"]:.1f}</td>'
                       f'<td>{WORDS[row["xhigh_1024"]]}</td><td>{link}</td><td>{item["wall_s"]:.1f}</td></tr>')
    content.append('</tbody></table></div>')
    content.append('<p>同じ1,024予測では正解が2問から1問に減りました。最大4,096まで続けると3問正解、'
                   '4問の合計は約3分46秒から21分55秒に増えました。'
                   '2025Bは文字列の重なりを求めて正解。2022Cは4,096予測で未回答です。</p>'
                   '<p class="note">2025Cは計測処理の中断で1回再実行し、完了した試行の時間だけを集計しました。'
                   'この4問は通常設定の結果を見て選びました。</p>')
    for name, code in codes.items():
        content.append(f'<details id="x{name}"><summary>{name}　xhigh の解答</summary>'
                       f'<div class="detail"><pre><code>{escape(code.decode())}</code></pre></div></details>')
    key = '<h2>生成された解答</h2>'
    html = (root / "index.html").read_text()
    if html.count(key) != 1:
        raise ValueError("baseline report missing")
    html = html.replace(key, "\n".join(content) + '<h2>通常設定の解答　·　全44問</h2>')
    (root / "assessment.html").write_text(html)
    with ZipFile(root / "icpc-nuc-2022-2026.zip") as base, \
            ZipFile(root / "icpc-results.zip", "w", ZIP_DEFLATED) as out:
        out.writestr("index.html", html)
        for name in base.namelist():
            if name != "index.html":
                out.writestr(name, base.read(name))
        out.write(HERE / "results.json", "xhigh/results.json")
        for name, code in codes.items():
            out.writestr(f"xhigh/{name}.py", code)


if __name__ == "__main__":
    combine(Path(sys.argv[1]))
