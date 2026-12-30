"""Replay the p matched-Q8, GDN and full decode trials. No network access."""
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import line_study as l
import micro_line
import stream_report as show


def report(root, stages, raw, recorded=True):
    print("# Q8の読み出し順、逐次演算、再帰状態の書き込みを比較\n")
    micro = show.verify_micro(micro_line, root/"line")
    print("## 単体の計算\n")
    print(f'検査したQ8は計{micro["rows"]:,}行。1反復の重みは{micro["read_bytes"]:,}バイト。'
          "line は内積、walk は読み出し。通常1周に4反復の平均を取り、4周の中央値 [最小, 最大] を記載。"
          "列数別の時間の中央値を足しても合計の中央値にはならない。"
          "GB/sは重みバイト数を合計の中央値で割った値。実メモリの転送量は未計測。")
    print("\n|方式|合計 ms|GB/s|"+"|".join(f"{n}列 ms" for n, _ in micro_line.SHAPES)+"|")
    print("|---|"+"---:|"*(2+len(micro_line.SHAPES)))
    for key, data in micro["modes"].items():
        t = data["total_ms"]
        speed = micro["read_bytes"]/t["median"]/1e6
        times = [show.show(data["by_shape_ms"][str(n)],4) for n, _ in micro_line.SHAPES]
        print(f"|{key}|{show.show(t)}|{speed:.2f}|"+"|".join(times)+"|")
    print("\nGDNの32ヘッドは1回ずつ計測。初期化後の状態で4周の中央値 [最小, 最大]。")
    print("\n|方式|GDN μs|\n|---|---:|")
    for key, value in micro["gdn_us"].items():
        print(f"|{key}|{show.show(value,2)}|")
    print("\n[通信記録](results/line/wire.log)・[集計](results/line/summary.json)")
    if not stages:
        return
    sub = root if recorded else root/"next"
    setup = l.run(sub, "prepare")
    print("\n## 追加配置\n")
    print("従来配置と[15条件の全配置](../2026-12-30-nuc-qwen4-stream/tables.md)を保持。")
    show.memory_table()
    show.row("LINE PACK", setup["seconds"], setup["before"], setup["after"], l.terminal.LINE_BYTES)
    print(f'\n再要求後の空きは{setup["repeated"]["free_bytes"]:,}バイト。'
          "[記録](results/prepare/wire.log)。")
    runs = {k: l.run(sub, k, raw=raw) for k in stages}
    base = runs["develop"]["base"]
    comparator = l.s.comparison_base(base, runs["develop"]["chosen"])
    l.require(all(v["base"] == comparator for k,v in runs.items() if k != "develop"),
              "changed comparator")
    show.trials(sub, runs, l.CASES, base)


if __name__ == "__main__":
    a = show.parse(l.STAGES[1:])
    report(a.root or HERE/"results", a.stages, a.raw, a.root is None)
