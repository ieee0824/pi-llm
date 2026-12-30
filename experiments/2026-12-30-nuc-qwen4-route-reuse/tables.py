"""Replay the signed guest's trace controls and estimate logical Q4_K reads."""
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from reuse import BYTES, summarize


def pct(values):
    return " / ".join(f"{values[k]:.2f}" for k in ("low", "median", "high"))


def render(root):
    dev = summarize(root)
    confirmation = summarize(root, confirm=True)
    cases = dev["cases"] | confirmation["cases"]
    print("# 入力中の専門家の重複")
    print()
    print("各割合は 1 位置ずつの読出しに対する削減余地（%）。"
          f"専門家の選択 1 件につき gate、up、down の合計 {BYTES:,} バイト。"
          "固定部 16 個と最後の 1 位置を除く。削減量は同じ組内で同じ重みを再読しない場合の論理量。"
          "キャッシュミスや実行時間は別に測る。")
    print()
    print("|区分|入力|位置|1 位置の延べ件数|隣接 2|4 内で対|4 内で全件|全件の削減 GiB|")
    print("|---|---|---:|---:|---:|---:|---:|---:|")
    for name, c in cases.items():
        label = "探索" if name in dev["cases"] else "確認"
        q = c["quad"]
        print(f'|{label}|{name}|{c["positions"]}|{q["selections"]}|'
              f'{c["pair"]["reduction_pct"]:.2f}|{q["paired_only_pct"]:.2f}|'
              f'{q["reduction_pct"]:.2f}|{q["saved_bytes"]/2**30:.3f}|')
    print()
    print("## 局所性と割当")
    print()
    print("4 位置で全件共用した場合。分布は最小 / 中央 / 最大。無作為の並べ替えは"
          "各入力の全層を一緒に移動して 256 回。出現数は専門家 ID が同一の組を"
          "層ごとに数えたもの。割当の偏りは同一 ID を分けずに 4 スレッドへ割り振った場合。")
    print()
    print("|入力|層ごと %|並べ替え %|一様独立 %|1 / 2 / 3 / 4 回の組数|不均等な層と組|最長担当 / 均等（総計、最悪）|")
    print("|---|---:|---:|---:|---:|---:|---:|")
    for name, c in cases.items():
        q = c["quad"]
        hist = " / ".join(map(str, q["by_multiplicity"]))
        print(f'|{name}|{pct(q["per_layer_pct"])}|{pct(c["shuffled"])}|{q["uniform_pct"]:.2f}|'
              f'{hist}|{q["uneven"]} / {q["layer_groups"]}|{q["lane_ratio"]:.5f}, '
              f'{q["worst_ratio"]:.3f}|')
    print()
    print("## 生成部分の事後集計")
    print()
    print("各時点で未来の入力が既知と仮定した参考値。自己回帰の生成速度には適用できない。")
    print()
    print("|入力|後続位置|4 内で対 %|4 内で全件 %|")
    print("|---|---:|---:|---:|")
    for name, c in cases.items():
        q = c["decode_oracle"]
        if q is not None:
            print(f'|{name}|{c["decode_positions"]}|{q["paired_only_pct"]:.2f}|'
                  f'{q["reduction_pct"]:.2f}|')
    print()
    print("確認 2 問の 10% 基準による判定は " + {"supported": "支持", "uncertain": "保留",
          "rejected": "反証"}[confirmation["decision"]] + "。")


if __name__ == "__main__":
    render(HERE / "results")
