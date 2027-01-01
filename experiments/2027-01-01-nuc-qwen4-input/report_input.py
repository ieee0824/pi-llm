"""Check complete paired runs, then export only metrics and identity hashes."""
import argparse
import json
from pathlib import Path
import re
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from bench_input import CONTROL, order, require, validate

# The target timestamps the phase that includes the first vocabulary projection.
# Do not add pack, QSA or transport subintervals to the inclusive counters.
PHASES = ("q4", "q8", "bf16", "f32", "experts", "gdn", "attention",
          "other_model", "outside")
COLUMNS = ("first_s", "skip_span_s", "predictions", "decode_tps", "total_s",
           "send_calls", "pairs", "bf16_fast", "packed", "offsets", "guard_max_us",
           "free_bytes", "cpu_restores", "jobs", *PHASES)


def check(doc):
    modes, rounds = doc["modes"], doc["rounds"]
    steps = doc["steps"]
    require(modes[0] == CONTROL and len(set(modes)) == len(modes) >= 2, "plans")
    require(steps in (["cold"], ["cold", "repeat", "follow"]) and rounds > 0, "design")
    expected = [(r, m, s) for r in range(rounds + 1) for m in order(modes, r) for s in steps]
    require([(v["round"], v["mode"], v["step"]) for v in doc["rows"]] == expected,
            "incomplete run or different trial order")
    refs, sizes = {}, {}
    for row in doc["rows"]:
        validate(row)
        step = row["step"]
        h = doc["hashes"][int(step == "follow")]
        ident = row["identity"]
        require(row["audit"] == (row["round"] == 0)
                and ident["input_hash"] == h and row["limit"] == doc["limit"] == ident["limit"]
                and (row["predictions"] == row["limit"] or ident["eog"]), "question or limit")
        require((step == "cold") == (row["skipped"] == 0), "missing reuse or warm first ask")
        size = [row["inputs"], row["skipped"], row["predictions"]]
        require(sizes.setdefault(step, size) == size, "different lengths")
        ref = refs.setdefault(h, dict(ident, top2_first=row["first_hash"]))
        keys = set(ref) - {"top2_first"}
        if row["audit"]:
            require({"first", "logits", "routes"} <= keys and
                    all(ident[k] == row["stats"][k] for k in ("logits", "routes")), "audit")
        else:
            keys -= {"first", "logits", "routes"}
        require(set(ident) == keys and all(v == ref[k] for k,v in ident.items())
                and ref["top2_first"] == row["first_hash"], "different result")
    return refs, sizes


def metrics(row):
    t0, hz = row["phase"][0], row["hz"]
    pre = [x-y for x,y in zip(row["stats"]["ticks"], row["decode"][:7], strict=True)]
    phase = [t/hz for t in (*pre, t0-sum(pre))] + [row["first_s"]-t0/hz]
    peak = max(row["decode"][9:])*1e6/hz if row["audit"] else None
    values = [row["first_s"], row["skip_s"], row["predictions"], row["tps"],
              row["total_s"], row["batch"][2], row["experts"][2], *row["batch"][3:],
              peak, row["free"], sum(row["stats"]["restored"]), row["stats"]["jobs"], *phase]
    require(len(COLUMNS) == len(values), "metric columns")
    return [round(x, 6) if isinstance(x, float) else x for x in values]


def summary(doc):
    refs, sizes = check(doc)
    by_step = {}
    for step in doc["steps"]:
        table = {}
        for mode in doc["modes"]:
            matched = [r for r in doc["rows"] if r["step"] == step and r["mode"] == mode]
            audit, *timed = map(metrics, matched)
            control = table[CONTROL]["timed"] if table else timed
            first = [v[0] for v in timed]
            change = 100*(median(first)/median(r[0] for r in control)-1)
            table[mode] = dict(audit=audit, timed=timed, median_s=median(first),
                               change_pct=round(change, 3),
                               wins=sum(x < y[0] for x,y in zip(first,control,strict=True)))
        by_step[step] = table
    return dict(case=doc["case"], modes=doc["modes"], rounds=doc["rounds"],
                lengths=sizes, references=refs, results=by_step)


def report(name, summary):
    for step, table in summary["results"].items():
        inputs, skip, _ = summary["lengths"][step]
        print(f'{name}/{step} inputs {inputs} skipped {skip}')
        print("plan     median s   range s            change    wins    q8   bf16    moe    other   outside")
        for mode, info in table.items():
            cols = dict(zip(COLUMNS, zip(*info["timed"]), strict=True))
            times = cols["first_s"]
            fields = ("q8", "bf16", "experts", "other_model", "outside")
            print("%-7s %8.4f   %8.4f–%8.4f  %+6.2f%%   %d/%d  " %
                  (mode, info["median_s"], min(times), max(times), info["change_pct"],
                   info["wins"], len(times)),
                  " ".join(f"{median(cols[f]):6.3f}" for f in fields))


def versus(table, plan, reference):
    """Paired wins use the same round, regardless of the execution order."""
    times = [v[0] for v in table[plan]["timed"]]
    control = [v[0] for v in table[reference]["timed"]]
    require(len(times) == len(control) == 4, "expected four timing rounds")
    return (100*(1-median(times)/median(control)),
            sum(x < y for x,y in zip(times,control,strict=True)))


def select_development(short, medium):
    """Only the second development screen can choose the expert pair layout."""
    base = "16-63"
    require(short["case"] == "deque" and medium["case"] == "2025B"
            and short["modes"] == medium["modes"] == [CONTROL,base,"16-127","16-191"]
            and list(short["results"]) == list(medium["results"]) == ["cold"], "wrong screen")
    options = [(0., base)]
    for mode in medium["modes"][2:]:
        small, _ = versus(short["results"]["cold"], mode, base)
        gain, wins = versus(medium["results"]["cold"], mode, base)
        print(f"{mode} vs {base}: deque {small:+.2f}%, 2025B {gain:+.2f}% saved, {wins}/4 wins")
        if small >= 0 and gain >= 3 and wins >= 3:
            options.append((gain, mode))
    return max(options)[1]


def confirm(runs, plan):
    by_case = {run["case"]: run for run in runs}
    require(set(by_case) == {"gcd","tickets","sensors"} and len(runs) == 3, "missing holdout")
    for case, run in by_case.items():
        require(run["modes"] == [CONTROL,plan] and set(run["results"]) == {"cold","repeat","follow"}
                and all(ref["limit"] == 16 for ref in run["references"].values()), "wrong holdout design")
        gain, wins = versus(run["results"]["cold"], plan, CONTROL)
        require(gain >= 0 if case == "gcd" else gain >= 5 and wins >= 3, "TTFT regression: " + case)
    return plan


def write_summary(path, doc):
    """Keep a numeric series on one line, without rounding it again."""
    text = json.dumps(doc, indent=2, allow_nan=False)
    text = re.sub(r'\[\s+([-0-9][0-9., \nnull\-e+]*)\s*\]',
                  lambda m: "[" + " ".join(m[1].split()) + "]", text)
    require(json.loads(text) == json.loads(json.dumps(doc)), "output")
    path.write_text(text + "\n")


def export(out, paths):
    data = {}
    for folder in paths:
        data[folder.name] = summary(json.loads((folder / "run.json").read_text()))
        report(folder.name, data[folder.name])
    require(len(data) == len(paths), "duplicate trial name")
    if out:
        # Keep the file diffable, one row per request. The audit row is not timed.
        write_summary(out, dict(columns=COLUMNS, runs=data))
    return data


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("trials", nargs="+", type=Path)
    parser.add_argument("--out", type=Path)
    gate = parser.add_mutually_exclusive_group()
    gate.add_argument("--select-pairs", action="store_true", help="requires deque then 2025B")
    gate.add_argument("--confirm", choices=("16-63","16-127","16-191"), help="requires all three holdouts")
    args = parser.parse_args()
    results = export(args.out, args.trials)
    if args.select_pairs:
        require(len(results) == 2, "expected two screens")
        print("CANDIDATE", select_development(*results.values()))
    elif args.confirm:
        print("CONFIRMED", confirm(list(results.values()), args.confirm))
