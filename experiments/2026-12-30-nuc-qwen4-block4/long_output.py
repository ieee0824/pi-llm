"""Results after selection. Keep the old NUC regression distinct from the new Mac audit."""
import argparse
from pathlib import Path
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from blocks import CONFIGS, HELD as DEV_HELD, SERVING, joint, run, serving, setup
import diagnose
import drift
from q8study import BASE, Trial, execute, require, verify_summary
from score import compare, describe, group, tag

OLD, NEW = serving.CODE, "by_length"
HELD = {NEW: (
    "Return only Python code. Implement a function group_by_length(words) that groups an "
    "iterable of strings into a dictionary keyed by string length. Preserve word order within "
    "each group and preserve duplicates. Include examples using assert statements for an empty "
    "input, different lengths, and repeated strings. Do not import any modules.",
    "0f41039c23b9059f3f75c43093d8776618d80938bf77b765982675a8675c4de9")}


def schedule(stage, selected):
    require(selected in CONFIGS and stage in (OLD, NEW), "invalid supplementary conditions")
    if stage == OLD:
        for config in (BASE, selected, ("j-tvfast", selected[1])):
            yield Trial("prime", config, 0, "cold")
            yield Trial(OLD, config, 0, "hit")
    else:
        # The same two-arm AB/BA order as the first serving study.
        for t in serving.schedule(OLD, [BASE, selected]):
            yield Trial(NEW if t.case == OLD else t.case, t.config, t.turn, t.cache)


def observe(q, row, replay):
    joint.observe(q, row, replay)
    n = len(row["input"]) - row["skipped"] + len(row["tokens"]) - 1
    slabs = {"pair4": 60, "proj4": 140, "quad4": 140, "share4": 260, "both4": 260}
    expected = 793*n + 36*len(row["tokens"]) - slabs[row["method"]]*(row["twos"] + 3*row["fours"])
    require(row["stats"]["jobs"] + row["avoided_jobs"] == expected, "wrong job total")


def decision(a, b, visible):
    forward = compare(a, b, "first_s", 1)["values"]
    def better(stats):
        return all(stats[key]["gain_pct"] >= 1 and stats[key]["wins"] >= 3
                   for key in ("tps", "first_s"))
    result = "uncertain"
    if visible >= 64:
        if better(forward):
            result = "supported"
        elif better(compare(b, a, "first_s", 1)["values"]):
            result = "slower"
    return dict(result=result, values=forward)


def evaluate(root, stage, selected, *, live=False, raw=False, binary=None):
    require(not binary if stage == OLD else not live or binary, "reference for by_length only")
    path = root / stage
    trials = list(schedule(stage, selected))
    control, cases = None, ()
    if stage == OLD:
        report, _, _ = drift.verify(SERVING / "results")
        require(not report["mac_bits_match"], "missing known discrepancy")
        control = diagnose.verify_control(SERVING / "results")
    else:
        prior = (*DEV_HELD.values(), *serving.HELD.values(), *joint.HELD.values())
        require(HELD[NEW][1] not in {serving.DIGEST, *(d for _, d in prior)}, "reused prompt")
        cases = (NEW,)
    rows, meta = execute(path, trials, cases, HELD, False, live, raw, binary, setup=setup,
                         observe=observe, limit=128, control=control)
    checked = [r for r in rows if r["case"] == stage]
    r = checked[0]
    require(len(r["input"]) == (77 if stage == OLD else 83) and r["limit"] == 128, "code size")
    data = dict(meta=meta, inputs=len(r["input"]), visible=r["visible"], eog=r["eog"])
    if stage == OLD:
        require(len(checked) == 3 and all(r["audit"] for r in checked)
                and len(r["tokens"]) == 128 and not r["eog"], "incomplete code regression")
        data.update(configs=[tag((x["mode"], x["method"])) for x in checked],
                    scope="prior NUC only; known llama.cpp discrepancy",
                    logits=r["stats"]["logits"], routes=r["stats"]["routes"])
    else:
        measured = group(rows)
        pair = measured[NEW]
        require(set(pair) == {BASE, selected}, "supplementary methods")
        data.update(stats=describe(measured), comparison=decision(pair[BASE], pair[selected],
                                                                 r["visible"]))
    verify_summary(path, data, live or binary)
    return data


def study(root, stage, *, live=False, raw=False, binary=None):
    selected = tuple(run(root, "confirm", raw=raw)["confirm"]["selected"])
    if stage == NEW:
        evaluate(root, OLD, selected, raw=raw)
    return evaluate(root, stage, selected, live=live, raw=raw, binary=binary)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("case", choices=(OLD, NEW))
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    p.add_argument("--reference", type=Path)
    args = p.parse_args()
    result = study(args.root, args.case, live=args.run, raw=args.raw, binary=args.reference)
    print(args.case, result["visible"], result.get("comparison", result.get("scope")))
