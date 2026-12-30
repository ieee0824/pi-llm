"""Check the HC EFI, handoff, full arithmetic replay and frozen decisions."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import mixers
from mixers import empty_mixer, require
from reproduce import cell, receipt
from score import tag

IMAGE = "3ed69a0e74697924581e1fa1bf88e505b65ca313035f4d6d9d718133707e5611"
PREVIOUS = "cc18ddc05b28c5b758ee25b7b013fa48fcb8944cf43b157fd14a7a83825c85b0"
LABEL = dict(zip(mixers.METHODS, "PQFM", strict=True))


def firmware(root):
    def log(name):
        return (root / (name + ".log")).read_text().splitlines()
    asm, k, x = [json.loads((root / (name + ".json")).read_text())
                 for name in ("image", "previous-loops", "previous-expert")]
    require(asm["sha256"] == k["sha256"] == x["sha256"] == IMAGE
            and len(k["previous"]) == len(k["kernels"]) == 4
            and x["kernels"]["pair_64"]["instructions"]["vpdpwssd"] == 16,
            "unexpected previous kernels")
    for n in (2, 4):
        q, b = (asm["kernels"][f"{t}_{n}"] for t in ("q8", "bf16"))
        require(q["instructions"]["vpdpbusd"] == n*10
                and q["instructions"]["vfmadd231ps"] == n*4
                and q["weight_bytes_per_step"] == 544 and q["partial_bytes"] == 256*n,
                "wrong Q8 reduction")
        require(all(b["instructions"][op] == n for op in ("vmulps", "vcvtps2pd", "vaddpd"))
                and b["weight_bytes_per_step"] == 16 and b["partial_bytes"] == 64*n
                and q["rsp_operands"] == b["rsp_operands"] == 0, "wrong BF16 reduction")
    require(f"image {IMAGE}" in log("verify") and "restore/readback sites 28" in log("verify"),
            "missing CPU-state verification")
    b = log("bochs")
    cmd = "Q4 TEST tvfast 4 hc-lite"
    require([r for r in b if r.startswith("CPU ")] ==
            [f"CPU {cpu} EFI {IMAGE}" for cpu in ("tigerlake", "corei7_skylake_x")]
            and b.count("PASS") == 2
            and sum(s.startswith(f"{cmd} -> {cmd} 192 ")
                    and "entered=[28,0,0,0] restored=[28,0,0,0]" in s for s in b) == 1
            and b.count(f"{cmd} -> ERROR Q4 config") == 1, "missing CPU tests")
    sw = log("switch")
    require(log("boot")[-1] == f"Q4_VM_OK {IMAGE}" and sw[0].startswith(f"Origin {PREVIOUS} ")
            and sw[-1] == f"Q4_SWITCH_VM_OK {IMAGE}", "signed VM")
    require(sw[-2] == "BYE" and sw.count("BYE") == 2, "VM teardown")
    switch(sw[:sw.index("DETACHED")+1])


def switch(rows):
    require(rows.count(f"Q4 candidate {IMAGE}") == rows.count("BYE") == 1
            and rows.index("Q4 EXPERT 1") < rows.index("> Q4 MIXER") < rows.index("BYE")
            < rows.index("EFI VERIFIED 1") < rows.index("Q4 MIXER 1")
            < rows.index("> Q4 MIXER LAST") < rows.index("DETACHED"), "signed handoff")
    require(rows[rows.index("> Q4 MIXER")+1] == "ERROR Q4 command"
            and rows[rows.index("> Q4 MIXER LAST")+1] == "ERROR Q4 no stats", "wrong image")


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
    configs = mixers.configurations()
    micro = empty_mixer.evaluate(root / "micro")
    result = mixers.run(root, "confirm")
    print("# HC の重みを複数の入力位置で共用する")
    print()
    print("## 合成入力の照合")
    print()
    print("2 位置と 4 位置、2 種類の幅、Q8 と BF16。各 1 回。単体の時間は方式の選択に使わない。")
    print()
    print("|条件|照合値|ジョブ数|4 スレッドの仕事量|各スレッドの状態の保存と復元|")
    print("|---|---:|---:|---|---|")
    for key, label in (("short", "各 8 行"), ("full", "全行")):
        r = micro[key]
        work = " / ".join(map(str, r["work"]))
        guards = " / ".join(map(str, r["entered"]))
        print(f'|{label}|{r["count"]}|{r["jobs"]}|{work}|{guards}|')
    print()
    print("## 実モデル")
    print()
    print(f"計算方式は `{configs[0][0]}`。P は従来、Q は Q8、F は BF16、M は両方の HC を集約。"
          "各 4 周、中央値 [最小, 最大]。継続は先頭予測後から停止までの表示個数/秒。"
          "Q8 と BF16 は入力と後続を合わせた 1 位置当たりで、他の層も含む。"
          "作業数と状態保存回数は要求単位。固定部の作成と詳細検査を計時から除外。")
    for stage in ("develop", "confirm"):
        print()
        print("### " + {"develop": "開発", "confirm": "独立確認"}[stage])
        print()
        print("|入力|方式|初回 s|継続 tok/s|後続予測/秒|合計 s|Q8 ms|BF16 ms|和 ms|ジョブ数|削減|状態保護|")
        print("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
        for key, modes in result[stage]["stats"].items():
            for config in configs:
                if tag(config) not in modes:
                    continue
                row = modes[tag(config)]
                fixed = ("jobs", "hc_saved", "guards")
                require(all(row[k]["min"] == row[k]["max"] for k in fixed), "nonfixed work")
                cells = [key, LABEL[config[1]], *(cell(row[k]) for k in ("first_s", "tps",
                         "predictions_per_s", "total_s", "all_q8_ms", "bf16_ms", "combined_ms")),
                         *(str(int(row[k]["median"])) for k in fixed)]
                print("|" + "|".join(cells) + "|")
    print()
    print("## 各方式の差")
    print()
    print("正は改善。各回で Q8 と BF16 の時間を足してから中央値を取る。"
          "括弧内は同じ周での勝数。条件間の差も同じ判定規則で表示する。")
    print()
    print("|比較|初回 %|Q8 %|BF16 %|和 %|継続 %|判定|")
    print("|---|---:|---:|---:|---:|---:|---|")
    dev, held = result["develop"], result["confirm"]
    for checks in (dev["comparison"], dev["effects"], held["comparison"]):
        for name, check in checks.items():
            if " -> " in name:
                desc = " → ".join(LABEL[m] for m in name.split(" -> "))
            elif "/" in name:
                desc = "P → " + LABEL[name.split("/")[1]]
            else:
                desc = name + " P → " + LABEL[dev["candidate"][1]]
            v = check["values"]
            cells = [f'{v[k]["gain_pct"]:+.3f} ({v[k]["wins"]}/4)'
                     for k in ("first_s", "all_q8_ms", "bf16_ms", "combined_ms", "tps")]
            state = "合格" if check["passed"] else "反証" if check["slower"] else "保留"
            print("|" + "|".join([desc, *cells, state]) + "|")
    print()
    print(f'開発候補は `{tag(dev["candidate"])}`。最終選択は `{tag(held["selected"])}`。')
    print()
    print("## 境界と最長文脈")
    print()
    print("|入力|初回 s（詳細検査）|ジョブ数|Q8 回|Q8 延べ位置|BF16 回|BF16 延べ位置|")
    print("|---|---:|---:|---:|---:|---:|---:|")
    for r in result["edge"]["boundaries"]:
        print(f'|{r["case"]}|{r["first_s"]:.4f}|{r["jobs"]}|' + "|".join(map(str, r["mixer"])) + "|")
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
        print("Q4_MIXER_VM_OK", IMAGE)
    else:
        tables(HERE / "results")
