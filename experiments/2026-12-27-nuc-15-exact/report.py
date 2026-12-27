"""Summarize validated trial metadata. Recheck final results from all four raw logs."""
import argparse
from collections import defaultdict
import json
from pathlib import Path
import random
from statistics import median

from audit import A, HERE, LEGACY, check, display, legacy_board, metrics, parse, records


def summarize(paths):
    baseline = None
    paired = defaultdict(dict)
    for path in paths:
        run = json.loads(path.read_text())
        rows = run["rows"]
        assert run["stage"] == "dev"
        if baseline:
            check(baseline, rows)
        else:
            baseline = rows
        display(path.stem, rows)
        if path.stem != "old":
            rev = run["reverse"]
            assert rev == path.stem.endswith("-R")
            pair = paired[path.stem.removesuffix("-R")]
            assert rev not in pair
            pair[rev] = run
    ordered = []
    for label, pair in paired.items():
        if len(pair) != 2:
            continue
        a, b = pair[False], pair[True]
        assert (a["kernel"], a["draft"]) == (b["kernel"], b["draft"])
        assert [(r["task"], r["proposed"], r["hits"]) for r in a["rows"]] == [
            (r["task"], r["proposed"], r["hits"]) for r in reversed(b["rows"])]
        ordered.append((label, a["rows"] + b["rows"]))
    if ordered:
        print("Development conditions with both orders, pooled by decode time")
        for tag, rows in sorted(ordered, key=lambda item: -metrics(item[1])["pps"]):
            display(tag, rows)


def repetition_check(directory, a, w):
    """Descriptive sensitivity analysis only. Keep every task in the main comparison."""
    task = 0
    ids = []
    for line in records(directory / "A1.log"):
        if line.startswith("INPUT "):
            task += 1
        elif task == 11 and line.startswith("TOKEN "):
            ids.append(int(line.split()[1]))
    assert len(ids) == a[10]["n"] and not a[10]["eos"]
    windows = [tuple(ids[i:i+8]) for i in range(len(ids)-7)]
    print(f"exploratory task11 distinct_8grams={len(set(windows))}/{len(windows)}")
    for label, start in (("all", 1), ("explanations", 7)):
        x, y = (metrics([r for r in run if r["task"] >= start and r["task"] != 11])
                for run in (a, w))
        print(f"exploratory {label}_without_task11 "
              f"pps_A={x['pps']:.4f} pps_W={y['pps']:.4f} "
              f"ratio={y['pps']/x['pps']:.5f} time_saved_pct={100*(1-y['seconds']/x['seconds']):.3f}")


def compare(directory, winner, draft, stage):
    all_runs = defaultdict(list)
    durations = defaultdict(list)
    base = None
    print("ABBA. First pair forward, second pair reverse. EOS counts as a prediction.")
    for name, kind, rev in [("A1", A, False), ("W1", winner, False),
                            ("W2", winner, True), ("A2", A, True)]:
        rows = list(parse(directory/(name + ".log"), stage, kind,
                          draft if kind != A else "", rev))
        if base is not None:
            check(base, rows)
        else:
            base = rows
        all_runs[name[0]].extend(rows)
        display(name, rows)
        durations[name[0]].append(metrics(rows)["pps"])
    a, w = all_runs["A"], all_runs["W"]
    display("baseline", a)
    display("winner", w)
    for tag, run in (("baseline", a), ("winner", w)):
        total = [r["first"] + r["decode"] for r in run]
        emitted = sum(r["n"] - int(r["eos"]) for r in run)
        print(f"{tag} response_med_s={median(total):.4f} "
              f"response_min_max_s={min(total):.4f},{max(total):.4f} "
              f"mean_group_s={sum(total)/2:.4f} output_tokens_excl_eos={emitted} "
              f"output_per_s_incl_input={emitted/sum(total):.4f}")
    if stage == "legacy":
        old = []
        for r in (1, 2):
            path = LEGACY / f"large-fresh-B-{r}.log"
            rows = list(parse(path, stage, A, "", r == 2))
            check(base, rows)
            old.extend(rows)
            trials = list(legacy_board().trials(path, "large", "fresh", "B", r))
            correct = sorted(t.task for t in trials if t.verdict == "pass")
            assert len(trials) == len(rows)
            print(f"same_as_legacy_{r}=true passed_functions={correct}")
        display("old_EFI", old)
        print(f"decode_ratio_vs_old={metrics(w)['pps']/metrics(old)['pps']:.5f} "
              f"time_saved_vs_old_pct={100*(1-metrics(w)['seconds']/metrics(old)['seconds']):.3f}")
    if stage == "general":
        for label, run in [("baseline", a), ("winner", w)]:
            display(label+"-code", [r for r in run if r["task"] <= 6])
            display(label+"-explanation", [r for r in run if r["task"] > 6])
        repetition_check(directory, a, w)
    ratio = [v/u for u, v in zip(durations["A"], durations["W"], strict=True)]
    x, y = metrics(a), metrics(w)
    print(f"decode_ratio_by_order={ratio[0]:.5f},{ratio[1]:.5f} "
          f"pooled={y['pps']/x['pps']:.5f} all_pps_ratio={y['all_pps']/x['all_pps']:.5f} "
          f"time_saved_pct={100*(1-y['seconds']/x['seconds']):.3f}")
    print("per question, pooled across both orders")
    print("task predictions_per_run eos pps_A pps_W decode_ratio first_A_s first_W_s hits proposed")
    speedups, pairs = [], []
    for i in range(1, len(base)+1):
        left, right = ([r for r in run if r["task"] == i] for run in (a, w))
        assert len(left) == len(right) == 2
        assert [r["reused"] for r in left] == [r["reused"] for r in right]
        for run in (left, right):
            assert run[0]["proposed"] == run[1]["proposed"]
            assert run[0]["hits"] == run[1]["hits"]
        p, q = metrics(left), metrics(right)
        pairs.append((sum(r["decode"] for r in left), sum(r["decode"] for r in right)))
        speedups.append(q["pps"]/p["pps"])
        print(i, left[0]["n"], int(left[0]["eos"]), f"{p['pps']:.3f} {q['pps']:.3f} "
              f"{speedups[-1]:.4f} {p['first']:.4f} {q['first']:.4f} {q['hits']} {q['proposed']}")
    print(f"faster_questions={sum(s>1 for s in speedups)}/{len(speedups)} "
          f"min/median/max={min(speedups):.4f}/{median(speedups):.4f}/{max(speedups):.4f}")
    # The same number of verified predictions cancels out of the ratio.
    # Keep both repetitions of a question together while resampling.
    rng = random.Random(15027)
    ratios = []
    for _ in range(10000):
        old, new = zip(*rng.choices(pairs, k=len(pairs)))
        ratios.append(sum(old)/sum(new))
    ratios.sort()
    print(f"paired_question_bootstrap_p025_p975={ratios[249]:.4f},{ratios[9749]:.4f}")
    print(f"dispatch_reduction_pct={100*(1-y['calls']/x['calls']):.3f} "
          f"same_input_positions={sum(r['inputs'] for r in w)} "
          f"reused={sum(r['reused'] for r in w)}")
    print(f"same_predictions={y['predictions']} paired_runs={len(w)} "
          f"eos_per_order={sum(r['eos'] for r in base)} limit_per_order={sum(not r['eos'] for r in base)}")
    print("decision=" + ("support" if min(ratio)>1 and y["seconds"]<x["seconds"] else
                          "no-speedup" if max(ratio)<=1 else "undetermined"))


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    parser = argparse.ArgumentParser()
    parser.add_argument("files", nargs="*", type=Path)
    parser.add_argument("--confirm", type=Path)
    parser.add_argument("--stage", choices=("confirm", "general", "legacy"), default="confirm")
    parser.add_argument("--winner")
    parser.add_argument("--draft", default="")
    args = parser.parse_args()
    if args.confirm:
        compare(args.confirm, args.winner, args.draft, args.stage)
    elif args.files:
        summarize(args.files)
    else:
        summarize(sorted((HERE / "dev").glob("*.json")))
