"""Verify both generations of comparisons before summarizing the end-to-end result."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
import sustained as trial
import stream_report as show
import base_control


def report(root, raw=False):
    a,w = trial.controls()
    first = trial.run(root,"dedup",raw=raw)
    tests = {"dedup":first}
    if first["chosen"] == w:
        for key in trial.BOUNDS:
            tests[key] = trial.run(root,key,raw=raw)
    else:
        trial.require(first["chosen"] == a and all(not (root/k).exists() for k in trial.BOUNDS),
                      "inconsistent selection or unexpected trials")
    held = {k:trial.run(root,k,raw=raw) for k in trial.CASES}
    tests.update(held)
    choice,ten,lift = trial.final(a,w,held)
    print("# 元の4スレッド方式からの継続生成の変化\n")
    print(f"直前に選抜した {a} と、同一の配置で16ビットの部分和を使う {w} を比較。")
    print(f"未使用の2問で {trial.d.BASE} と比較し、最終選択は {choice}。")
    print("両問での10%以上の向上（直前の選抜対従来版）は"+("確認。" if lift else "未確認。"))
    print("両問での10表示 tok/s は"+("達成。" if ten else "未達。"))
    if any(r.get("reference")=="deferred" for r in held.values()):
        print("NUC内の照合は完了。外付けSSDを外しているためMac上での独立照合は保留。")
    show.protocol()
    print("\n|段階|専門家配置の使用|ルータ配置の使用|BF16短縮|BF16範囲外|")
    print("|---|---:|---:|---:|---:|")
    for key,data in tests.items():
        print("|"+key+"|"+"|".join(f"{n:,}" for n in data["projections"])+"|")
    for key,data in tests.items():
        show.study(root,key,data,base=data["base"])
        if "relative_to_a" in data:
            alt = data["relative_to_a"]
            print(f'\n{w} の {a} に対する差は {alt["gain_pct"]:+.2f}%、{alt["wins"]}/4 勝。')
    if (root/"control").exists():
        print("\n## 事後検査。共通部復元と入力集約を使わない1論理CPUとの一致\n")
        for key in held:
            verified = base_control.check(key,root.parent if raw else None)
            print(f'- [{key}](results/control/{key}/diagnose/base.log) は'
                  f'{verified["inputs"]}入力・{verified["predictions"]}予測で一致。')


if __name__=="__main__":
    parser = argparse.ArgumentParser(description=__doc__,allow_abbrev=False)
    parser.add_argument("root",type=Path,nargs="?",default=HERE/"results")
    parser.add_argument("--raw",action="store_true")
    args = parser.parse_args()
    report(args.root,args.raw)
