"""Generate the Markdown measurement tables after the offline evidence checks."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from analyze import name, probe_summary, read_stage, summarize, TICKS
from audit import audit
from bench import STAGES, SELECTED
from layout import require
from probes import LENGTHS


def interval(x, digits=2):
    if x is None:
        return "—"
    return (f"{x['median']:.{digits}f} "
            f"({x['min']:.{digits}f}–{x['max']:.{digits}f})")


def table(*values):
    print("| " + " | ".join(str(v) for v in values) + " |")


def header(*columns):
    table(*columns)
    table("---", *(["---:"] * (len(columns) - 1)))


def kernels(path):
    p = probe_summary(path / "probes")
    u = p["us"]
    print("## 1層・1位置の単体検査\n")
    print("人工入力。各5回の中央値（最小–最大）、単位は µs。"
          "GDN は32ヘッドの次状態と出力、注意は16ヘッドの処理。"
          "同一の再帰・注意カーネルについて1、2、4本を切り替えた。\n")
    header("処理・位置数", "旧1本", "改善1本", "改善2本", "改善4本")
    for n in LENGTHS:
        kind = "kv" if n else "gdn"
        labels = ["base-1"] + [f"{kind}-{w}" for w in (1,2,4)]
        table(f"注意 {n}" if n else "GDN",
              *(interval(u[f"{n}-{label}"], 1) for label in labels))
    print(f"\nGDN の状態交換と4分割のみでは {interval(u['0-swap-4'], 1)} µs。\n")


def speed(rows):
    subset = [r for r in rows if not r["audit"]]
    if not subset:
        return
    cases = list(dict.fromkeys(r["case"] for r in subset))
    for case in cases:
        if case != cases[0]:
            print()
        group = [r for r in subset if r["case"] == case]
        data = summarize(group)
        profiles = data["by_mode"]
        first = group[0]
        print(f"### {case} ・ 入力 {len(first['input'])} ・ 表示 {first['visible']}\n")
        header("方式・本数", "初回秒", "継続 tok/s", "全体秒", "予測/秒")
        for mode, result in profiles.items():
            t = result["timing"]
            require(t["first_s"]["n"] == 4, "missing timings")
            table(mode, *(interval(t[k]) for k in ("first_s", "tps", "total_s", "predictions_per_s")))
        print()
        if data["comparisons"]:
            print("各欄は中央値の改善率と、同じ周で改善した回数（全4回）。"
                  "正値が改善。時刻や予測列が異なる別の段階をまたいで引き算しない。\n")
            header("比較元 → 比較先", "初回短縮", "継続増加", "合計短縮")
            for comparison, metrics in data["comparisons"].items():
                def pct(key):
                    return (f"{metrics[key]['improvement_pct']:+.2f}%"
                            f" ({metrics[key]['wins']}/4)") if key in metrics else "—"
                table(comparison.replace("/", " → "), pct("first_s"), pct("tps"), pct("total_s"))
            print()
        print("<details><summary>1位置の内訳、CPUの仕事量と状態保護</summary>\n")
        print("各欄の中央値、時間は ms。区間の中央値の和と合計の中央値は異なりうる。"
              "仕事の単位は行、8行のタイル、ヘッド等を含み、方式が違えば単純に比較できない。"
              "専門家をまとめて処理した場合は Q4_K が集約欄に移る。\n")
        header("方式", "Q4", "Q8", "BF16", "F32", "集約", "GDN", "注意", "その他", "計")
        for mode, stats in profiles.items():
            prof = stats["profile_ms_per_position"]
            table(mode, *(f"{prof[k]['median']:.2f}" for k in TICKS),
                  f"{stats['cpu_ms_per_position']['median']:.2f}")
        print()
        header("方式", "同期ジョブ", "保護・復元", "担当単位 (CPU 0, 2, 3, 1)")
        for mode, stats in profiles.items():
            same = [r for r in group if name(r) == mode]
            # Guard counts can differ for an expert row crossing a page.
            require(all(r["stats"]["work"] == stats["lane_work"] for r in same),
                    f"inconsistent work within {mode}")
            table(mode, f"{stats['jobs']['median']:,.0f}", f"{stats['calls']['median']:,.0f}",
                  ", ".join(str(n) for n in stats["lane_work"]))
        print("\n</details>")


def render(path, through, winner, refs, previous):
    evidence = audit(path, through, winner, references=refs, previous=previous)
    print("# NUC11PAHi3 での Qwen4-35B-A3B 測定表\n")
    print("Q4_K_M、テキスト1系列。数値は各方式4回の中央値（最小–最大）。"
          "詳細照合は速度の統計から除いた。継続は最初の1個を除いた表示数を、"
          "最初の予測から終了予測を含む最後の予測までの時間で割る。"
          "「予測/秒」だけは終了を個数にも含めた。転送と初期配置は時間外。"
          "総時間は送信から終了応答までで、初回スコアの読出しは含めない。\n")
    total = evidence["totals"]
    print(f"集計対象は {total['n']} 試行、{total['predictions']} 予測。"
          f"うち詳細照合は {total['detailed']} 試行の {total['audited_predictions']} 予測全語彙と "
          f"{total['audited_positions']} 位置の専門家・係数。"
          "同じ入力の反復を含む。\n")
    if evidence["mac_predictions"] is not None:
        print(f"独立した Mac の全語彙照合は {len(evidence['prompts'])} 問で "
              f"{evidence['mac_predictions']} 予測。Mac 上の経路は計測していない。\n")
    kernels(path)
    labels = {"speed":"計算の段階比較", "long":"256位置での注意の比較",
              "panels":"重みの配置", "gates":"活性化関数", "scale":"採用方式の本数比較",
              "long-final":"採用方式での256位置", "serving":"未使用2問での確認"}
    for stage in STAGES[:STAGES.index(through)+1]:
        if stage in labels:
            if stage != "speed":
                print()
            print("## " + labels[stage] + "\n")
            group, _ = read_stage(path / stage, stage, winner if stage in SELECTED else None)
            speed(group)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("path", type=Path)
    p.add_argument("--through", choices=STAGES, default="serving")
    p.add_argument("--winner")
    p.add_argument("--nuc-only", action="store_true")
    p.add_argument("--previous", type=Path)
    a = p.parse_args()
    render(a.path, a.through, a.winner, not a.nuc_only, a.previous)
