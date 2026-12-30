"""End-to-end evaluation after selection. No condition here changes a default."""
import argparse
import math
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
MIX = HERE.parent / "2026-12-30-nuc-qwen4-hc-batch"
sys.path[:0] = [str(HERE), str(MIX)]
import mixers
import long_output
from q8study import BASE, Trial, execute, require, verify_summary
from score import compare, describe, group, tag
from reproduce import cell

HELD = {
    "dedup": ("Return Python code only. Implement a function unique_in_order(values) that accepts an iterable of hashable values and returns a list with duplicates removed. Preserve the first occurrence of each value. Use a set and an explicit loop, and do not modify the input. Include three short assert statements testing an empty input, repeated strings, and negative integers. Do not import anything.",
              "b67182c7dac2bfd7918474e21fb6baa401f443a8fd57b220f2bd2be67b50bf1b"),
    "platform": ("次のバスの時刻表から、条件を満たす便を選んでください。駅から会場まではどの便も25分かかります。駅を出る時刻は順に8時15分、8時40分、9時05分、9時30分、10時00分です。会場での打ち合わせは午前10時からで、開始の15分前までには到着したいです。この条件を満たす一番遅い便の出発時刻と到着時刻を、日本語の一文で答えてください。",
              "9f92b4b9e1256a2d533201702a4f5309a09fe991a0013413ca65089e656f8525"),
}
LONG = "long2032"
STAGES = (*HELD, LONG)
SIZES = {"dedup": 97, "platform": 134, LONG: 2032}


def selected():
    result = mixers.run(MIX / "results", "confirm")
    return tuple(result["confirm"]["selected"])


def schedule(case, chosen):
    require(case in STAGES and chosen[0] in mixers.experts.MODES
            and chosen[1] in mixers.METHODS, "unknown combined setting")
    a = (BASE, chosen) if case != "platform" else (chosen, BASE)
    ready = None
    for turn, order in enumerate((a, a, a[::-1], a[::-1], a)):
        for config in order:
            if ready != config:
                yield Trial("prime", config, 0, "cold")
                ready = config
            yield Trial(case, config, turn, "hit")


def observe(q, row, replay):
    if (row["mode"], row["method"]) != BASE:
        mixers.observe(q, row, replay)
        return
    long_output.observe(q, row, replay)
    for metric, n in (("EXPERT", 3), ("MIXER", 4)):
        command = "Q4 " + metric + " LAST"
        q.ask(command, command + " 0"*n)
        if replay:
            require(row[metric.lower()] == [0]*n, "unexpected baseline counters")
        else:
            row[metric.lower()] = [0]*n


def differences(value):
    numbers = list(value)
    require(len(numbers) == 4 and all(map(math.isfinite, numbers)), "invalid paired differences")
    return dict(n=len(numbers), min=min(numbers), median=median(numbers), max=max(numbers))


def assess(a, b):
    require(len(a) == len(b) == 4, "expected four completed pairs")
    values = compare(a, b, "total_s", 1)["values"]
    total = values["total_s"]
    saved = {k: differences(x[k]-y[k] for x, y in zip(a, b, strict=True))
             for k in ("first_s", "after_first_s", "total_s")}
    result = "uncertain"
    losses = sum(x["total_s"] < y["total_s"] for x, y in zip(a, b, strict=True))
    if values["tps"] is not None:
        if (total["gain_pct"] >= 1 and total["wins"] >= 3
                and min(values[k]["gain_pct"] for k in ("first_s", "tps")) >= -1):
            result = "supported"
        elif total["gain_pct"] <= -1 and losses >= 3:
            result = "slower"
    return dict(values=values, saved_s=saved, result=result)


def verdict(results):
    if any(results[key].get("reference") == "failed" for key in HELD):
        return "uncertain"
    answers = {results[key]["comparison"]["result"] for key in HELD}
    return next(iter(answers)) if len(answers) == 1 else "uncertain"


def summarize(rows, meta, case, chosen):
    pack = group(rows)
    require(set(pack) == {case} and set(pack[case]) == {BASE, chosen}, "wrong comparison")
    group_rows = pack[case]
    probes = [r for r in rows if r["case"] == case]
    main = probes[0]
    require(len(probes) == 10 and sum(r["audit"] for r in probes) == 2
            and all(r["skipped"] == 16 for r in probes), "warm comparisons")
    require(len(main["input"]) == SIZES[case] and main["limit"] == (17 if case == LONG else 128),
            "wrong inputs")
    require(case != LONG or len(main["tokens"]) == 17, "did not reach 2048 positions")
    for r in probes:
        if r["audit"]:
            continue
        target = group_rows[r["mode"], r["method"]][r["iteration"] - 1]
        last = r["received_s"][-1]
        target.update(after_first_s=r["total_s"]-r["first_s"], full_tps=r["full_tps"],
                      last_s=last, end_gap_ms=1000*(r["total_s"]-last))
    return dict(case=case, meta=meta, chosen=chosen, inputs=len(main["input"]),
                visible=main["visible"], eog=main["eog"], predictions=len(main["tokens"]),
                stats=describe(pack)[case], comparison=assess(group_rows[BASE], group_rows[chosen]))


def evaluate(root, case, chosen, *, live=False, raw=False, binary=None):
    require(case in STAGES and (not binary if case == LONG else not live or binary),
            "the two new prompts require the original Mac reference")
    prior = (mixers.HELD, mixers.experts.HELD, mixers.experts.blocks.HELD, long_output.HELD,
             long_output.joint.HELD, long_output.serving.HELD)
    used = {digest for table in prior for _, digest in table.values()}
    used.add(long_output.serving.DIGEST)
    require(not used.intersection(d for _, d in HELD.values())
            and len({d for _, d in HELD.values()}) == len(HELD), "reused held question")
    path = root / case
    rows, meta = execute(path, list(schedule(case, chosen)), () if case == LONG else (case,),
                         HELD, False, live, raw, binary, setup=mixers.setup,
                         observe=observe, limit=128)
    data = summarize(rows, meta, case, chosen)
    verify_summary(path, data, live or binary)
    return data


def run(root, stage, *, live=False, raw=False, binary=None):
    chosen = selected()
    results = {}
    for key in STAGES:
        active = key == stage
        results[key] = evaluate(root, key, chosen, live=active and live, raw=raw,
                                binary=binary if active else None)
        if active:
            return results
    raise ValueError("unknown stage")


def tables(results):
    picked = tag(results[STAGES[0]]["chosen"])
    print("# 同一の NUC・同じ重み・同じ起動版での比較")
    print()
    print(f"対照 A は `{tag(BASE)}`、採用 B は `{picked}`。各 4 周の中央値 [最小, 最大]。"
          "入力数は固定部の 16 個を含む。継続は初回後の表示トークン数を終了予測も含む時間で割った値。"
          "全体は Mac で送信から終了通知まで。後続 Q8 は NUC 内で先頭予測を出した後の 1 位置あたり。")
    print()
    if results["platform"].get("reference") == "failed":
        print("**platform は Mac 参照との全得点照合が不一致。** 方式間の NUC の出力は一致した。"
              "この問の時間は NUC 内の参考値のみで、2 問による一次判定は保留。"
              " [差の検査](../2026-12-30-nuc-qwen4-combined.md)を参照。")
        print()
    print("|質問|入力|表示|停止|方式|初回 s|継続 tok/s|後続予測/秒|全体 s|全体の表示/秒|後続 Q8 ms|")
    print("|---|---:|---:|---|---|---:|---:|---:|---:|---:|---:|")
    for name, item in results.items():
        end = "終了" if item["eog"] else "上限"
        for ref, label in ((tag(BASE), "A"), (picked, "B")):
            s = item["stats"][ref]
            fields = [name, str(item["inputs"]), str(item["visible"]), end, label]
            fields += [cell(s[k]) for k in ("first_s", "tps", "predictions_per_s", "total_s",
                                             "full_tps", "tail_q8_ms")]
            print("|" + "|".join(fields) + "|")
    print()
    print("## 時間の短縮と表示速度の変化")
    print()
    print("正は改善。% は中央値の比、括弧内は 4 周中の勝数。秒数の差は同じ周で A から B を引いたもの。"
          "区間の中央値を足しても全体の中央値にならない場合がある。")
    print()
    print("|質問|初回 %|継続 %|全体 %|初回の差 s|初回後の差 s|全体の差 s|判定|")
    print("|---|---:|---:|---:|---:|---:|---:|---|")
    labels = {"supported": "支持", "uncertain": "保留", "slower": "反証"}
    for name, item in results.items():
        check = item["comparison"]
        fields = [name]
        for key in ("first_s", "tps", "total_s"):
            v = check["values"][key]
            fields.append(f'{v["gain_pct"]:+.2f} ({v["wins"]}/4)' if v else "—")
        fields += [cell(check["saved_s"][k]) for k in ("first_s", "after_first_s", "total_s")]
        fields.append("保留（Mac 不一致）" if item.get("reference") == "failed" else labels[check["result"]])
        print("|" + "|".join(fields) + "|")
    print()
    print(f"初見の 2 問の総合判定は{labels[verdict(results)]}。long2032 は既出の上限試験で、判定から除外。")
    print()
    print("## 追加観測")
    print()
    print("Mac から見た最終予測と終了通知。最後の予測は停止 ID も含む。"
          "この差には終了処理や通信が含まれ得る。判定には使わない。")
    print()
    print("|質問|方式|要求から最終予測 s|最終予測から終了通知 ms|")
    print("|---|---|---:|---:|")
    for name, item in results.items():
        for ref, label in ((tag(BASE), "A"), (picked, "B")):
            s = item["stats"][ref]
            print(f'|{name}|{label}|{cell(s["last_s"])}|{cell(s["end_gap_ms"])}|')
    print()
    n, p, a, f = (sum(stage["meta"][k] for stage in results.values())
                  for k in ("requests", "predictions", "detailed", "full_predictions"))
    print(f"固定部分の計算を含む {n} 要求、{p:,} 予測。詳細 {a} 要求で {f:,} 予測、"
          f"{f*248320:,} 件の FP32 得点をダイジェストで比較した。")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("root", type=Path)
    p.add_argument("case", choices=STAGES)
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    p.add_argument("--reference", type=Path)
    p.add_argument("--tables", action="store_true")
    a = p.parse_args()
    require(not a.tables or (a.case == LONG and not a.run and not a.reference),
            "tables require a full offline replay")
    result = run(a.root, a.case, live=a.run, raw=a.raw, binary=a.reference)
    if a.tables:
        tables(result)
    else:
        for key, data in result.items():
            print(key, data["visible"], data["comparison"]["result"], data["comparison"]["values"])
