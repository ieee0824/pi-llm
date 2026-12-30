"""Replay the archived m/dedup answers and estimate per-projection costs offline."""
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
ARCHIVE = HERE.parent / "2026-12-30-nuc-qwen4-combined"
sys.path.insert(0, str(ARCHIVE))
from combined import evaluate
from q8study import read_rows, require
from score import phase_cost

MODE = ("kp-tvfast", "mix4")
CASE = "dedup"
TARGET = 10


def counters(row):
    stats = row["stats"]
    require(stats["entered"] == stats["restored"] and sum(stats["entered"]) == row["calls"],
            "inconsistent guard counts")
    q4, q8, bf16, _, experts, _, _ = stats["ticks"]
    total = stats["total"]
    require(q4 == 0 and sum(stats["ticks"]) <= total, "expected grouped expert accounting")
    rest = total - q8 - bf16 - experts
    return dict(model=total, q8=q8, non_q8=total - q8, bf16=bf16, experts=experts,
                rest=rest, prep=row["phase"][5], guards=row["calls"], jobs=stats["jobs"])


def estimate(d, p):
    # Match grouped input counts. Each question also includes at least one
    # single-position output projection, including the *last* input position.
    for r in (d, p):
        require(r["width"] == 4 and r["hz"] == d["hz"] and not r["twos"]
                and len(r["input"]) - r["skipped"] == 4 * r["fours"] + 1, "layout")
    require((d["fours"], p["fours"], len(d["tokens"]), len(p["tokens"])) == (20, 4, 123, 1)
            and d["skipped"] == 16 and p["skipped"] == 0 and p["audit"] and not d["audit"]
            and d["eog"] and d["visible"] == 122, "wrong cohort")
    scale, rem = divmod(d["fours"], p["fours"])
    count = len(d["tokens"]) - scale * len(p["tokens"])
    require(not rem and count > 0, "unmatched groups")
    observed = phase_cost(d)
    tail = observed["tail"]
    tick_ms = 1000 / d["hz"]
    a, b = counters(d), counters(p)
    out = {}
    for k, value in a.items():
        unit = 1 if k in ("guards", "jobs") else tick_ms
        out[k] = (value - scale * b[k]) * unit / count
    for k in ("model", "q8", "prep"):
        out[k + "_direct"] = observed[f"tail_{k}_ms"]
    out["non_q8_direct"] = out["model_direct"] - out["q8_direct"]
    for k in ("model", "q8", "prep", "non_q8"):
        out[k + "_error"] = out[k] - out[k + "_direct"]

    # Nonnegative, disjoint intervals. No assumption about equality of
    # grouped inputs is required for these very loose bounds.
    first = d["phase"][0] - d["phase"][1]
    remainder = a["non_q8"] - first
    for k in ("bf16", "experts", "rest"):
        out[k + "_min"] = max(0, a[k] - first) * tick_ms / tail
        out[k + "_max"] = min(remainder, a[k]) * tick_ms / tail
    out["rest_adjusted"] = out["non_q8_direct"] - out["bf16"] - out["experts"]
    out["guards_max"] = a["guards"] / tail
    require(d["stats"]["ids"] == p["stats"]["ids"] == [0, 2, 3, 1], "lane identities")
    out["lanes"] = tuple((cpu, x, y, (x - scale * y) / count)
                         for cpu, x, y in zip(d["stats"]["ids"], d["stats"]["entered"],
                                              p["stats"]["entered"], strict=True))
    require(abs(sum(lane[3] for lane in out["lanes"]) - out["guards"]) < 1e-8, "guards")
    out["wall"] = 1000 * d["decode_s"] / tail
    displayed = d["visible"] - 1
    out["budget"] = 1000 * displayed / (TARGET * tail)
    out["gap"] = out["wall"] - out["budget"]
    out["tps"] = displayed / d["decode_s"]
    require(abs(out["tps"] - d["tps"]) < 1e-8, "display rate")
    for k in ("experts", "bf16", "q8_direct"):
        out[k + "_cut"] = 100 * out["gap"] / out[k]
    out["half_experts"] = 1000 * displayed / (tail * (out["wall"] - out["experts"] / 2))
    out["prime_pairs"] = p["expert"][2] * scale
    out["dedup_pairs"] = d["expert"][2]
    return out


def replay():
    root = ARCHIVE / "results"
    # The existing verifier replays wire.log and matches the NUC and Mac
    # scores to the archived reference before any timed row is selected.
    evaluate(root, CASE, MODE, live=False, raw=False, binary=None)
    results = []
    prime = None
    for i, r in enumerate(read_rows(root / CASE), 1):
        if (r["mode"], r["method"]) != MODE:
            prime = None
        elif r["case"] == "prime":
            prime = (i, r)
        elif not r["audit"]:
            require(prime is not None and r["case"] == CASE and
                    r["iteration"] == len(results) + 1, "unmatched timed question")
            results.append(dict(estimate(r, prime[1]), p=prime[0], d=i))
    require(len(results) == 4, "missing timed rounds")
    return results


def report(rows):
    def values(key):
        return [r[key] for r in rows]

    def mid(key):
        return median(values(key))

    def span(key):
        x = values(key)
        return f"{median(x):.3f} [{min(x):.3f}, {max(x):.3f}]"

    def fixed(key):
        x, = set(values(key))
        return f"{x:,.0f}"

    print(f"""# 旧EFI m で後続1位置にかかる時間

[探索計画](../2026-12-30-nuc-qwen4-decode10.md)に沿った保存ログの事後分析。Qwen4-35B-A3B Q4_K_M、1系列、4本、`kp-tvfast/mix4`。既出のPythonの1問だけを使った。新しい精度・速度の判定には使わない。

**後続のモデル全体は {mid("model_direct"):.2f} ms、Q8は {mid("q8_direct"):.2f} ms。** ここまでは後続の計時値。差分法による推定は選択専門家が {mid("experts"):.2f} ms、BF16が {mid("bf16"):.2f} ms。専門家の区間だけを半減しても、他が不変なら継続表示は約 {mid("half_experts"):.2f} tok/sにとどまる。

## 何を差し引いたか

[元の試行](../2026-12-30-nuc-qwen4-combined/results/dedup/runs.jsonl)と[通信記録](../2026-12-30-nuc-qwen4-combined/results/dedup/wire.log)を[元の検証器](../2026-12-30-nuc-qwen4-combined/combined.py)で照合。D は `dedup` の通常4周。P はその要求で使った固定文を作成した `prime`。先頭16位置の復元はDだけ。D は97入力から16位置を引き、残る81位置のうち80位置を4個ずつ20組で処理した。P は17入力のうち16位置が4組。どちらも最後の入力で初回の出力射影を行う。D の出力射影は123回、P は1回。

区間ごとの累計を C とし、未投影の4位置組の平均費用と単位置の投影時の平均費用が両要求で同じと仮定する。4位置組を相殺する推定式は `(C(D) − 5 × C(P)) / (123 − 5)`。分母118は差分に残る投影回数。実際の後続は122予測で、[PHASE](../2026-12-30-nuc-qwen4-q8/score.py) は同じDの終了時と初回予測時の累計の差を122で割る。個別の位置を切り出した時間ではなく、1位置あたりの平均である。

## 後続専用の時計との比較

単位はms/位置。各列は4周の中央値 [最小, 最大]。誤差は各周の推定から直接値を引いた。Q8入力変換はQ8に含まれる。

|区間|差分推定|PHASE直接値|誤差|
|---|---:|---:|---:|""")
    for key, name in (("model", "全体"), ("q8", "Q8"), ("prep", "うち入力変換"), ("non_q8", "全体−Q8")):
        print(f"|{name}|{span(key)}|{span(key+'_direct')}|{span(key+'_error')}|")
    print("""
### 直接の時計がない内訳

|区間|差分推定 ms/位置|累計だけで許される範囲 ms/位置|
|---|---:|---:|""")
    for key, name in (("experts", "選択専門家"), ("bf16", "BF16"), ("rest", "その他")):
        print(f"|{name}|{span(key)}|{min(values(key+'_min')):.3f}–{max(values(key+'_max')):.3f}|")
    print(f"""
右列は初回までと後続のQ8以外の時間を F、R、対象の全問累計を X とし、重なりのない非負の区間から各周で得る `max(0, X−F)/122` 以上 `min(X, R)/122` 以下の外側の幅。信頼区間でも推定の誤差幅でもない。各区間の上限を同時には取れない。

[選択専門家](../../nuc/src/qwen4/store/routed.rs)はQ4_Kの積和、入力変換、活性化、分担・合流を含む。積和だけの時間は分離できない。その他はF32、GDN再帰、注意、個別計時されないモデル内の処理。全体とQ8を直接値に置き換え、BF16と専門家だけを差分推定のまま引いた残りは {span("rest_adjusted")} ms。これは全体−Q8の推定誤差を全てその他に寄せた例で、補正後の真値とは限らない。

P は詳細照合ありの固定文作成、D は通常計時で、内容・履歴長・選択経路も異なる。入力部分の[同じ専門家を使う対](../2026-12-30-nuc-qwen4-expert-pair.md)はDで {fixed("dedup_pairs")} 組、Pの5倍は {fixed("prime_pairs")} 組。共有で速くなるほど、引く側のPの専門家処理が軽くなり推定が上振れし得る。逆にPの照合費は推定を押し下げ得る。PHASEで全体やQ8が近くても、別の区間同士の誤差は相殺し得る。

### 状態保護と試行ごとの内訳

各CPUで保護への入場数と復元数が一致。差分推定では4本合計で約 {fixed("guards")} 回/位置、ジョブは約 {fixed("jobs")} 回/位置。D全体を後続だけに割り当てた保護回数の上限は {mid("guards_max"):,.2f} 回/位置。CPU間の並行実行があり、保護だけの時間や回数半減による短縮幅はこのログから分からない。

|論理CPU|D全体の保護回数|P全体の保護回数|差分推定 回/位置|
|---|---:|---:|---:|""")
    lanes, = set(values("lanes"))
    for cpu, d, p, avg in lanes:
        print(f"|{cpu}|{d:,}|{p:,}|{avg:,.2f}|")
    print("""
行番号は元のJSONLの1始まり。第2周は第1周で作成した固定文を引き続き使ったため、P は独立した4標本ではない。直接値と推定値の差があるので、以下の内訳の和は全体の直接値と一致しない。

|周|D行|P行|全体直接 ms|Q8直接 ms|専門家推定 ms|BF16推定 ms|その他推定 ms|表示 tok/s|
|---|---:|---:|---:|---:|---:|---:|---:|---:|""")
    for i, r in enumerate(rows, 1):
        print(f"|{i}|{r['d']}|{r['p']}|{r['model_direct']:.3f}|{r['q8_direct']:.3f}|"
              f"{r['experts']:.3f}|{r['bf16']:.3f}|{r['rest']:.3f}|{r['tps']:.3f}|")
    print(f"""
## 10表示トークン/秒まで

継続表示は {span("tps")} tok/s。最初の予測の後に121個を表示し、停止IDを含む122区間に要した時間で割った。各周のMac受信間隔の平均を取り、4周の中央値は {mid("wall"):.3f} ms。同じ出力で10 tok/sに届く時間は1区間平均 {mid("budget"):.3f} ms以下。必要な短縮は {span("gap")} ms。最後の予測後の終了応答待ちは除いた。

仮に1区間だけの短縮がそのまま受信間隔に反映されるなら、Q8だけでは {mid("q8_direct_cut"):.1f}%、専門家全体だけでは {mid("experts_cut"):.1f}%、BF16だけでは {mid("bf16_cut"):.1f}% の短縮が必要。保護回数の削減は各区間の短縮にも含まれ得るので、別の利得として足さない。後続の全区間と保護回数を直接記録して差分推定と突き合わせることが次の確認になる。

## 再集計

リポジトリのルートから[集計コード](prior.py)を実行する。保存済みの記録だけを読み、実機やモデルは使わない。

```sh
python3 -I -B experiments/2026-12-30-nuc-qwen4-decode10/prior.py
```""")


if __name__ == "__main__":
    report(replay())
