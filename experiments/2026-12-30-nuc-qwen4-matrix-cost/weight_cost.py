"""Account for the matrix operands of the two final m runs, without hardware.

A pass charges the packed weight once per independent inner-product group.
It is not a count of instructions, cache misses, or memory-controller traffic.
"""
from collections import Counter
from dataclasses import dataclass
import json
from pathlib import Path
import re
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
Q4 = HERE.parents[1] / "nuc/src/qwen4"
FINAL = HERE.parent / "2026-12-30-nuc-qwen4-combined"
MOE = HERE.parent / "2026-12-29-nuc-qwen-moe"
sys.path[:0] = [str(FINAL), str(MOE)]
import combined
import platform_evidence
from layout import expected, require, REVISION, TYPES

A = ("pfast", "pair4")
B = ("kp-tvfast", "mix4")
BLOCK = {name: (width, size) for name, width, size in TYPES.values()}
RULES = {
    "linear": {"attn_qkv_gate"},
    "four": {"attn_k", "attn_q", "attn_v", "ffn_gate_shexp", "ffn_up_shexp"},
    "two": {"ssm_out", "attn_output", "ffn_down_shexp"},
    "hc": {"hc_attn_down_inject", "hc_attn_up", "hc_ffn_down_inject", "hc_ffn_up"},
    "single": {"ple_key", "ple_value", "ssm_beta_alpha"},
    "head": {"output", "output_hc_down", "output_hc_up"},
}
LABELS = {"linear": "線形注意の入力", "four": "Q・K・V と共有 gate・up",
          "two": "出力射影と共有 down", "hc": "HC の 8 行単位部分",
          "single": "PLE・βとα・HC 末尾", "head": "語彙と最終 HC", "expert": "選択専門家"}
KINDS = {"Q8": "Q8_0", "Bf16": "BF16", "Q4": "Q4_K"}


def weight_bytes(kind, cols, rows):
    block, size = BLOCK[kind]
    require(cols > 0 and cols % block == 0 and rows >= 0, "whole quantization blocks")
    return cols // block * size * rows


def catalogue():
    # Compare the Rust catalogue (nonzero offsets only) to the independent
    # expected GGUF layout. Only the 415 panel matrices and routed Q4 count.
    rust = (Q4 / "catalogue.rs").read_text()
    raw = (Q4 / "store/panels.rs").read_text().split("const NAMES:", 1)[1].split("];", 1)[0]
    names = set(re.findall(r'"([a-z_0-9]+)\.weight"', raw))
    rules = {name: role for role, items in RULES.items() for name in items}
    require(REVISION in rust and names == set(rules) and len(rules) == 19, "matrix list")
    gguf = expected()
    syntax = (r'"([a-z_0-9]+)\.weight" => \(Kind::(Q8|Bf16|Q4), (\d+), (\d+), '
              r'(\d+), &\[([\d,\s]+)\]\)')
    amounts = Counter()
    panels = Counter()
    experts = set()
    visited = set()
    for name, tag, cols, rows, count, raw_offsets in re.findall(syntax, rust):
        kind = KINDS[tag]
        if name not in rules and kind != "Q4_K":
            continue
        cols, rows, count = map(int, (cols, rows, count))
        offsets = [int(n) for n in raw_offsets.split(",") if n.strip()]
        require(len(offsets) == 41, "40 layers plus global")
        for layer, offset in enumerate(offsets):
            if not offset:
                continue
            key = (f"blk.{layer}." if layer < 40 else "") + name + ".weight"
            dims = (cols, rows) if count == 1 else (cols, rows, count)
            require(key not in visited and gguf.get(key) == (kind, dims), key)
            visited.add(key)
            if kind == "Q4_K":
                require(count == 256 and name in ("ffn_gate_exps", "ffn_up_exps", "ffn_down_exps"),
                        "expert list")
                experts.add(weight_bytes(kind, cols, rows))
                continue
            require(count == 1, "dense matrix count")
            panels[kind] += 1
            full = rows // 8 * 8
            amounts[kind, rules[name]] += weight_bytes(kind, cols, full)
            if full != rows:
                require(rows == 260 and rules[name] == "hc", "unexpected partial tile")
                amounts[kind, "single"] += weight_bytes(kind, cols, rows-full)
    require(len(visited) == 415+120 and panels == {"Q8_0": 303, "BF16": 112}
            and len(experts) == 1, "wrong panel or expert count")
    # All three projections within each selected expert have equal byte size.
    amounts["Q4_K", "expert"] = 3 * experts.pop()
    header = {r[0]: int(r[-1]) for r in map(str.split, (MOE/"header.log").read_text().splitlines())
              if r and r[0] in BLOCK}
    for k, excluded, packed in (("Q8_0", weight_bytes("Q8_0", 2048, 1), 2_233_794_560),
                                ("BF16", weight_bytes("BF16", 4, 8192), 351_797_248)):
        total = sum(size for (kind, _), size in amounts.items() if kind == k)
        require(total+excluded == header[k], "single-position bytes vs. header")
        require(total-40*weight_bytes(k, 8192, 4) == packed, "8-row panel size")
    require(amounts["Q4_K", "expert"]*40*8 == header["Q4_K"], "selected Q4 weight bytes")
    return amounts


@dataclass(frozen=True)
class Groups:
    # n includes the (separate) final input. f and t exclude it.
    n: int
    f: int
    t: int
    pairs: int

    def passes(self, mode):
        require(mode in (A, B) and self.n > 0, "unknown configuration")
        f, t, p = self.f, self.t, self.pairs
        require((f, t) == ((self.n-1)//4, (self.n-1)%4//2), "group counts")
        require(0 <= p <= 4*40*(4*f+2*t) and (not p or mode == B), "expert pairs")
        single = self.n - 4*f - 2*t
        pairs = single + 2*f + t
        blocks = single + f + t
        fused = mode == B
        return {"linear": blocks if fused else pairs, "four": blocks if fused else self.n,
                "two": pairs if fused else self.n, "hc": blocks if fused else self.n,
                "single": self.n, "head": 1, "expert": 40*8*self.n-p}

    def operands(self, mode, sizes):
        counts = self.passes(mode)
        return {key: unit*counts[key[1]] for key, unit in sizes.items()}


def prompt(row):
    mode = row["mode"], row["method"]
    g = Groups(len(row["input"])-row["skipped"], row["fours"], row["twos"], row["expert"][2])
    require(row["width"] == 4 and row["skipped"] == 16 and not row["audit"], "warm timed row")
    groups, n = g.f+g.t, 4*g.f+2*g.t
    require(row["expert"][:2] == ([40*groups, 40*n] if mode == B else [0, 0])
            and row["mixer"] == ([80*groups, 80*n]*2 if mode == B else [0]*4), "counter mismatch")
    g.passes(mode)
    return g


def tail(row):
    n = len(row["tokens"])-1
    begin, end = row["phase"][:3], row["phase"][3:]
    total, q8, prep = (b-a for a, b in zip(begin, end, strict=True))
    if n == 0:
        require(total == q8 == prep == 0, "unexpected tail")
        return None
    require(total > q8 > prep > 0 and row["hz"] > 0, "invalid TSC partition")
    tick = 1000 / (row["hz"]*n)
    return dict(total=total*tick, q8=q8*tick, prep=prep*tick,
                part=100*prep/q8, gain=100*prep/(total-prep))


def totals(values):
    return {kind: sum(b for (k, _), b in values.items() if k == kind)
            for kind in ("Q8_0", "BF16", "Q4_K")}


def analyze(folder, name, sizes):
    data = [r for r in map(json.loads, (folder / name / "runs.jsonl").read_text().splitlines())
            if not r["audit"]]
    require(len(data) == 8 and all(r["case"] == name for r in data), "wrong trials")
    results = {}
    for mode in (A, B):
        trials = [r for r in data if (r["mode"], r["method"]) == mode]
        require([r["iteration"] for r in trials] == [1, 2, 3, 4], "missing round")
        groups = set(map(prompt, trials))
        require(len(groups) == 1, "changing sharing counts")
        info = groups.pop()
        times = list(map(tail, trials))
        require(all(times) or not any(times), "changing termination")
        results[mode] = info, info.operands(mode, sizes), times
    require(results[A][0].n == results[B][0].n, "different position counts")
    return results


def reduction(run):
    a, b = (sum(run[mode][1].values()) for mode in (A, B))
    return 100*(1-b/a)


def with_page_tails(run):
    # Every split 576 KiB projection has two spans and at most one split
    # row. Triple remainders can sum to at most 7 rows, and must sum to a
    # multiple of 4. Charge 4 twice-read rows for each of the 3 projections.
    extra = sum(weight_bytes("Q4_K", n, 4) for n in (2048, 2048, 512))
    a, b = (sum(run[mode][1].values()) for mode in (A, B))
    return 100*(1-(b+extra*run[B][0].pairs)/a)


def check(run, per_token):
    if not all(run[B][2]):
        return "保留"
    gain = median(item["gain"] for item in run[B][2])
    return "支持" if (reduction(run) >= 30 and per_token[A] == per_token[B] and gain < 1) else "反証"


def spread(times, key):
    if not all(times):
        return "—"
    ys = [item[key] for item in times]
    return f"{median(ys):.4f} [{min(ys):.4f}, {max(ys):.4f}]"


def tables(runs, per_token, *, failed):
    print("# 同じ入力と同じ重みをそれぞれ共有した場合の違い")
    print()
    print("A = pfast/pair4、B = kp-tvfast/mix4。platform は確認に予定した入力、その他は探索。"
          "各 4 周で組数とバイト数はそれぞれ一定。"
          "内積へ渡す重みを集約単位で数えた値。実際の DRAM 転送量や性能上限は未測定。")
    print()
    if failed:
        print("**確認は保留。** platform の外部参照の得点が異なり、確認としての判定を停止した。"
              "以下の全ての値は NUC 内での探索用。")
        print()
    print("## 初回までの重みの供給量（十進 GB）")
    print()
    print("|質問|方式|実行位置|4位置の組|2位置の組|専門家の対|Q8_0|BF16|Q4_K|合計|減少率|境界を考慮した下限|")
    print("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
    for name, run in runs.items():
        for mode, label in ((A, "A"), (B, "B")):
            g, operands, _ = run[mode]
            families = totals(operands)
            sizes = "|".join(f"{b/1e9:.4f}" for b in (*families.values(), sum(families.values())))
            rate = f"{reduction(run):.2f}%" if mode == B else "—"
            low = f"{with_page_tails(run):.2f}%" if mode == B else "—"
            print(f"|{name}|{label}|{g.n}|{g.f}|{g.t}|{g.pairs:,}|{sizes}|{rate}|{low}|")
    print()
    print("境界の列では、全専門家の全対で 3 射影すべてが 64 MiB 境界をまたぎ、"
          "各 4 行を別々に計算したと仮定した。B に 1 対あたり 10,368 バイトを加える。")
    print()
    print("## 初回までに省いた量（十進 GB）")
    print()
    print("対照の線形注意の入力は既に 2 位置で共用。"
          "Q8_0 と BF16 の HC の下向き射影は 260 行中の 256 行を共用し、末尾 4 行は単独。")
    print()
    print("|形式|対象|" + "|".join(runs) + "|")
    print("|---|---|" + "---:|"*len(runs))
    for kind, role in per_token[A]:
        saved = [(run[A][1][kind, role]-run[B][1][kind, role])/1e9 for run in runs.values()]
        print(f"|{kind}|{LABELS[role]}|" + "|".join(f"{v:.4f}" for v in saved) + "|")
    print()
    print("## 最初の予測後の 1 位置（十進 MB）")
    print()
    print("|方式|Q8_0|BF16|Q4_K|合計|")
    print("|---|---:|---:|---:|---:|")
    for mode, name in ((A, "A"), (B, "B")):
        values = totals(per_token[mode])
        print(f"|{name}|" + "|".join(f"{v/1e6:.4f}" for v in (*values.values(), sum(values.values()))) + "|")
    print()
    print("## 後続で Q8_0 への入力変換だけを完全に省けたときの改善余地")
    print()
    print("通常の 4 周の中央値 [最小, 最大]。T はモデル処理、P は Q8_0 の入力変換。"
          "各時間は後続の位置数で割った値。改善余地は各周の 100 × P / (T−P)。"
          "他が不変と仮定したモデル内部の処理率で、通信や表示は含めない。")
    print()
    print("|質問|方式|T ms|Q8_0 ms|P ms|P / Q8_0 %|改善余地 %|")
    print("|---|---|---:|---:|---:|---:|---:|")
    for name, run in runs.items():
        for mode, label in ((A, "A"), (B, "B")):
            values = (spread(run[mode][2], k) for k in ("total", "q8", "prep", "part", "gain"))
            print(f"|{name}|{label}|" + "|".join(values) + "|")
    print()
    verdict = "保留" if failed else check(runs["platform"], per_token)
    print("platform での予測の判定は" + verdict + "。")


if __name__ == "__main__":
    root = FINAL / "results"
    summaries = platform_evidence.stages(root)
    require(combined.BASE == A and all(tuple(s["chosen"]) == B for s in summaries.values()),
            "only the recorded A/B comparison is supported")
    amounts = catalogue()
    data = {name: analyze(root, name, amounts) for name in summaries}
    decode = {mode: Groups(1, 0, 0, 0).operands(mode, amounts) for mode in (A, B)}
    tables(data, decode, failed=summaries["platform"].get("reference") == "failed")
