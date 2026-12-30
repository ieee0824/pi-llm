"""Offline, causal two-position model. No cached answers are used for proposals."""
from collections import Counter
from itertools import product
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
PREV = HERE.parent / "2026-12-30-nuc-qwen4-decode10"
RATIOS = (1.25, 1.5, 1.75)
POLICIES = tuple(product(("all", "generated"), (1, 2, 3, 4, 6, 8), (1, 2)))


def cases():
    known = {}
    for source in (PREV/"prior_runs.txt").read_text().splitlines():
        for row in map(json.loads, (HERE.parent/source).read_text().splitlines()):
            if "input" not in row:
                continue
            input_ids = tuple(row["input"])
            other = known.get(input_ids)
            if other:
                n = min(len(row["tokens"]), len(other["tokens"]))
                if row["tokens"][:n] != other["tokens"][:n]:
                    raise ValueError("inconsistent earlier outputs")
                if n == len(row["tokens"]):
                    continue
            known[input_ids] = row
    if len(known) != 38:
        raise ValueError("input coverage")
    return sorted((r for r in known.values() if len(r["tokens"]) >= 32 or len(r["input"]) >= 1024),
                  key=lambda r:r["case"])


def propose(prefix, length, votes):
    # Only matches with a known successor count. Overlapping suffixes allowed.
    longest = length
    options = []
    for i in range(length, len(prefix)):
        k = 0
        while k < i and prefix[i-1-k] == prefix[-1-k]:
            k += 1
        if k > longest:
            longest = k
            options = []
        if k == longest:
            options.append(prefix[i])
    if not options:
        return None
    count = Counter(options)
    candidate_id = max(reversed(options), key=count.get)
    return candidate_id if count[candidate_id] >= votes else None


def simulate(row, policy, proposer=propose):
    search, minimum, votes = policy
    generated = [x[0] for x in row["tokens"]]
    prefix = list(row["input"]) if search == "all" else []
    prefix.append(generated[0])
    k = 1
    calls = guesses = extra = matches = 0
    while k < len(generated):
        guess = proposer(prefix, minimum, votes) if row["limit"]-k >= 2 else None
        calls += 1
        guesses += guess is not None
        correct = guess == generated[k]
        matches += correct
        take = 1 + int(correct and k+1 < len(generated))
        extra += take-1
        prefix.extend(generated[k:k+take])
        k += take
    if calls + extra != len(generated)-1 or extra > matches or matches > guesses:
        raise ValueError("bad accounting")
    return Counter(positions=k-1, calls=calls, guesses=guesses, matches=matches,
                   extra=extra, displayed=k-1-int(row["eog"]))


def ratio(c, paired):
    return c["positions"] / (c["calls"] + (paired-1)*c["guesses"])


def label(policy):
    return "-".join(map(str, policy))


def item(name, s):
    break_even = "—" if not s["guesses"] else f'{1+s["extra"]/s["guesses"]:.3f}'
    rates = "|".join(f"{ratio(s,r):.3f}" if s["positions"] else "—" for r in RATIOS)
    return (f'|{name}|{s["positions"]}|{s["guesses"]}|{s["matches"]}|{s["extra"]}|'
            f'{break_even}|{rates}|')


def report():
    inputs = cases()
    rows = {r["case"]:r for r in inputs}
    if len(rows) != len(inputs):
        raise ValueError("duplicate case name")
    selected = [key for key, r in rows.items() if len(r["tokens"]) >= 32]
    print("# 確定済みのIDだけから1個を提案した場合の費用試算\n")
    print("過去にNUCで得た確定列を使用。実機での高速化率は未測定。全て探索用。")
    print("各問の先頭後の予測位置数を、単位置換算の費用で割る。1より小さいと不利。"
          " 2位置の費用比 r には状態の保持と必要なら復元も含める。")
    print("列の順は全履歴または出力のみ・最小一致長・必要票数。"
          "当たりのうち終了によって2個目を確定できない場合は節約に含めない。")
    print("32予測以上の合計は " + "、".join(selected) + "。")
    valid = []
    results = {}
    for policy in POLICIES:
        stats = {k:simulate(r,policy) for k,r in rows.items()}
        stats["合計"] = sum((stats[k] for k in selected), Counter())
        results[policy] = stats
        if min(ratio(stats[k],1.5) for k in ("dedup","platform")) >= 1.05:
            valid.append(label(policy))
    print("\nr=1.50でdedupとplatformの両方が1.05以上となる条件は" +
          ("、".join(valid) if valid else "なし") + "。")
    for key in ["合計", *rows]:
        print(f"\n## {key}\n")
        if key in rows:
            print(f'入力{len(rows[key]["input"])}、予測{len(rows[key]["tokens"])}。'
                  + ("合計から除外した短い出力。" if key not in selected else "") + "\n")
        print("|探索条件|位置|提案|当たり|節約位置|損益分岐r|1.25|1.50|1.75|")
        print("|---|---:|---:|---:|---:|---:|---:|---:|---:|")
        for policy, stats in results.items():
            print(item(label(policy),stats[key]))


if __name__ == "__main__":
    report()
