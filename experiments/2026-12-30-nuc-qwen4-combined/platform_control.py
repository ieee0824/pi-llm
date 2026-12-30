"""Recheck the failed platform comparison on the existing single CPU path."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import combined as c
import diagnose
from q8study import Replay, collect, inputs_for, match, previous, read_rows, require

CASE = "platform"
NUC = "2a47a16f6495c981c8c83dd4054041556d625440ba7a1a002852d735b924245c"
MAC = "65980711f41dc0ca025b95627492d88c2b059287630f1b108ed5c87022902bdc"


def failed_reference(folder, audit):
    require(not (folder/"reference.json").exists() and not (folder/"summary.json").exists(),
            "must keep the failed comparison separate")
    record = json.loads((folder/"reference-failed.json").read_text())
    require(set(record) == {CASE}, "unexpected comparison")
    mac = record[CASE]
    require(all(mac[k] == audit[k] for k in ("input", "revision", "eog", "sha256", "case", "limit"))
            and len(mac["tokens"]) == len(audit["tokens"]) == 128
            and mac["logits"] == MAC and audit["stats"]["logits"] == NUC,
            "different score evidence")
    diff = [(i, a, b) for i, (a, b) in enumerate(zip(audit["tokens"], mac["tokens"], strict=True))
            if a != b]
    require(diff == [(3, [16, 247405, "41b6aae6", "41b4f2e6"], [16, 247405, "41b6b05e", "41b4f521"])],
            "unexpected difference in platform top two")
    return mac


def replay(root, raw=False):
    chosen = c.selected()
    c.evaluate(root, "dedup", chosen, raw=raw)
    folder = root/CASE
    saved = read_rows(folder)
    history = previous()
    inputs = inputs_for(history, (CASE,), c.HELD, None if raw else saved, limit=128)
    rows, meta = collect(Replay(folder/"wire.log"), folder, list(c.schedule(CASE, chosen)),
                         inputs, history, saved=saved, raw=raw, setup=c.mixers.setup, observe=c.observe)
    cases = [r for r in rows if r["case"] == CASE and r["audit"]]
    require(len(cases) == 2 and [(r["mode"], r["method"]) for r in cases] == [chosen, c.BASE],
            "platform controls")
    match(cases[0], cases[1])
    a = cases[1]
    require(len(a["input"]) == 134 and a["limit"] == 128, "diagnostic input")
    return rows, meta, a, failed_reference(folder, a)


def run(root, live=False, raw=False):
    rows, meta, a, mac = replay(root, raw)
    base = diagnose.check_control(root, a, live=live, raw=raw)
    return rows, meta, base, mac


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("--run", action="store_true")
    p.add_argument("--raw", action="store_true")
    args = p.parse_args()
    _, _, row, _ = run(args.root, args.run, args.raw)
    print("Q4_PLATFORM_BASE_OK", len(row["tokens"]), row["stats"]["logits"])
