"""Render the post-Q8 timing breakdown from summary.json to stdout."""
import json
import math
from pathlib import Path
from xml.sax.saxutils import escape

HERE = Path(__file__).resolve().parent
INK, MUTED, GRID = "#14283e", "#475d70", "#d7e1e9"
Q8, EXPERT, ATTENTION, OTHER, OUTSIDE = "#285ca6", "#008371", "#e3a339", "#8977b3", "#acbed0"
MODEL, TARGET = "#263f58", "#aa342b"


def label(x, y, text, size=16, anchor="start", color=INK, weight=400):
    print(f'<text x="{x:.2f}" y="{y}" text-anchor="{anchor}" font-size="{size}" '
          f'font-weight="{weight}" fill="{color}">{escape(text)}</text>')


def rect(x, y, width, height, color):
    print(f'<rect x="{x:.2f}" y="{y}" width="{width:.2f}" height="{height}" fill="{color}"/>')


def stack(x, y, width, height, maximum, parts, colors):
    if min(parts) < 0 or not 0 < sum(parts) <= maximum + 1e-8:
        raise ValueError("Invalid time partition")
    for part, color in zip(parts, colors, strict=True):
        span = width * part / maximum
        rect(x, y, span, height, color)
        x += span


def decode(doc):
    rows = []
    for key, name in (("short", "短文"), ("long", "4K")):
        metrics = ("q8", "experts", "attention", "score", "selection", "model", "interval")
        d = {k: doc["decode"][key][k]["mean"] for k in metrics}
        attention = d["attention"] + d["score"] + d["selection"]
        other = d["model"] - d["q8"] - d["experts"] - attention
        parts = (d["q8"], d["experts"], attention, other, d["interval"] - d["model"])
        rows.append((name, d["interval"], parts))
    colors = (Q8, EXPERT, ATTENTION, OTHER, OUTSIDE)
    limit = max(120, 20 * math.ceil(max(t for _, t, _ in rows) / 20))
    left, width = 150, 778
    label(36, 111, "継続生成", 21, weight=700)
    label(148, 110, "初回を除く平均受信間隔（ms/予測）", color=MUTED)
    label(1064, 110, "目標  10 tok/s（100 ms/予測）", 16, "end", TARGET, 700)
    for tick in range(0, limit + 1, 20):
        x = left + width * tick / limit
        rect(x, 133, 1, 105, GRID)
        label(x, 261, str(tick), 15, "middle", TARGET if tick == 100 else MUTED)
    for i, (name, total, parts) in enumerate(rows):
        y = 140 + 55 * i
        label(36, y + 25, name, 18, weight=600)
        stack(left, y, width, 36, limit, parts, colors)
        label(1064, y + 25, f"{total:.2f} ms", 19, "end", weight=700)
    x = left + width * 100 / limit
    for stroke, size in (("#ffffff", 5), (TARGET, 2.5)):
        print(f'<path d="M{x:.2f} 129v113" stroke="{stroke}" stroke-width="{size}" stroke-dasharray="6 4"/>')

    # Values below the bars keep labels legible for sub-millisecond segments.
    rect(28, 281, 1044, 106, "#f3f6f9")
    titles = ("Q8 投影", "選択専門家", "主注意＋索引採点・選択", "その他のモデル計算", "モデル外")
    label(46, 317, "ms/予測", 15, color=MUTED)
    for i, (name, _, _) in enumerate(rows):
        label(46, 343 + i * 29, name, weight=600)
    for j, (title, color, x) in enumerate(zip(titles, colors, (207, 357, 560, 786, 982), strict=True)):
        rect(x - 38, 292, 76, 4, color)
        label(x, 317, title, 16, "middle", weight=600)
        for i, (_, _, parts) in enumerate(rows):
            label(x, 343 + i * 29, f"{parts[j]:.2f}", 17, "middle")


def first(doc):
    label(36, 432, "初回予測まで", 21, weight=700)
    label(201, 431, "平均時間に占める割合と所要秒数", color=MUTED)
    for percent in (0, 25, 50, 75, 100):
        x = 150 + 5.1 * percent
        rect(x, 485, 1, 153, GRID)
        label(x, 473, f"{percent}%", 15, "middle", MUTED)
    for x, name, color in ((804, "モデル", MODEL), (934, "モデル外", OUTSIDE), (1064, "合計", None)):
        if color:
            rect(x - len(name) * 16 - 21, 460, 13, 13, color)
        label(x, 473, name, 16, "end", weight=600)
    for i, (key, name) in enumerate((("seed", "新規"), ("follow", "追記"), ("repeat", "再送"))):
        row = doc["first"][key]
        total, model = row["first_s"]["mean"], row["model_s"]["mean"]
        outside = total - model
        y = 491 + i * 52
        label(36, y + 25, name, 18, weight=600)
        stack(150, y, 510, 36, total, (model, outside), (MODEL, OUTSIDE))
        share = model / total
        for fraction, x, color in ((share, 150 + 255 * share, "white"),
                                   (1 - share, 405 + 255 * share, INK)):
            if fraction >= 0.15:
                label(x, y + 24, f"{fraction:.1%}", 16, "middle", color, 600)
        for x, sec in ((804, model), (934, outside), (1064, total)):
            label(x, y + 25, f"{sec:.2f} 秒", 17, "end", weight=700 if x == 1064 else 400)
    label(36, 670, "新規は4,066入力。追記と再送は4,182入力のうち、それぞれ4,048位置、4,160位置を再利用。", 15, color=MUTED)
    label(36, 697, "モデル外はMacの受信時間からモデル時間を引いた差で、通知や同期なども含む。数値は各項目で丸めた。", 15, color=MUTED)


def main():
    doc = json.loads((HERE / "summary.json").read_text())
    print('''<svg xmlns="http://www.w3.org/2000/svg" width="1100" height="722" viewBox="0 0 1100 722" role="img" aria-labelledby="title desc">
<title id="title">NUCでのQwen4の生成時間の内訳</title>
<desc id="desc">短文と4Kの継続生成を共通の時間軸で比較し、新規・追記・再送の初回予測を割合と秒数で示す。</desc>
<rect width="1100" height="722" fill="white"/>
<g font-family="'Hiragino Sans','Yu Gothic','Noto Sans CJK JP',system-ui,sans-serif" style="font-variant-numeric:tabular-nums">''')
    label(36, 41, "Qwen4 の生成時間の内訳", 26, weight=700)
    label(1064, 40, "NUC11PAHi3  ·  4スレッド  ·  Qwen4-35B-A3B  Q4_K_M", 16, "end", MUTED)
    label(36, 69, "短文は38入力・96予測、4Kは4,182入力・400予測。継続生成はそれぞれ4件の平均。", 15, color=MUTED)
    decode(doc)
    first(doc)
    print("</g></svg>")


if __name__ == "__main__":
    main()
