"""Report the sustained, paired experiment on p separately from the candidate EFI."""
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import steady_study as t
import stream_report as show
import base_control


def report(root, stages, raw):
    t.require(stages and stages[0] == "dedup" and len(stages) == len(set(stages)),
              "include paired trial first")
    rows = {k:t.run(root,k,raw=raw) for k in stages}
    paired = rows["dedup"]
    a, b = t.controls()
    base, chosen = t.selection(a,b,paired)
    print("# 版 p の長い生成でBF16の2方式を隣り合わせて比較\n")
    print(f"探索で {a} と {b} を比較。確認では {base} と {chosen} を比較。")
    if all(k in rows for k in t.CASES):
        passed = all(rows[k]["results"][chosen]["reached"] for k in t.CASES)
        print("未使用2問でのNUCの10表示 tok/s の判定は"+("達成。" if passed else "未達。"))
        if any(rows[k].get("reference") == "deferred" for k in t.CASES):
            print("外付けSSDを取り外したため、Macでの同じ重みによる独立照合は保留。")
    show.protocol()
    print("\n|段階|専門家配置の使用|ルータ配置の使用|BF16短縮|BF16範囲外|")
    print("|---|---:|---:|---:|---:|")
    for key, data in rows.items():
        t.require(key == "dedup" or (data["base"], data["chosen"]) == (base,chosen),
                  "comparison changed")
        print("|"+key+"|"+"|".join(f"{n:,}" for n in data["projections"])+"|")
    for key,data in rows.items():
        show.study(root,key,data,base=data["base"])
    if (root/"control").exists():
        completed = [case for case in base_control.CASES
                     if (root/"control"/case/"summary.json").is_file()]
        t.require(len(completed) == len(base_control.CASES), "incomplete single-CPU controls")
        print("\n## 1論理CPUでの追加照合\n")
        print("同じNUCで全入力を逐次計算。4本の計算と照合した。Macの外部参照とは別に記録する。")
        print("\n|質問|入力|予測|停止|\n|---|---:|---:|---|")
        for case in completed:
            item = base_control.check(case,root.parent if raw else None)
            stop = "終了ID" if item["eog"] else "上限"
            print(f'|[{case}](results/control/{case}/diagnose/base.log)|'
                  f'{item["inputs"]}|{item["predictions"]}|{stop}|')


if __name__ == "__main__":
    import argparse
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("root", type=Path, nargs="?")
    p.add_argument("--stages", nargs="+", choices=t.STAGES, default=t.STAGES)
    p.add_argument("--raw", action="store_true")
    args = p.parse_args()
    report(args.root or HERE/"results",args.stages,args.raw)
