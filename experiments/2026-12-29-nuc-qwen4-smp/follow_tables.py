"""Print the paired comparisons after checking every archived trial offline."""
import argparse
from collections import defaultdict
import json
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from followup import F_SEED, F_PREFIX, G, LIMIT, STEPS, PLANS, run
from analyze import pair, spread, require


def fmt(stats, precision=3):
    if not stats:
        return "—"
    return (f"{stats['median']:.{precision}f} "
            f"({stats['min']:.{precision}f}–{stats['max']:.{precision}f})")


def delta(item):
    if not item:
        return "—"
    return f"{item['improvement_pct']:+.2f}% ({item['wins']}/4)"


def rows_at(root, phase):
    return [json.loads(s) for s in (root / phase / "runs.jsonl").read_text().splitlines()]


def per_position(r, index):
    count = len(r["input"]) + len(r["tokens"]) - 1 - r["skipped"]
    require(count > 0, "no computed positions")
    return 1000 * r["stats"]["ticks"][index] / (count * r["hz"])


def render(phase, rows, group=False):
    by_case = defaultdict(lambda: defaultdict(list))
    for r in rows:
        if r["iteration"]:
            case = r["case"] + ("/" + r["cache"] if group else "")
            label = r["method" if group else "arm"]
            by_case[case][label].append(r)
    print(f"\n## {phase}")
    print("\n| 質問 | 方式 | 初回 秒 | 表示 tok/s | 予測/秒 | 合計 秒 | Q8 ms/位置 |")
    print("|---|---|---:|---:|---:|---:|---:|")
    tests = []
    for key, methods in by_case.items():
        for label, data in methods.items():
            require([r["iteration"] for r in data] == [1,2,3,4], "order")
            row = [fmt(spread([r[name] for r in data]))
                   for name in ("first_s", "tps", "predictions_per_s", "total_s")]
            row.append(fmt(spread([per_position(r, 1) for r in data])))
            print(f"| {key} | {label} | " + " | ".join(row) + " |")
        if phase.startswith("seed"):
            pairs = [(m,n) for m,n in zip(PLANS[::2],PLANS[1::2]) if n in methods]
        elif group:
            pairs = [("off", n) for n in methods if n != "off"]
            for width in ("2", "4"):
                for a, b in (("order","reuse"),("reuse","pair")):
                    if a+width in methods and b+width in methods:
                        pairs.append((a+width,b+width))
        else:
            pairs = [("off", "hit")]
        for left, right in pairs:
            test = pair(methods[left],methods[right])
            stats = [delta(test.get(k)) for k in ("first_s","tps","total_s")]
            tests.append(f"| {key} | {left} → {right} | " + " | ".join(stats) + " |")
    print("\n| 質問 | 比較 | 初回短縮 | 表示増加 | 合計短縮 |")
    print("|---|---|---:|---:|---:|")
    for line in tests:
        print(line)


def main():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--through", choices=STEPS, default=STEPS[-1])
    stage = cli.parse_args().through
    meta = run(stage)
    print("# Qwen4 の補正、履歴、既知入力の処理を分けた比較")
    print("\nNUC11PAHi3、4 スレッド、同じ Q4_K_M。通常各 4 回の中央値（最小–最大）。"
          "初回は送信開始から最初の予測、合計は終了応答まで。固定文の作成、詳細照合、"
          "予熱、得点の読み出しと重みの転送を速度比較から除いた。初回後の表示個数と"
          "予測数は、どちらも最初の予測から最後の予測までの秒数で割った。"
          "表示 1 個以下は継続表示なし。Q8 は累計の該当区間を実際に計算した位置数で割る。")
    print("\n比率は中央値同士。正なら右が改善。括弧内は同じ周で勝った回数。"
          "開発と確認の質問は異なる。方式選定は事前の指定どおりで、"
          "追加の条件間比較は探索に限る。")
    print("\n[再生と集計の手順](README.md) ・ [判定と全件数](followup.json)")
    for phase in ("seed","seed-confirm"):
        render(phase, rows_at(F_SEED, phase))
    print(f"\n補正実験後の採用方式は `{meta['mode']}`。")
    if stage == "seed":
        return
    for phase in ("prefix","prefix-confirm"):
        render(phase, rows_at(F_PREFIX, phase))
    cold = next(r for r in rows_at(F_PREFIX,"prefix") if r["arm"]=="cold")
    print(f"\n固定文を初めて作る 1 回は初回 {cold['first_s']:.3f} 秒、合計 {cold['total_s']:.3f} 秒。"
          "境界例と破棄・再作成は [該当ログ](../2026-12-29-nuc-qwen4-prefix/results/prefix/runs.jsonl) に記録。")
    if stage == "prefix":
        return
    for phase in ("develop","confirm"):
        render(phase, rows_at(G, phase), group=True)
    print(f"\n複数位置の確認対象は `{meta['selection']['choice']}`、最終設定は `{meta['prefill']}`。"
          "off は単位置。スラッシュの後は共通文の再利用の有無。"
          "境界例は [照合用の測定](../2026-12-29-nuc-qwen4-prefill/results/edge/runs.jsonl)。")
    if stage == "prefill":
        return
    print("\n## 文脈上限の検査")
    print("\n各 1 回、全件詳細照合あり。A は単位置、B は最終方式で共通 16 位置を復元。"
          "短文の計算位置数には継続生成を含む。")
    print("\n| 入力 | 方式 | 実計算位置数 | 初回 秒 | Q8 ms/位置 | GDN ms/位置 | 注意 ms/位置 |")
    print("|---|---|---:|---:|---:|---:|---:|")
    for r in rows_at(LIMIT,"limit"):
        n = len(r["input"])+len(r["tokens"])-1-r["skipped"]
        profile = " | ".join(f"{per_position(r,i):.3f}" for i in (1,5,6))
        print(f"| {r['case']} | {r['arm']} | {n} | {r['first_s']:.3f} | {profile} |")


if __name__ == "__main__":
    main()
