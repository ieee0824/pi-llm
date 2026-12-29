"""Replay the published follow-up trials and their predeclared decisions, offline."""
import argparse
from collections import Counter
import json
from pathlib import Path
import re
import sys

HERE = Path(__file__).resolve().parent
SIBLING = HERE.parent
STUDY = "2026-12-29-nuc-qwen4-"
F_SEED = SIBLING / (STUDY + "compute") / "results"
F_PREFIX = SIBLING / (STUDY + "prefix") / "results"
G = SIBLING / (STUDY + "prefill") / "results"
LIMIT = SIBLING / "2026-12-30-nuc-qwen4-context-limit" / "results"
sys.path[:0] = list(map(str, (HERE, F_PREFIX.parent, G.parent, LIMIT.parent,
                             SIBLING / (STUDY + "panels"))))
import batch
import check
import paired
import prepare
import selection
from analyze import Replay, probe_summary, receipt, require
from bench import match

STEPS = ("seed", "prefix", "prefill", "limit")
PLANS = ("pfast", "sfast", "p8fast", "s8fast", "rfast", "srfast")
COUNTS = ("n", "predictions", "audited_predictions", "audited_positions")


def validate_handoff(board):
    """One launch, possibly one retry, and proof for the final offer."""
    offers = [s for s in board if s.startswith("EFI ")]
    require(board.count("BYE") == 1 and board[-2] == "DETACHED", "incomplete switch")
    valid = (["EFI offer 1", "EFI VERIFIED 1"],
             ["EFI offer 1", "EFI VERIFIED 1", "EFI offer 2", "EFI VERIFIED 2"])
    retry = (len(offers) == 4 and offers[0] == "EFI offer 1"
             and re.fullmatch(r"EFI transfer interrupted [A-Za-z]+", offers[1])
             and offers[2:] == ["EFI offer 2", "EFI VERIFIED 2"])
    require(offers in valid or retry, "no verified final offer")
    require(board.index("BYE") < board.index(offers[0]) < board.index(offers[-1])
            < board.index("DETACHED"), "wrong switch order")
    return len(offers) // 2


def image(version, folder):
    def lines(label):
        return (HERE / "logs" / (label + ".log")).read_text().splitlines()
    board = lines("board-" + version)
    candidate = re.fullmatch(r"Q4 candidate ([a-f0-9]{64})", board[0])
    require(candidate, "missing image digest")
    sha = candidate[1]
    require("image " + sha in lines(version + "-verify") and
            "Q4_VM_OK " + sha in lines("boot-" + version) and
            "Q4_SWITCH_VM_OK " + sha in lines("switch-" + version) and
            lines("bochs-" + version).count("PASS") == 2, "image did not pass virtual checks")
    switch = re.fullmatch(r"Q4_SWITCH_OK elapsed_after_bye_s=(\d+\.\d+)", board[-1])
    require(switch, "incomplete switch")
    attempts = validate_handoff(board)
    link = Replay(folder / "check.log")
    check.check(link, batch=version == "g")
    link.end()
    summary = probe_summary(folder / "probes")
    return dict(sha256=sha, offers=attempts, elapsed_after_bye_s=float(switch[1]), probe_hz=summary["hz"],
                transfer=receipt([folder / "transfer.log"]))


def f_stage(root, stage, plans):
    path = root / stage
    rows, meta = paired.collect(Replay(path / "wire.log"), path, stage, plans, replay=True)
    if stage in paired.FINAL:
        checks = json.loads((root / ("ref-" + stage) / "result.json").read_text())
        require(set(checks) == set(paired.FINAL[stage]), "wrong Mac reference cases")
        for r in rows:
            ref = checks[r["case"]]["reference"]
            match(r, ref)
            if r["audit"]:
                require(ref["logits"] == r["stats"]["logits"], "all Mac scores")
    return rows, meta


def seed_ok(item):
    return item["improvement_pct"] >= 2 and item["wins"] >= 3


def adopt_seed(series):
    require(set(series) == {"twice", *paired.FINAL["seed-confirm"]}, "seed coverage")
    return "sfast" if all(seed_ok(s) for s in series.values()) else "pfast"


def adopt_prefix(series):
    require(set(series) == {"twice", *paired.FINAL["prefix-confirm"]}, "template coverage")
    return all(s["improvement_pct"] >= (30 if k == "twice" else 20) for k, s in series.items())


def unique_cases(known, rows, held):
    seen = {tuple(r["input"]) for r in known.values()}
    for key in held:
        r = next(r for r in rows if r["case"] == key and r["audit"])
        require(tuple(r["input"]) not in seen, "repeated held-out question")
        seen.add(tuple(r["input"]))


def run(through):
    e = HERE / "results"
    require(selection.choose(e, e / "tie")["winner"] == PLANS[0], "different control")
    target = batch.prior()
    for x in (e / "confirm/runs.jsonl").read_text().splitlines():
        r = json.loads(x)
        if r["audit"]:
            target[r["case"]] = r
    counts = Counter()
    mac = {}
    stages = {}
    report = dict(images={"f": image("f", F_PREFIX)}, stages=stages, mac=mac)

    def add(label, rows, info, held=()):
        if held:
            unique_cases(target, rows, held)
            for key in held:
                mac[key] = len(next(r["tokens"] for r in rows if r["case"] == key))
        for r in rows:
            if r["case"] in target:
                match(r, target[r["case"]])
            if r["audit"]:
                target[r["case"]] = r
        n = {k: info[k] for k in COUNTS}
        n["detailed"] = sum(r["audit"] for r in rows)
        n["restored_positions"] = sum(r["skipped"] for r in rows)
        stages[label] = n
        counts.update(n)
        report["total"] = dict(counts)
        report["mac_predictions"] = sum(mac.values())

    add("warm-f", *f_stage(F_SEED, "warm", ("pfast",)))
    prepare.check(F_SEED / "prepare")
    seed = {}
    for stage, plans in (("seed", PLANS), ("seed-confirm", PLANS[:2])):
        rows, info = f_stage(F_SEED, stage, plans)
        add(stage, rows, info, paired.FINAL.get(stage))
        for key, data in paired.summarize(rows).items():
            seed[key] = data["comparisons"]["pfast/sfast"]["total_s"]
    mode = adopt_seed(seed)
    report.update(seed=seed, mode=mode)
    if through == "seed":
        return report

    prefix = {}
    for stage in ("prefix", "prefix-confirm"):
        rows, info = f_stage(F_PREFIX, stage, (mode,))
        add(stage, rows, info, paired.FINAL.get(stage))
        for key, data in paired.summarize(rows).items():
            prefix[key] = data["comparisons"]["off/hit"]["first_s"]
    report.update(prefix=prefix, reuse=adopt_prefix(prefix))
    if through == "prefix":
        return report

    report["images"]["g"] = image("g", G)
    add("warm-g", *f_stage(G, "warm", (mode,)))
    prepare.check(G / "prepare")
    rows, info = batch.replay_stage(G / "develop", "develop", mode, None, False)
    add("develop", rows, info)
    selection_g = batch.select(batch.summarize(rows)["twice/off"])
    choice = selection_g["choice"]
    add("edge", *batch.replay_stage(G / "edge", "edge", mode, choice, False))
    rows, info = batch.replay_stage(G / "confirm", "confirm", mode, choice, False)
    batch.validate_reference(rows, G / "ref-confirm/result.json", False)
    add("confirm", rows, info, batch.HELD)
    checks = batch.confirm(batch.summarize(rows), choice)
    passed = selection_g["supported"] and all(all(t.values()) for t in checks.values())
    method = choice if passed else "off"
    report.update(selection=selection_g, criteria=checks, prefill=method)
    if through == "prefill":
        return report

    import context
    root = LIMIT / "limit"
    rows, info = context.collect(Replay(root / "wire.log"), root, mode, method, replay=True)
    context.compare_external(rows, LIMIT / "ref-limit/result.json")
    info.update(audited_positions=info["logical_positions"],
                audited_predictions=info["predictions"])
    add("limit", rows, info, ("ctx2048",))
    return report


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--through", choices=STEPS, default=STEPS[-1])
    print(json.dumps(run(parser.parse_args().through), allow_nan=False, indent=2))
