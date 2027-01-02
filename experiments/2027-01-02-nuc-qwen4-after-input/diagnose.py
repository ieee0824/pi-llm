"""Offline accounting. Only synthetic timings, counters and hashes are needed."""
from collections import defaultdict
from pathlib import Path
from statistics import median
import argparse
import json
import math
import sys

HERE = Path(__file__).resolve().parent
PR66 = HERE.parent / "2027-01-01-nuc-qwen4-input"
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-after-q8"))
from volume import q8_bytes

PARTS = ("q4_solo", "q8", "bf16", "f32", "experts", "gdn", "attention", "score", "select", "other")
FAMILIES = ("vocab", "qkv_gate", "other2048", "wide4096", "narrow", "hc8192")
SIZES = (512, 2304, 4096, 8192)


def check(cond, error):
    if not cond:
        raise ValueError(error)


def read(path):
    return json.loads(path.read_text())


def span(values):
    values = list(values)
    check(values and all(map(math.isfinite, values)), "no finite samples")
    return [round(v, 6) for v in (median(values), min(values), max(values))]


def summarize(metrics):
    check(metrics and all(x.keys() == metrics[0].keys() for x in metrics), "unequal metrics")
    return {k: span(x[k] for x in metrics) for k in metrics[0]}


def budget(ticks, total, hz, seconds, n):
    check(0 <= sum(ticks) <= total and total > 0 and min(ticks) >= 0 and n > 0, "counter overlap")
    unit = 1000 / (n * hz)
    model = total * unit
    wall = seconds * 1000 / n
    check(wall >= model, "negative uninstrumented time")
    parts = dict(zip(PARTS, (x * unit for x in (*ticks, total-sum(ticks))), strict=True))
    return dict(parts, model=model, wall=wall, outside=wall-model, q8_pct=100*ticks[1]/total,
                attention_pct=100*ticks[6]/total, score_select=parts["score"]+parts["select"])


def profile(row):
    hz, n = row["hz"], row["predictions"]-1
    whole = row["stats"]["ticks"] if "stats" in row else row["ticks"]
    t0, q0, p0, t1, q1, p1 = row["phase"]
    a, b, c, d = row["qsa"]
    deco = row["decode"]
    check(len(deco) == 13 and not any(deco[9:]) and n >= 0 and hz > 0, "audit or bad clock")
    check(q0 == whole[1]-deco[1] and q1 == whole[1] and 0 <= p0 <= q0 and 0 <= p1-p0 <= deco[1],
          "Q8 accounting")
    check(0 < t0 <= t1 and (t1 > t0) == bool(n) and 0 <= a <= c and 0 <= b <= d, "phase counters")
    pre = [x-y for x, y in zip(whole, deco[:7], strict=True)]
    first = budget(pre+[a, b], t0, hz, row["first_s"], 1)
    length = row["inputs"]
    new = length-row["skipped"]
    check(new > 0 and (a > 0) == (b > 0) == (length >= 2052), "first index timer")
    first.update(reused=row["skipped"], new=new, model_per_input=first["model"]/new,
                 skip_span=row["skip_s"]*1000, within_q8_prep=p0*1000/hz)
    if not n:
        check(not any(deco) and not row["decode_s"] and not any(row["opt"]), "unexpected decode")
        return first, None
    post = budget(deco[:7]+[c-a, d-b], t1-t0, hz, row["decode_s"], n)
    post.update(predictions_s=n/row["decode_s"], within_q8_prep=(p1-p0)*1000/(n*hz),
                jobs=deco[7]/n, guards=deco[8]/n)
    if "opt" in row:
        groups = row["opt"][:6]
        total, live = row["opt"][6:]
        eligible = [s for s in range(length+1, length+n+1) if s >= 2052]
        check(sum(groups) == deco[1] and len(groups) == 6 and min(groups) > 0, "Q8 partition")
        scalar = 10*sum((s+15)//16 for s in eligible)
        # Rejected speculative positions also have tile counters. The sum
        # cannot be reconstructed from the accepted prefix alone.
        check((total >= scalar if row["step"] == "B" and "spec" in row else total == scalar)
              and 0 <= live <= total, "PV tiles")
        check((c > a) == (d > b) == bool(eligible), "decode index timer")
        post.update({k: v*1000/(n*hz) for k, v in zip(FAMILIES, groups, strict=True)})
        post["top2_q8_pct"] = 100*sum(groups[:2])/deco[1]
        if eligible and "spec" not in row:
            post["live_pct"] = 100*live/total
            post["live_per_layer"] = live/(10*len(eligible))
            post["selected_pct"] = 100*512*len(eligible)/sum(s//4 for s in eligible)
    return first, post


def validate_current(row):
    stats = row["stats"]
    check(row["mode"] == "16-127" and not row["audit"] and stats["entered"] == stats["restored"]
          and len(stats["entered"]) == 4 and min(stats["entered"]) > 0
          and stats["ids"] == [0, 2, 3, 1] and stats["total"] == row["phase"][3],
          "four CPU state or duration")
    check(row["emit"][0] == row["predictions"] and row["emit"][1] == row["emit"][3] == 0
          and 0 < row["first_s"] <= row["first_s"]+row["decode_s"] < row["total_s"], "delivery")
    p = (row["end"] - 1)//16*16
    check(row["points"] == [p, p-16] and row["skipped"] <= p
          and (row["reason"] == "guide" or row["skipped"] <= row["lcp"]), "checkpoint")
    return profile(row)


def boundary(doc):
    rows = doc["rows"]
    check(doc["case"] == "boundary" and doc["guide"]
          and [(r["round"], r["step"]) for r in rows] == [(i, s) for i in (1, 2) for s in "ACABBCC"],
          "boundary design")
    groups, hashes, answers = defaultdict(list), {}, {}
    prev = "-"
    for row in rows:
        f, _ = validate_current(row)
        label = row["step"]
        key = "short" if label == "A" else "same"
        check(row["inputs"] == (1028 if label == "A" else 1029)
              and row["limit"] == (1023 if label == "C" else 1024)
              and row["eog"] and row["predictions"] == 3 and f["score_select"] == 0,
              "boundary input or early stop")
        check(hashes.setdefault(key, row["input_hash"]) == row["input_hash"]
              and answers.setdefault(key, row["top2_hash"]) == row["top2_hash"], "boundary identity")
        pair = prev+label
        reason, skip = (("guide", 256) if pair == "-A" else ("config", 0) if pair in ("AB", "BC")
                        else ("hit", 1008))
        check((row["reason"], row["skipped"]) == (reason, skip)
              and row["lcp"] == (0 if prev == "-" else 1009 if "A" in pair else 1029), "boundary receipt")
        groups[pair].append(f)
        prev = label
    check(len(set(hashes.values())) == 2, "missing distinct input")
    pairs = {key: summarize(values) for key, values in groups.items()}
    config = [f["wall"] for k in ("AB", "BC") for f in groups[k]]
    hits = [f["wall"] for k in ("AC", "BB", "CC") for f in groups[k]]
    return dict(pairs=pairs, config_ms=span(config), hit_ms=span(hits),
                ratio=median(config)/median(hits), min_ratio=min(config)/max(hits),
                ab_vs_ac=[a["wall"]/c["wall"] for a,c in zip(groups["AB"], groups["AC"], strict=True)])


def aggregate(rows):
    first, post = zip(*(profile(r) for r in rows), strict=True)
    return dict(first=summarize(first), post=summarize(post))


def tail(doc):
    rows = doc["rows"]
    check(doc["guide"] and len(rows) == 17, "series design")
    seeds, groups = [], {}
    expected_skip = (256, 0, 2304, 4096)
    for i, p in enumerate(SIZES):
        seed, *batch = rows[4*i:4*i+4]
        first, post = validate_current(seed)
        check(seed["step"] == "seed" and seed["end"] == p+1 and seed["inputs"] == p+8
              and seed["limit"] == seed["predictions"] == 1 and post is None
              and seed["skipped"] == expected_skip[i], "wrong seed")
        seeds.append([p, seed["skipped"], seed["reason"], round(first["wall"], 3)])
        for j, row in enumerate(batch, 1):
            validate_current(row)
            check(row["step"] == "tail" and row["end"] == p+1 and row["round"] == j
                  and row["inputs"] == p+129 and row["predictions"] == row["limit"] == 65
                  and row["reason"] == "hit" and row["skipped"] == p and not row["eog"]
                  and row["batch"][:2] == [0, 8], "mismatched tail")
            check((row["input_hash"], row["top2_hash"]) == (batch[0]["input_hash"], batch[0]["top2_hash"]),
                  "tail identity")
        groups[p] = aggregate(batch)
    last, _ = validate_current(rows[-1])
    check(rows[-1]["step"] == "restore" and rows[-1]["inputs"] == 291
          and rows[-1]["limit"] == 1 and last["reused"] == 0, "public guide not rebuilt")
    return dict(seeds=seeds, groups=groups, restore_ms=last["wall"])


def client_row(row):
    # done_s starts at encoding, setup_s starts at HTTP acceptance. Subtract
    # the observed setup within done_s before moving to the launch clock.
    before = sum(row[k+"_s"] for k in ("encode", "prepare", "prime", "config"))
    done = row["done_s"] - before
    check(0 < row["asked"] < row["total_s"] <= done, "client duration")
    item = dict(inputs=row["inputs"], reused=row["skipped"], ask_to_first=row["asked"],
                ask_to_done=done, prepare=before, predictions=row["predictions"])
    if "cli_symbol_s" in row:
        ask = row["to_http_s"]+row["setup_s"]
        body = row["to_http_s"]+row["first_http_s"]
        symbol = row["cli_symbol_s"]
        check(0 < row["to_http_s"] < ask and ask+row["asked"] <= body <= symbol, "event order")
        item.update(launch_to_http=row["to_http_s"], http_to_ask=row["setup_s"],
                    launch_to_body=body, first_to_body=body-ask-row["asked"],
                    body_to_symbol=symbol-body, launch_to_symbol=symbol,
                    done_to_symbol=symbol-ask-done)
    if "first_http_s" in row:
        item.update(http_to_body=row["first_http_s"])
    if "display_s" in row:
        item.update(enter_to_marker=row["display_s"])
    return item


def prior(doc):
    board = {}
    for case, rows in doc["board"].items():
        check([(r["round"],r["step"]) for r in rows] ==
              [(i,k) for i in range(1,5) for k in ("cold", "repeat", "follow")], "prior design")
        board[case] = {key: aggregate([r for r in rows if r["step"] == key])
                       for key in ("cold", "repeat", "follow")}
    clients = {}
    for name, rows in doc["clients"].items():
        check(len(rows) == (2 if name.startswith("tui_") else 6), "missing client samples")
        clients[name] = summarize([client_row(r) for r in rows])
    cli = read(PR66 / "guide-cli.json")["rows"]
    check(len(cli) == 8 and len({r["identity"] for r in cli}) == 4, "guide study")
    for warm in (True, False):
        clients["guide_warm" if warm else "guide_cold"] = summarize(
            [client_row(r) for r in cli if r["public"] == warm])
    return dict(board=board, clients=clients)


def paired(doc, baseline):
    case, rows = doc["case"], doc["rows"]
    order = "ABBA" if case == "inventory" else "BAAB"
    check([r["step"] for r in rows] == ["seed", *order, "restore"] and doc["policy"] == "utility",
          "draft design")
    ref = baseline["rows"][9]
    check(case == baseline["case"] and ref["inputs"] == 4225 and ref["skipped"] == 4096, "reference")
    seed, _ = validate_current(rows[0])
    restore, _ = validate_current(rows[-1])
    check(rows[0]["reason"] == rows[-1]["reason"] == "cold"
          and rows[0]["inputs"] == 4104 and rows[-1]["inputs"] == 291
          and all(rows[0][k] == baseline["rows"][8][k] for k in ("input_hash", "top2_hash"))
          and all(rows[-1][k] == baseline["rows"][-1][k] for k in ("input_hash", "top2_hash")),
          "seed or guide mismatch")
    metrics = defaultdict(list)
    for j, row in enumerate(rows[1:-1], 1):
        first, post = validate_current(row)
        arm = row["step"]
        check(first["reused"] == 4096 and row["round"] == j and row["reason"] == "hit"
              and all(row[k] == ref[k] for k in
                      ("top2_hash", "input_hash", "predictions", "eog", "inputs", "limit")), "replay differs")
        pairs, quads, proposed, accepted = row["spec"]
        check(proposed == pairs + 3*quads and 0 <= accepted <= proposed
              and pairs+quads+accepted <= 64 and (arm == "B" or not proposed), "draft counts")
        if arm == "B":
            helper = row.get("helper", {})
            check(helper.get("proposed") == proposed and helper.get("triples") == quads
                  and helper.get("round_trips") == helper.get("skipped", -1)+pairs+quads,
                  "offer mismatch")
        post.update(first_ms=first["wall"], total_ms=1000*row["total_s"], proposed=proposed,
                    accepted=accepted, rejected=proposed-accepted, verified_per_committed=1+(proposed-accepted)/64,
                    dispatches=64-accepted)
        metrics[arm].append(post)
    result = {arm:summarize(metrics[arm]) for arm in "AB"}
    for field in ("first_ms", "wall", "total_ms", "q8", "predictions_s"):
        result[field+"_change_pct"] = 100*(result["B"][field][0]/result["A"][field][0]-1)
    result.update(seed_ms=seed["wall"], restore_ms=restore["wall"])
    return result


def client_control(doc, chunks):
    rows = doc["rows"]
    expected = [(m, p) for p in ("one", "several", "several", "one") for m in ("cli", "tui")]
    if not chunks:
        expected = [(m, None) for m in ("cli", "tui", "tui", "cli")]
    check(doc["synthetic"] and [(r["mode"],r.get("pattern")) for r in rows] == expected, "client design")
    groups = defaultdict(list)
    for r in rows:
        check(r["inputs"] == 309 and r["limit"] == 1024 and r["guide"] and r["session"]
              and r["gap_s"] >= 1.5, "different stub")
        key = r["mode"]+"_"+r.get("pattern","initial")
        groups[key].append({k:v for k,v in r.items() if k.endswith("_s")})
    return {k: summarize(g) for k,g in groups.items()}


def network(rows):
    check([r["delay"] for r in rows] == [None, 0., .4, 1.2, 1.2, .4, 0.], "link design")
    return dict(first_accept_s=rows[0]["accept_s"],
                retry_s=span(r["idle_s"]+r["accept_s"] for r in rows[1:]),
                accept_s={k:span(r["accept_s"] for r in rows if r["delay"] == k) for k in (0., .4, 1.2)},
                hello_ms=span(1000*r["hello_s"] for r in rows), probe_ms=span(1000*r["probe_s"] for r in rows))


def opportunity(group):
    med = lambda g, k: g[k][0]
    first = group["first"]
    post = group["post"]
    wall, q8 = med(post, "wall"), med(post, "q8")
    targets = {k: med(post,k) for k in ("q8", "attention", "experts", "score_select", "vocab", "qkv_gate")}
    targets["qkv_and_vocab"] = targets["qkv_gate"]+targets["vocab"]
    return dict(missing_ms=max(wall-100, 0),
                q8_required_pct=100*max(wall-100, 0)/q8,
                hypothetical_tps={k:1000/(wall-0.2*v) for k,v in targets.items()},
                hypothetical_first_ms={k:med(first,"wall")-0.2*med(first,k) for k in
                                       ("experts","q8","attention","bf16","score_select")})


def report(folder):
    data = read(folder / "board.json")
    result = prior(read(folder / "pr66.json"))
    result["boundary"] = boundary(data["boundary"])
    result["link"] = network(data["link"])
    result["simulated"] = client_control(data["display"], False) | client_control(data["chunks"], True)
    result["q8_bytes"] = dict(zip(FAMILIES, q8_bytes(), strict=True))
    result["tasks"] = {}
    for name in ("inventory", "calendar"):
        check(data[name]["case"] == name, "task mixup")
        series = tail(data[name])
        for group in series["groups"].values():
            group["sensitivity"] = opportunity(group)
        series["draft"] = paired(data["draft-"+name], data[name])
        result["tasks"][name] = series
    return result


def brief(results):
    cliff = results["boundary"]
    print("boundary config / hit (ms)", cliff["config_ms"], cliff["hit_ms"], "ratio", round(cliff["ratio"],2))
    for case in results["tasks"]:
        print(case, "history    first ms   attention ms    Q8 ms/step   attention ms/step   tok/s")
        for p, item in results["tasks"][case]["groups"].items():
            f, d = item["first"], item["post"]
            print("%17d %10.2f %13.2f %13.2f %18.2f %9.2f" % (
                p,f["wall"][0],f["attention"][0],d["q8"][0],d["attention"][0],d["predictions_s"][0]))
        arms = results["tasks"][case]["draft"]
        for arm in "AB":
            print("  4K",arm,"tok/s",arms[arm]["predictions_s"],"Q8 ms",arms[arm]["q8"])


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("--data", type=Path, default=HERE)
    ap.add_argument("--json", action="store_true")
    args = ap.parse_args()
    results = report(args.data)
    if args.json:
        print(json.dumps(results, ensure_ascii=False, indent=2, allow_nan=False))
    else:
        brief(results)
