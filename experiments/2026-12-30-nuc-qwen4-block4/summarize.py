"""Recompute the grouped projection tables after checking the hardware evidence."""
import argparse
import json
from pathlib import Path
import sys
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import blocks
from block_probe import LABELS, evaluate
from bottleneck import Q8
from q8study import read_rows, require
from reproduce import J, cell, receipt
from score import tag

K = "5e4e900adc18b87cd1e1175d6d6ab68f3d848962956c57cd678a3faf8c5be87a"


def firmware(root):
    def log(name):
        return (root / (name + ".log")).read_text().splitlines()
    asm = json.loads((root / "image.json").read_text())
    require(asm["sha256"] == K and len(asm["previous"]) == 4, "firmware version")
    require({k: (v["weight_bytes"], v["static"]) for k, v in asm["kernels"].items()}
            == {"2x512": (544, 106), "2x2048": (544, 106), "2x4096": (544, 106),
                "4x2048": (544, 198)}, "wrong kernel summary")
    require(f"image {K}" in log("verify") and "restore/readback sites 24" in log("verify"),
            "CPU-state verification")
    b = log("bochs")
    cmd = "Q4 TEST tvfast 4 block4"
    require([r for r in b if r.startswith("CPU ")] ==
            [f"CPU {cpu} EFI {K}" for cpu in ("tigerlake", "corei7_skylake_x")]
            and b.count("PASS") == 2
            and sum(s.startswith(f"{cmd} -> {cmd} 2112 ") for s in b) == 1
            and b.count(f"{cmd} -> ERROR Q4 config") == 1, "CPU emulation")
    sw = log("switch")
    require(log("boot")[-1] == f"Q4_VM_OK {K}" and sw[0].startswith(f"Origin {J} ")
            and sw[-1] == f"Q4_SWITCH_VM_OK {K}", "signed VM")
    # The VM closes its second application explicitly after more protocol checks.
    require(sw[-2] == "BYE" and sw.count("BYE") == 2, "VM teardown")
    verify_switch(sw[:sw.index("DETACHED")+1])


def verify_switch(rows):
    require(rows.count(f"Q4 candidate {K}") == rows.count("BYE") == 1
            and rows.index("Q4 JOINT 1") < rows.index("> Q4 BLOCK4") < rows.index("BYE")
            < rows.index("EFI VERIFIED 1") < rows.index("Q4 BLOCK4 1"), "signed handoff")
    require(rows[rows.index("> Q4 BLOCK4")+1] == "ERROR Q4 command", "wrong origin")


def physical(root):
    rows = (root / "board.log").read_text().splitlines()
    verify_switch(rows)
    require("Q4 STATUS 1 1 491 491 32897838496 32897838496 1 0" in rows
            and "Q4 STATUS 1 1 0 491 0 32897838496 1 0" in rows
            and rows[-1].startswith("Q4_SWITCH_OK ") and rows[-2] == "DETACHED",
            "hardware handoff")
    require(receipt([root / "transfer.log"]) == json.loads((root / "receipt.json").read_text()),
            "transfer mismatch")


def read_bytes(row):
    # Packed Q8 weight loads (including FP16 scales) to the first prediction.
    # A pair avoids one weight stream per two positions. The quad saves one
    # more on the input side, excluding 4096-column and 512-column kernels.
    name, n = row["method"], len(row["input"])-row["skipped"]
    twos, fours = row["twos"], row["fours"]
    require(0 <= twos*2 + fours*4 < n and ("tvfast", name) in blocks.CONFIGS, "invalid groups")
    units = Q8["gdn_qkvz"] + Q8["gdn_out"] + Q8["attention"]
    extra = Q8["gdn_qkvz"] + 10 * 2048 * (8192+512+512) * 34 // 32
    if name in ("share4", "both4"):
        units += Q8["shared"]
        extra += 2*Q8["shared"]//3
    base = (sum(Q8.values()) - Q8["lm_head"])*n + Q8["lm_head"]
    return base - (twos+2*fours)*units - (fours*extra if name in ("quad4", "both4") else 0)


def tables(root):
    firmware(root)
    physical(root)
    runs = blocks.run(root, "confirm")
    micro = evaluate(root / "micro")
    print("# 共有専門家と 4 位置の内積")
    print()
    print("分布は中央値 [最小, 最大]。詳細照合を計時に含めていない。"
          "[事前の計画と結論](../2026-12-30-nuc-qwen4-block4.md)")
    print()
    print("## 合成の投影")
    print()
    print("4 位置。各 8 反復の平均を 5 周。入力変換を含む。")
    print()
    print("| 行列 | 列 × 行 | 処理 | ミリ秒 |")
    print("|---|---:|---|---:|")
    for name, dims in zip(LABELS, blocks.block_probe.SHAPES, strict=True):
        label, op = name.split("_")
        print(f'| {label} | {dims[0]} × {dims[1]} | {op} | {cell(micro["ms"][name])} |')
    for stage, key in (("develop", "開発"), ("confirm", "独立確認")):
        print()
        print(f"## {key}")
        print()
        print("4 周。初回は Mac の要求から最初の予測まで。Q8 は全評価位置平均。"
              "読出しは初回の対象になる Q8 重みの計算上の量で、メモリバスの測定値とは異なる。")
        print()
        print("| 問題 | 入力 | 方式 | 初回 秒 | 継続 tok/s | Q8 ms/位置 | 初回読出し GB | ジョブ数 |")
        print("|---|---:|---|---:|---:|---:|---:|---:|")
        examples = read_rows(root / stage)
        for case, by_mode in runs[stage]["stats"].items():
            for mode, s in by_mode.items():
                r = next(r for r in examples if r["case"] == case and not r["audit"]
                         and mode == tag((r["mode"], r["method"])))
                print(f'| {case} | {len(r["input"])} | {r["method"]} | {cell(s["first_s"])} | '
                      f'{cell(s["tps"])} | {cell(s["all_q8_ms"])} | {read_bytes(r)/1e9:.3f} | '
                      f'{r["stats"]["jobs"]:,} |')
        print()
        print("| 対照からの変更 | 初回短縮率 | 勝数 | 継続の変化 | Q8 短縮率 |")
        print("|---|---:|---:|---:|---:|")
        for label, comparison in {**runs[stage]["comparison"],
                                  **runs[stage].get("conditional", {})}.items():
            v = comparison["values"]
            print(f'| {label} | {v["first_s"]["gain_pct"]:+.2f}% | {v["first_s"]["wins"]}/4 | '
                  f'{v["tps"]["gain_pct"]:+.2f}% | {v["all_q8_ms"]["gain_pct"]:+.2f}% |')
    print()
    print(f'開発候補は `{tag(runs["develop"]["candidate"])}`。'
          f'独立確認後の選択は `{tag(runs["confirm"]["selected"])}`。')
    print()
    print("## 境界検査")
    print()
    print("| 入力 | 方式 | 位置数 | 初回 秒、詳細検査を含む | ジョブ数 |")
    print("|---|---|---:|---:|---:|")
    for r in runs["edge"]["boundaries"]:
        print(f'| {r["case"]} | {r["method"]} | {r["positions"]} | {r["first_s"]:.3f} | {r["jobs"]:,} |')
    print()
    n, p, a, f = [sum(x["meta"][field] for x in runs.values()) for field in
                  ("requests", "predictions", "detailed", "full_predictions")]
    print(f"全 {n} 要求、{p:,} 予測。うち詳細 {a} 要求で {f:,} 予測、"
          f"{f * 248320:,} 個の語彙得点をダイジェストで比較した。")


def output_tables(root):
    import long_output
    extra = long_output.study(root, long_output.NEW)
    prior = long_output.study(root, long_output.OLD)
    print()
    print("## 選択後の追加検査")
    print()
    print(f'intervals の {prior["visible"]} 表示は {", ".join(prior["configs"])} で'
          "従来の NUC と全得点・経路が一致。既知の Mac との差は残る。")
    print()
    print(f'by_length は {extra["inputs"]} 入力、{extra["visible"]} 表示。'
          f'{"終了予測あり" if extra["eog"] else "上限で打ち切り"}。'
          "初回までと継続の両方で事前の基準を満たすかを別に検査した。")
    print()
    print("| 方式 | 初回 秒 | 継続 tok/s | 予測/秒 | 全体 秒 | 後続 Q8 ms/位置 |")
    print("|---|---:|---:|---:|---:|---:|")
    for mode, s in extra["stats"][long_output.NEW].items():
        print(f'| {mode} | {cell(s["first_s"])} | {cell(s["tps"])} | '
              f'{cell(s["predictions_per_s"])} | {cell(s["total_s"])} | {cell(s["tail_q8_ms"])} |')
    print()
    v = extra["comparison"]["values"]
    print(f'初回短縮 {v["first_s"]["gain_pct"]:+.2f}%（{v["first_s"]["wins"]}/4）、'
          f'継続の変化 {v["tps"]["gain_pct"]:+.2f}%（{v["tps"]["wins"]}/4）。'
          f'判定は {extra["comparison"]["result"]}。この結果は方式選択に使わない。')


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path, nargs="?", default=HERE / "results")
    p.add_argument("--firmware-only", action="store_true")
    args = p.parse_args()
    if args.firmware_only:
        firmware(args.root)
        print("Q4_BLOCK_VM_OK", K)
    else:
        tables(args.root)
        output_tables(args.root)
