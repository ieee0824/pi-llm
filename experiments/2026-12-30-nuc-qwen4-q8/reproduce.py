"""Offline audit of the two recorded guests. Print the tables after exact replay."""
import argparse
from collections import Counter
import contextlib
import io
import json
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
JOINT = HERE.parent / "2026-12-30-nuc-qwen4-joint"
sys.path[:0] = [str(HERE), str(JOINT)]
import joint
import micro
import probe
import q8study as single
from analyze import Replay, receipt
from layout import require
from score import tag

G = "2bb70576cfa2d01498cd4ad3a0011f310575bd8fbee0fa49a6610e6287a608d9"
H = "6d0bc6854a55b3a99c4fb8883db0ed06dd7a8885ae4ec77223c88dd3ca719737"
J = "1b9501cd2436c1a2982b1e4c47083c837b51cf67ea8a4d1a5f1c4da2349361c6"


def image(root, old, sha):
    def log(name):
        return (root / (name + ".log")).read_text().splitlines()

    asm = json.loads((root / "image.json").read_text())
    require(asm["sha256"] == sha and len(asm["loops"]) == 4, "image")
    require(f"image {sha}" in log("verify"), "UEFI check")
    bochs = log("bochs")
    require([r for r in bochs if r.startswith("CPU ")] ==
            [f"CPU {name} EFI {sha}" for name in ("tigerlake", "corei7_skylake_x")]
            and bochs.count("PASS") == 2, "CPU checks")
    calls = [(m, "q8", 1632) for m in single.KERNELS]
    if sha == J:
        calls += [(p+m, "joint", 800) for m in single.KERNELS for p in ("", "r-", "j-")]
    for name, kind, n in calls:
        cmd = f"Q4 TEST {name} 4 {kind}"
        require(sum(r.startswith(f"{cmd} -> {cmd} {n} ") for r in bochs) == 1
                and bochs.count(f"{cmd} -> ERROR Q4 config") == 1, cmd)
    require(log("boot")[-1] == f"Q4_VM_OK {sha}", "signed boot")
    vm = log("switch")
    require(vm[0].startswith(f"Origin {old} ") and vm[-1] == f"Q4_SWITCH_VM_OK {sha}",
            "origin and destination")
    for rows in (vm, log("board")):
        require(f"Q4 candidate {sha}" in rows and "EFI VERIFIED 1" in rows and
                rows.index("BYE") < rows.index("EFI VERIFIED 1"), "signed switch")
    board = log("board")
    require("Q4 STATUS 1 1 491 491 32897838496 32897838496 1 0" in board,
            "incomplete predecessor")
    if sha == J:
        # Preserve the failed attempts: VERIFIED came before StartImage.
        require(board[-6:] == ["> QUIT", "BYE", "EFI offer 1", "EFI VERIFIED 1",
                               "EFI offer 2", "EFI VERIFIED 2"], "first handoff")
        require(log("recovery") == [f"Q4 recovery {J}", "EFI recovery offer",
                                    "EFI recovery VERIFIED"], "unsuccessful retry")
        recovered = log("control-recovery")
        require(recovered[:3] == [f"Q4 recovery {H}", "EFI recovery offer",
                                  "EFI recovery VERIFIED"]
                and recovered[-2] == "DETACHED" and recovered[-1].startswith("Q4_RECOVERY_OK ")
                and "Q4 STATUS 1 1 0 491 0 32897838496 1 0" in recovered, "empty H control")
        board = log("empty-control")
        require(board[0] == f"Q4 candidate {J}" and "Q4 JOINT 1" in board and
                board.index("Q4 PREFIX 0 0 0 0") < board.index("BYE") <
                board.index("EFI VERIFIED 1") < board.index("Q4 JOINT 1")
                and any(r.startswith("Q4 MEMORY 0 0 0 ") for r in board[:board.index("BYE")]),
                "handoff from control")
    require("Q4 STATUS 1 1 0 491 0 32897838496 1 0" in board
            and board[-2] == "DETACHED"
            and re.fullmatch(r"Q4_SWITCH_OK elapsed_after_bye_s=\d+\.\d+", board[-1]),
            "device switch")
    require(receipt([root / "transfer.log"]) == json.loads((root / "receipt.json").read_text()),
            "transfer mismatch")


def replay_h(root):
    image(root, G, H)
    q = Replay(root / "micro/wire.log")
    measured = micro.summarize(micro.collect(q))
    q.end()
    require(measured == json.loads((root / "micro/summary.json").read_text()), "micro stats")
    results = {}
    for name in single.STAGES:
        results[name] = single.stage_run(name, results, root)
        if name == "confirm" and not results[name]["recheck"]:
            break
    return results, tuple(results[name]["selected"])


def replay_j(root, control):
    image(root, H, J)
    q = Replay(root / "probe.log")
    require(probe.collect(q) == 14400, "synthetic projections")
    q.end()
    with contextlib.redirect_stdout(io.StringIO()):
        dev = joint.study(root, "develop", joint.arms(control))
        final = joint.study(root, "confirm", [control, tuple(dev["candidate"])],
                            prior_passed=dev["qualified"])
        scalar = joint.study(root, "scalar", joint.arms(("pfast", "proj4")))
    return {"develop": dev, "confirm": final, "scalar": scalar}, tuple(final["selected"])


def cell(value):
    if not value:
        return "—"
    return "{median:.3f} [{min:.3f}, {max:.3f}]".format(**value)


def weight_table(root, results):
    # Count each logical weight once per use. A fused two-position dot
    # issues one vector read per pair. The second pair re-reads the tile.
    from bottleneck import Q8
    qkv = 10 * 2048 * (8192 + 512 + 512) * 34 // 32
    share = {"off": 0, "pair4": Q8["gdn_qkvz"], "qkv4": Q8["gdn_qkvz"] + qkv,
             "proj4": Q8["gdn_qkvz"] + Q8["attention"] + Q8["gdn_out"]}
    print("\nQ8 重みの論理量。初回の評価対象と、2 位置の対処理を反映した読出し量を区別する。")
    print("速度は読出し量を Q8 時間の中央値で割った値。DRAM の計測値ではない。\n")
    print("|問題|方式|初回の実計算位置|対の数|初回対象 GB|初回読出し GB|初回 GB/s|後続 GB/s|")
    print("|---|---|---:|---:|---:|---:|---:|---:|")
    for name in ("input", "confirm", "recheck"):
        if name not in results:
            continue
        seen = set()
        for row in single.read_rows(root / name):
            key = row["case"], tag((row["mode"], row["method"]))
            if row["audit"] or key in seen:
                continue
            seen.add(key)
            metrics = results[name]["stats"][key[0]][key[1]]
            n = len(row["input"]) - row["skipped"]
            pairs = 2*row["fours"] + row["twos"]
            require(0 <= 2*pairs < n, "last prediction must be separate")
            total = sum(Q8.values())
            baseline = (total - Q8["lm_head"])*n + Q8["lm_head"]
            loaded = baseline - share[row["method"]]*pairs
            first = loaded / (1e6 * n * metrics["first_q8_ms"]["median"])
            tail = metrics["tail_q8_ms"]
            after = f'{total / (1e6 * tail["median"]):.3f}' if tail else "—"
            print(f"|{key[0]}|{key[1]}|{n}|{pairs}|{baseline/1e9:.3f}|{loaded/1e9:.3f}|"
                  f"{first:.3f}|{after}|")


def table(title, root, results, selected):
    print(f"## {title}\n")
    print(f"判定後の方式は `{tag(selected)}`。各数値は中央値 [最小, 最大]。")
    print("予熱・詳細照合・固定文を記録する試行は速度の集計に含めない。")
    print("継続は先頭の次から終了予測までに受け取った表示トークン数をその秒数で割る。")
    print("Q8 は入力変換を含み、各区間で実際に計算した位置数で割る。")
    print("時間欄の詳細値と同じ周での勝数は各段階の summary.json に記録した。\n")
    print("|段階|問題|方式|回数|初回 s|継続 tok/s|全体 Q8 ms/位置|後続 Q8 ms/位置|入力変換 ms/位置|")
    print("|---|---|---|---:|---:|---:|---:|---:|---:|")
    for name, result in results.items():
        for case, modes in result["stats"].items():
            for key, fields in modes.items():
                row = [name, case, key, str(fields["first_s"]["n"])]
                row.extend(cell(fields[k]) for k in
                           ("first_s", "tps", "all_q8_ms", "tail_q8_ms", "all_prep_ms"))
                print("|" + "|".join(row) + "|")
    if title == "h":
        weight_table(root, results)
    if title == "j":
        print("\n同じ周の差を先に取り、中央値 [最小, 最大] と短縮または向上した周数を示す。")
        print("正の値が改善。scalar は入力変換を従来版に戻した探索で、選択には含めない。\n")
        print("|比較|後続の入力変換 ms|変換を除く後続 Q8 ms|後続 Q8 ms|継続 tok/s|")
        print("|---|---:|---:|---:|---:|")
        for name in ("develop", "scalar"):
            for pair, metrics in results[name]["contrasts"].items():
                cells = [pair]
                for key in ("tail_prep_ms", "tail_q8_ex_prep_ms", "tail_q8_ms", "tps"):
                    cells.append("{median:+.4f} [{low:+.4f}, {high:+.4f}] ({wins}/6)".format(
                        **metrics[key]))
                print("|" + "|".join(cells) + "|")
        print("\n同じ入力と停止位置の 1 要求あたりの回数。ジョブは Q8 以外も含む。\n")
        print("|段階|問題|方式|入力変換|共用した組|省いた変換|ジョブ|省いたジョブ|CPU 状態保護|")
        print("|---|---|---|---:|---:|---:|---:|---:|---:|")
        for name in results:
            seen = {}
            for row in single.read_rows(root / name):
                if row["audit"]:
                    continue
                key = row["case"], row["mode"] + "/" + row["method"]
                counts = [*row["joint"], row["stats"]["jobs"], row["avoided_jobs"], row["calls"]]
                require(seen.setdefault(key, counts) == counts, "work changed between repetitions")
            for key, counts in seen.items():
                print("|" + "|".join(map(str, [name, *key, *counts])) + "|")
    print("\n詳細照合の位置数には復元した共通部分を含む。計時した試行も初回の全語彙を照合した。\n")
    print("|段階|要求|予測|詳細要求|詳細の位置|詳細の予測|全語彙の照合要素数（詳細のみ）|")
    print("|---|---:|---:|---:|---:|---:|---:|")
    totals = Counter()
    for name, result in results.items():
        meta = result["meta"]
        line = {k: meta[k] for k in ("requests", "predictions", "detailed",
                                      "full_positions", "full_predictions")}
        line["scores"] = line["full_predictions"] * single.VOCAB
        totals.update(line)
        print("|" + "|".join(map(str, [name, *line.values()])) + "|")
    print("|計|" + "|".join(map(str, totals.values())) + "|")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("guest", choices=["h", "j"])
    args = parser.parse_args()
    folder = HERE / "results"
    stages, picked = replay_h(folder)
    if args.guest == "j":
        folder = JOINT / "results"
        stages, picked = replay_j(folder, picked)
    table(args.guest, folder, stages, picked)
