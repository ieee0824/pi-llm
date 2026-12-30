"""Check the measured image, handoff, arithmetic and all recorded timing rows."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import experts
from experts import A, V, G, P, GV, PV, empty_probe, require
import summarize as predecessor
from reproduce import cell, receipt
from score import tag

IMAGE = "cc18ddc05b28c5b758ee25b7b013fa48fcb8944cf43b157fd14a7a83825c85b0"
LABEL = {A: "A", V: "V", G: "G", P: "P", GV: "GV", PV: "PV"}


def firmware(root):
    def log(name):
        return (root / (name + ".log")).read_text().splitlines()
    asm = json.loads((root / "image.json").read_text())
    prior = json.loads((root / "previous-loops.json").read_text())
    require(prior["sha256"] == asm["sha256"] == IMAGE
            and len(prior["previous"]) == len(prior["kernels"]) == 4, "wrong firmware")
    kernels = asm["kernels"]
    require(kernels["pair_64_bytes"] == dict(input=128, packed_weights=128, unpacked_scales=8)
            and kernels["pair_64"]["instructions"]["vpdpwssd"] == 16
            and kernels["pair_64"]["instructions"]["vpmaddubsw"] == 16
            and kernels["pair_64"]["rsp_operands"] == 0
            and kernels["pair_256"]["rsp_operands"] == 36
            and kernels["prepare"]["instructions"]["vcvtps2dq"] == 16, "unexpected assembly")
    require(f"image {IMAGE}" in log("verify") and "restore/readback sites 26" in log("verify"),
            "missing CPU-state verification")
    b = log("bochs")
    cmd = "Q4 TEST kp-tvfast 4 q8k"
    require([r for r in b if r.startswith("CPU ")] ==
            [f"CPU {cpu} EFI {IMAGE}" for cpu in ("tigerlake", "corei7_skylake_x")]
            and b.count("PASS") == 2
            and sum(s.startswith(f"{cmd} -> {cmd} 52 ")
                    and "entered=[299,0,0,0] restored=[299,0,0,0]" in s for s in b) == 1
            and b.count(f"{cmd} -> ERROR Q4 config") == 1, "missing CPU tests")
    sw = log("switch")
    require(log("boot")[-1] == f"Q4_VM_OK {IMAGE}" and sw[0].startswith(f"Origin {predecessor.K} ")
            and sw[-1] == f"Q4_SWITCH_VM_OK {IMAGE}", "signed VM")
    require(sw[-2] == "BYE" and sw.count("BYE") == 2, "VM teardown")
    switch(sw[:sw.index("DETACHED")+1])


def switch(rows):
    require(rows.count(f"Q4 candidate {IMAGE}") == rows.count("BYE") == 1
            and rows.index("Q4 BLOCK4 1") < rows.index("> Q4 EXPERT") < rows.index("BYE")
            < rows.index("EFI VERIFIED 1") < rows.index("Q4 EXPERT 1")
            < rows.index("> Q4 EXPERT LAST") < rows.index("DETACHED"), "signed handoff")
    require(rows[rows.index("> Q4 EXPERT")+1] == "ERROR Q4 command"
            and rows[rows.index("> Q4 EXPERT LAST")+1] == "ERROR Q4 no stats", "wrong image")


def physical(root):
    rows = (root / "board.log").read_text().splitlines()
    switch(rows)
    require("Q4 STATUS 1 1 491 491 32897838496 32897838496 1 0" in rows
            and "Q4 STATUS 1 1 0 491 0 32897838496 1 0" in rows
            and rows[-1].startswith("Q4_SWITCH_OK ") and rows[-2] == "DETACHED",
            "hardware handoff")
    require(receipt([root / "transfer.log"]) == json.loads((root / "receipt.json").read_text()),
            "transfer mismatch")


def tables(root):
    firmware(root)
    physical(root)
    configs = experts.configurations()
    micro = empty_probe.evaluate(root / "micro", tuple(m for m, _ in configs))
    result = experts.run(root, "confirm")
    print("# 専門家の Q8_K 入力と 2 位置処理")
    print()
    print("## 合成入力の全値比較")
    print()
    print("各 1 回。手法の選択には使わない。gate と最終出力の全値を独立のスカラー計算と比較。"
          "最初の Q8_K と部分行の検査は別に集計。")
    print()
    print("|位置|方式|照合値|作業指示|各スレッドの担当数|状態の保存と復元|参考 ms|")
    print("|---:|---|---:|---:|---:|---|---:|")
    for r in micro["rows"]:
        guards = " / ".join(map(str, r["entered"]))
        print(f'|{r["positions"]}|{LABEL[r["mode"]]}|{r["count"]}|{r["jobs"]}|'
              f'{r["work"][0]}|{guards}|{1000*r["ticks"][4]/micro["hz"]:.4f}|')
    print()
    print("## 実モデル")
    print()
    print(f"入力方式は `{configs[0][1]}`。各 6 周、中央値 [最小, 最大]。"
          "継続は最初の予測後から終了まで、表示用の ID のみ数える。"
          "専門家と Q8_0 は計算した入力と後続を合わせた 1 位置当たり。"
          "CPU 内の時間に対応し、詳細照合と固定部の作成は計時から除外。")
    for stage in ("develop", "confirm"):
        print()
        print("### " + {"develop": "開発", "confirm": "独立確認"}[stage])
        print()
        print("|入力|方式|初回 s|継続 tok/s|後続予測/秒|合計 s|専門家 ms|Q8_0 ms|ジョブ数|同じ ID の組|同時演算した組|")
        print("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
        for key, modes in result[stage]["stats"].items():
            for m, p in configs:
                if tag((m,p)) not in modes:
                    continue
                row = modes[tag((m,p))]
                fixed = ("jobs", "matching_pairs", "shared_pairs")
                require(all(row[k]["min"] == row[k]["max"] for k in fixed), "nonfixed work")
                cells = [key, LABEL[m], *(cell(row[k]) for k in ("first_s", "tps",
                         "predictions_per_s", "total_s", "expert_ms", "all_q8_ms")),
                         *(str(int(row[k]["median"])) for k in fixed)]
                print("|" + "|".join(cells) + "|")
    print()
    print("## 各方式の差")
    print()
    print("正は改善。短縮率は時間の中央値どうしの比から計算。"
          "継続は表示速度の比。括弧内は同じ周で改善した回数。")
    print()
    print("|比較|初回 %|専門家 %|継続 %|基準|")
    print("|---|---:|---:|---:|---|")
    dev, held = result["develop"], result["confirm"]
    for checks in (dev["comparison"], dev["effects"], held["comparison"]):
        for name, check in checks.items():
            desc = name if " -> " in name else (
                f'A → {name.split("/")[0]}' if "/" in name else name + " A → " + LABEL[dev["candidate"][0]])
            v = check["values"]
            cells = [f'{v[k]["gain_pct"]:+.3f} ({v[k]["wins"]}/6)'
                     for k in ("first_s", "expert_ms", "tps")]
            state = "合格" if check["passed"] else "反証" if check["slower"] else "保留"
            print("|" + "|".join([desc, *cells, state]) + "|")
    print()
    print(f'開発候補は `{tag(dev["candidate"])}`。最終選択は `{tag(held["selected"])}`。')
    print()
    print("## 境界と最長文脈")
    print()
    print("|入力|初回 s（詳細検査）|ジョブ数|まとめた回数|延べ位置数|同じ ID の組数|")
    print("|---|---:|---:|---:|---:|---:|")
    for r in result["edge"]["boundaries"]:
        print(f'|{r["case"]}|{r["first_s"]:.4f}|{r["jobs"]}|' + "|".join(map(str,r["expert"])) + "|")
    print()
    n, p, a, f = (sum(stage["meta"][k] for stage in result.values())
                  for k in ("requests", "predictions", "detailed", "full_predictions"))
    print(f"固定部の作成を含め全 {n} 要求、{p:,} 予測。詳細 {a} 要求で {f:,} 予測、"
          f"{f*248320:,} 個の FP32 得点をダイジェストで比較した。")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--firmware-only", action="store_true")
    args = p.parse_args()
    if args.firmware_only:
        firmware(HERE / "results")
        print("Q4_EXPERT_VM_OK", IMAGE)
    else:
        tables(HERE / "results")
