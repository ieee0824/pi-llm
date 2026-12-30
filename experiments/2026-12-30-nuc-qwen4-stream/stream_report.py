"""Verify archived p trials. Compute timings from the wire transcript offline."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
DENSE = HERE.parent/"2026-12-30-nuc-qwen4-dense-stream"
LINE = HERE.parent/"2026-12-30-nuc-qwen4-contiguous"
sys.path[:0] = [str(HERE), str(DENSE)]
import micro_dense
import micro_stream
import stream_study as s
from stream_study import d, prepare, q8, require, terminal
from decode_report import show, study, receipt


def verify_micro(module, path):
    data = module.analyze(path)
    require(json.loads((path/"summary.json").read_text()) == data, "micro replay")
    return data


def probes(root, dense):
    rout = verify_micro(micro_stream, root/"micro")
    bf = verify_micro(micro_dense, dense/"dense")
    print("## 単体の計算\n")
    print(f'専門家とルータは{rout["values"]:,}個、BF16は{bf["values"]:,}個を照合。'
          "時間は予熱後4周の中央値 [最小, 最大]。保護は計測1組あたりの全CPU合計。"
          "人工値を繰り返すため、実際の選択頻度や重みの再利用とは異なる。")
    print("\n|方式|専門家 ms|ルータ ms|BF16 ms|保護|")
    print("|---|---:|---:|---:|---:|")
    for source in (rout, bf):
        for name, r in source["modes"].items():
            row = [name] + [show(r.get(k+"_ms")) for k in ("expert", "router", "bf16")]
            print("|"+"|".join(row)+f'|{r["guards"]}|')
    print("\n[専門家とルータ](results/micro/wire.log)・"
          "[BF16](../2026-12-30-nuc-qwen4-dense-stream/results/dense/wire.log)")


def row(task, seconds, before, after, size):
    diff = before["free_bytes"] - after["free_bytes"]
    print(f'|{task}|{seconds:.4f}|{size:,}|{diff:,}|{after["free_bytes"]:,}|'
          f'{after["largest_bytes"]:,}|')


def memory_table():
    print("\n|準備|所要秒|配置バイト|空きの減少|残りバイト|最大連続バイト|")
    print("|---|---:|---:|---:|---:|---:|")


def setup(root, link):
    rec = receipt([link/"transfer.log"])
    require(json.loads((link/"receipt.json").read_text()) == rec, "transfer log")
    a = prepare.run(root)
    mem = a["memory"]
    print("\n## 常駐と準備\n")
    print(f'転送{rec["bytes"]:,}バイト、{rec["verified_chunks"]}断片を照合。'
          f'直後の空きは{mem[0]["free_bytes"]:,}バイト。'
          "空きの減少には最初の実行用領域やページの丸めも含む。")
    memory_table()
    sizes = (terminal.PANEL_BYTES, prepare.R, prepare.E, prepare.D)
    for i, (task, _) in enumerate(prepare.PACK):
        row(task, a["seconds"][task], mem[i], mem[i+1], sizes[i])
    print(f'\n準備の再要求後の空きは{a["after_repeat"]["free_bytes"]:,}バイト。'
          "[記録](results/prepare/wire.log)。")


def protocol():
    print("\nNUC11PAHi3、Q4_K_M、4論理CPU、単系列の貪欲生成。"
          "通常4周の中央値 [最小, 最大]。先頭の受信から最後の予測受信までで、"
          "2個目以降の表示個数を割る。終了IDは時間だけに算入。"
          "固定部16位置の再作成と詳細検査を除外する。初回には固定部を除く入力処理を含む。"
          "保護最長は詳細検査時に各論理CPUで観測した最大。割り込み復帰後の待ちも含み得る。"
          "境界試験のみの段階は速度を採用しない。")


def trials(root, runs, cases, base):
    chosen = runs["develop"]["chosen"]
    print("\n## 本モデル\n")
    print(f"探索の対照は {base}、選抜は {chosen}。")
    if all(k in runs for k in cases):
        ok = all(runs[k]["results"][chosen]["reached"] for k in cases)
        print("確認2問の10表示トークン/秒の判定は"+("達成。" if ok else "未達。"))
        if any(runs[k].get("reference") == "deferred" for k in cases):
            print("NUC上の判定。外付けSSDを取り外したため、Macでの同じ重みによる独立照合が残っている。")
    protocol()
    print("\n|段階|専門家配置の使用|ルータ配置の使用|BF16短縮|BF16範囲外|")
    print("|---|---:|---:|---:|---:|")
    for name, data in runs.items():
        print("|"+name+"|"+"|".join(f"{n:,}" for n in data["projections"])+"|")
    print("\n位置ごとの各射影の合計回数。詳細検査、固定部の作成も含む。")
    for name, data in runs.items():
        require(data["chosen"] == chosen, "inconsistent selection")
        control = data["base"]
        if control != base:
            print(f"\n{name} は追加案に勝者がなく {control} との再比較。")
        study(root, name, data, base=control)


def report(root, stages, raw, recorded=True):
    print("# 専門家、ルータ、BF16の可逆配置を比較\n")
    dense = DENSE/"results" if recorded else root
    link = LINE/"results" if recorded else root
    probes(root, dense)
    if not stages:
        return
    setup(root, link)
    runs = {k: s.run(root, k, raw=raw) for k in stages}
    trials(root, runs, s.CASES, s.BASE)


def parse(stages):
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("root", type=Path, nargs="?", help="local measurement root")
    p.add_argument("--stages", nargs="*", choices=stages, default=stages)
    p.add_argument("--raw", action="store_true")
    a = p.parse_args()
    require(not a.stages or (a.stages[0] == "develop" and len(a.stages) == len(set(a.stages))),
            "include develop first and no duplicates")
    return a


if __name__ == "__main__":
    args = parse(s.STAGES)
    report(args.root or HERE/"results", args.stages, args.raw, args.root is None)
