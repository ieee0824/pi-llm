"""Regenerate tables from full transcripts, with optional local raw checks."""
import argparse
import json
import math
from statistics import median
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0,str(HERE))
import decode_study as d
from report import receipt


def show(s, places=3):
    if not s:
        return "—"
    return (f'{s["median"]:.{places}f} '
            f'[{s["min"]:.{places}f}, {s["max"]:.{places}f}]')


def quarters(row):
    """Split post-first prediction intervals, retaining the final stop time."""
    times = row["received_s"]
    n = len(times) - 1
    d.require(n >= 4 and n+1 == len(row["tokens"]), "insufficient intervals")
    points = [i*n//4 for i in range(5)]
    elapsed = []
    visible = []
    for a,b in zip(points, points[1:]):
        elapsed.append(times[b] - times[a])
        visible.append(b-a-int(row["eog"] and b==n))
    d.require(all(math.isfinite(x) and x>0 for x in elapsed) and
              sum(visible) == row["visible"]-1 and
              math.isclose(sum(elapsed), row["decode_s"], abs_tol=1e-9),
              "post-first intervals")
    return [count/dt for count, dt in zip(visible, elapsed, strict=True)]


def intervals(rows, modes, tokens):
    if tokens < 5:
        return
    cuts = [(tokens-1)*i//4 for i in range(5)]
    print("\n後続の予測順で4分割した表示 tok/s の中央値。"
          "終了IDの所要時間は最終区間だけに含める。選抜には使わない。")
    labels = [f"{a+1}–{b}" if b>a+1 else str(b) for a,b in zip(cuts,cuts[1:])]
    print("\n|方式|"+"|".join(labels)+"|")
    print("|---|"+"---:|"*4)
    for name in modes:
        split = [quarters(r) for r in rows if r["case"]!="prime"
                 and not r["audit"] and r["mode"]==name]
        d.require(len(split)==4,"timing rounds")
        print("|"+name+"|"+"|".join(f"{median(v):.3f}" for v in zip(*split, strict=True))+"|")


def latency_budget(row):
    """Paired clocks, in ms per prediction. Positive overrun means too slow."""
    steps = len(row["tokens"]) - 1
    visible = row["visible"] - 1
    d.require(steps > 0 and visible == steps - int(row["eog"]), "decode lengths")
    model = d.metrics(row)["tail_model_ms"]
    receive = 1000 * row["decode_s"] / steps
    budget = 100 * visible / steps
    return receive, receive - model, budget, receive - budget


def budgets(rows, modes, tokens):
    if tokens < 2:
        return
    print("\n追加集計。後続予測1個あたりの実時間と10表示 tok/s に必要な時間。"
          "終了IDも1予測。差は各試行で計算してから中央値を取る。"
          "モデル計時外の差には送信、状態確認、時計の差などが含まれ、通信時間単独を表さない。"
          "超過の負値は余裕を表す。")
    print("\n|方式|受信間隔 ms|モデル計時外の差 ms|目標 ms|超過 ms|10以上の周|")
    print("|---|---:|---:|---:|---:|---:|")
    for name in modes:
        timed = [r for r in rows if r["case"] != "prime" and not r["audit"] and r["mode"] == name]
        d.require(len(timed) == 4, "missing timed trials")
        values = [latency_budget(r) for r in timed]
        fields = [f"{median(group):.3f}" for group in zip(*values, strict=True)]
        passed = sum((r["tps"] or 0) >= 10 for r in timed)
        print("|"+name+"|"+"|".join(fields)+f"|{passed}/4|")


def study(root, stage, data, *, base=d.BASE):
    meta = data["meta"]
    kept = d.q8.read_rows(root/stage)
    counts = [sum(sum(r["stats"][x]) for r in kept) for x in ("entered","restored")]
    d.require(counts[0] == counts[1], "CPU restore count")
    print(f"\n## {stage}\n")
    print(f'{meta["requests"]:,}要求中{meta["detailed"]:,}件を詳細検査。'
          f'{meta["predictions"]:,}予測中{meta["full_predictions"]:,}予測で全語彙を照合。'
          f'全要求でCPU状態の入退場は各{counts[0]:,}回。')
    if "results" not in data:
        print(f'詳細検査で観測した最長区間は{data["peak_us"]:.2f} μs。')
        return
    ref = data.get("reference")
    print(f'\n入力{data["input"]}、出力{data["visible"]}、'
          f'予測{data["tokens"]}、停止は{"終了ID" if data["eog"] else "予測上限"}。')
    if ref == "deferred":
        print("Cache取外し中。NUCの比較と照合まで完了し、Macの同一モデルでの独立照合は保留。")
    elif ref:
        print("外部参照でも全得点が一致。" if ref == "matched" else f"外部参照は{ref}。")
    print("\n|方式|初回 s|継続表示 tok/s|後続予測/秒|全体 s|継続変化率|対照に勝った周|保護最長 μs|")
    print("|---|---:|---:|---:|---:|---:|---:|---:|")
    modes = data["results"]
    for name, r in modes.items():
        v = r["values"]
        fields = [name,*(show(v[k]) for k in ("first_s","tps","predictions_per_s","total_s"))]
        fields += [f'{r["gain_pct"]:+.2f}%' if r["gain_pct"] is not None else "—",
                   "—" if name == base else f'{r["wins"]}/4', f'{r["peak_us"]:.1f}']
        print("|"+"|".join(fields)+"|")
    intervals(kept, modes, data["tokens"])
    budgets(kept, modes, data["tokens"])
    print("\n最初の予測を除いた1位置あたり。単位はms、保護だけは4本の合計回数。")
    print("\n|方式|全体|Q8|内訳の入力変換|BF16|F32|選択専門家|GDN|Attention|残り|保護|")
    print("|---|"+"---:|"*10)
    for name,r in modes.items():
        v = r["values"]
        keys = ["tail_model_ms","post_q8_ms","tail_prep_ms","post_bf16_ms",
                "post_f32_ms","post_grouped_ms","post_gdn_ms","post_attention_ms",
                "post_other_ms","calls_per_step"]
        d.require(v["post_q4_ms"] is None or v["post_q4_ms"]["max"]==0,
                  "unexpected standalone Q4")
        print("|"+name+"|"+"|".join(show(v[k], 1 if k=="calls_per_step" else 3)
                                      for k in keys)+"|")
    summary = "on-device/summary.json" if ref == "deferred" else "summary.json"
    print(f'\n[通信記録](results/{stage}/wire.log)・[要求別の値](results/{stage}/runs.jsonl)・'
          f'[集計](results/{stage}/{summary})')


def report(root, stages, raw):
    transfer = receipt([root/"transfer.log"])
    d.require(transfer == json.loads((root/"receipt.json").read_text()), "transfer coverage")
    micro = d.micro_decode.analyze(root/"micro")
    d.require(micro==json.loads((root/"micro/summary.json").read_text()),"micro coverage")
    results = {k:d.run(root,k,raw=raw) for k in stages}
    choice = results["develop"]["chosen"]
    print("# Qwen4 の単位置高速化を同じEFI n で比較\n")
    print("NUC11PAHi3、CPU 4本、Q4_K_M、貪欲生成、単系列。"
          "継続表示は先頭後に表示した個数を最初の予測から最後の予測を受信するまでの秒数で割る。"
          "終了IDは時間に含め、表示には加えない。通常4周の中央値 [最小, 最大]。"
          "固定16位置を除く入力処理は初回に含む。詳しい検査と固定部作成は計時から除外。"
          "保護最長は検査時の全要求における入退場を含む観測値。割り込み再開後の待ちも含み得る。")
    print(f'\n転送{transfer["bytes"]:,}バイト、{transfer["verified_chunks"]}断片照合。'
          f'人工値の照合は{micro["values"]:,}個。探索での選択は {choice}。')
    if all(k in results for k in d.CASES):
        ok = all(results[k]["results"][choice]["reached"] for k in d.CASES)
        print("\n確認2問での10表示トークン/秒の判定は" + ("達成。" if ok else "未達。"))
    for k,result in results.items():
        study(root,k,result)


if __name__=="__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root",type=Path,nargs="?",default=HERE/"results")
    p.add_argument("--stages",nargs="+",choices=d.STAGES,default=d.STAGES)
    p.add_argument("--raw",action="store_true")
    args=p.parse_args()
    d.require(args.stages[0]=="develop" and len(set(args.stages))==len(args.stages),"stage order")
    report(args.root,args.stages,args.raw)
