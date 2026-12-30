"""Regenerate speed tables only after the mismatch and physical evidence checks."""
from pathlib import Path
import sys
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import drift
import serving
from reproduce import cell

LABELS = (("first_s", "初回までの秒数"), ("total_s", "全体の秒数"),
          ("tps", "継続 tok/s"), ("predictions_per_s", "後続予測/秒"),
          ("full_tps", "入力時間込み tok/s"), ("tail_q8_ms", "後続 Q8 ms/位置"),
          ("tail_model_ms", "後続モデル ms/位置"), ("step_ms", "受信間隔の中央値 ms"),
          ("p95_ms", "受信間隔の p95 ms"), ("worst_ms", "最長の受信間隔 ms"))


def table(title, result):
    print()
    print(f"## {title}")
    print()
    s = result["comparison"]
    print(f'{result["inputs"]:,} 入力、{result["visible"]} 表示、{result["predictions"]} 予測。'
          f'継続速度は {s["gain_pct"]:+.2f}%、同じ周の {s["wins"]}/4 で向上。')
    print()
    a, b = result["configs"]
    print(f"| 指標 | {a} | {b} | 変化 |")
    print("|---|---:|---:|---:|")
    data = result["stats"][result["case"]]
    for key, label in LABELS:
        x, y = data[a][key], data[b][key]
        print(f'| {label} | {cell(x)} | {cell(y)} | {100*(y["median"]/x["median"]-1):+.2f}% |')


if __name__ == "__main__":
    root = HERE / "results"
    short, _, _ = drift.verify(root)
    long = serving.evaluate(root, serving.LONG, serving.configurations())
    print("# 継続生成と前処理の観測値")
    print()
    print("同じ j・4 スレッド。固定の 16 ID を復元。中央値 [最小, 最大]、各 4 回。"
          "変化は新/旧の比から計算。時間は負、速度は正が改善を示す。")
    print()
    print("外部参照と一致しなかったため、以下はそれぞれ別の診断。"
          "2 条件をまとめた事前仮説の採否には使わない。[判定と丸めの検査](../2026-12-30-nuc-qwen4-serving.md)")
    table("Python の区間統合、上限で打ち切り", short)
    table("既知の合成質問、最終位置までの独立した回帰検査", long)
