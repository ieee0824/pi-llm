"""Compute × draft ablation on a separate set, followed by the historical pair."""
import argparse
import csv
import hashlib
import json
from pathlib import Path
import sys

from coding import HERE, WORK, INPUTS, questions

sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-swiglu"))
import gate_board as gate
from gate_board import a, compare25, m, s

CLIENT = "cc0e9cd071c0f4106ff62255b5da67378258094e2e5b9beaf20b61d1c5c2c63d"
STAGES = ("setup", "coding", "history")
BASE = "mix", "ref", "ref"


def prompts(stage):
    if stage == "history":
        return s.prompts(stage)
    assert stage == "coding"
    ids = json.loads(INPUTS.read_text())
    tasks = [(i, q, seq) for i, (q, seq) in enumerate(zip(questions(), ids, strict=True), 1)]
    assert len(tasks) == 8 and all(0 < len(t) <= 4096 - 192 for i, q, t in tasks)
    return tasks, 192, {}


def choose_gate(path):
    with path.open() as f:
        candidates = [r for r in csv.DictReader(f) if r["trial"] == "all" and
                      (r["port"], r["draft"], r["attention"]) == (*s.CONTROL, "ref")]
    assert [r["swiglu"] for r in candidates] == ["ref", "wide"]
    assert all(int(r["continued"]) == 596 and 0 < float(r["decode_s"]) < 3600
               for r in candidates)
    return min(candidates, key=lambda r: float(r["decode_s"]))["swiglu"]


def locks():
    # Read only the three development decisions. Use the same immutable
    # tables on the recorder and during replay, regardless of confirmation.
    port, draft = a.locked(a.STEPS / "board")
    attn = gate.locked(a.HERE / "board")
    glu = choose_gate(gate.HERE / "board/dev/summary.csv")
    return (port, attn, glu), draft


def modes(fast, selected):
    return {name+letter: (p, draft, attn, glu)
            for letter, draft in (("0", m.ONE), ("1", m.OLD), ("K", selected))
            for name, (p, attn, glu) in (("M", BASE), ("F", fast))}


def contrasts(groups, kinds):
    pairs = [("M1", "FK"), ("M0", "F0"), ("M1", "F1"), ("MK", "FK"),
             ("M0", "M1"), ("M1", "MK"), ("M0", "MK"),
             ("F0", "F1"), ("F1", "FK"), ("F0", "FK")]
    for left, right in pairs:
        if kinds[left] in groups and kinds[right] in groups:
            ref, new = groups[kinds[left]], groups[kinds[right]]
            # pairing checks identical prompt, prefix reuse, both logit bit
            # patterns, IDs, output bytes and stopping at each trial.
            rec = compare25.pairing(ref, new)
            full = sum(r["total"] for r in ref) / sum(r["total"] for r in new)
            yield dict(base=left, variant=right, **rec, full=round(full, 6))


def interaction(groups, kinds):
    for t in (1, 2, 0):
        rates = {name: compare25.rate(groups[key], t) for name, key in kinds.items()}
        for left, right in (("0","1"), ("1","K"), ("0","K")):
            slow = rates["M"+right] / rates["M"+left]
            fast = rates["F"+right] / rates["F"+left]
            yield dict(trial=t or "all", start=left, stop=right, M=round(slow, 6),
                       F=round(fast, 6), interaction=round(fast/slow, 6))


def run(cap, stage, kinds):
    keys = list(kinds) if stage == "coding" else ["M1", "FK"]
    groups = a.run(cap, stage, [kinds[key] for key in keys], gate_receipts=gate.receipts,
                   gate_pair=lambda gs: contrasts(gs, kinds), question_set=prompts)
    if stage == "coding":
        cap.table(stage+"/interaction", interaction(groups, kinds))
    for key, values in groups.items():
        assert len(values) == 2 * (8 if stage == "coding" else 12)
        for row in values:
            assert (row["port"], row["draft"], row["attention"], row["swiglu"]) == key
    print(stage, next(contrasts(groups, kinds)), flush=True)


def capture(args, folder):
    root = args.root or (WORK if args.live else HERE) / folder
    exe = gate.WORK / "pillm"
    # The published run used a pinned CLI. A fresh build can be used in a
    # separate directory, but never mixed into that run or silently changed.
    if args.client is not None:
        if not args.live or args.root is None:
            raise ValueError("--client is for --live with an explicit fresh --root")
        exe = args.client.resolve(strict=True)
        digest = hashlib.sha256(exe.read_bytes()).hexdigest() + "\n"
        root.mkdir(parents=True, exist_ok=True)
        marker = root / "client.sha256"
        if not marker.exists():
            if any(root.iterdir()):
                raise ValueError("new client needs an empty directory")
            with marker.open("x", encoding="ascii") as out:
                out.write(digest)
        if marker.read_text(encoding="ascii") != digest:
            raise ValueError("client changed during the measurement")
    elif args.live:
        if (root / "client.sha256").exists():
            raise ValueError("resume this run with the original --client")
        assert hashlib.sha256(exe.read_bytes()).hexdigest() == CLIENT
    return m.Capture(root, args.live, exe=exe, vnni_ok=s.CHECK)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--live", action="store_true")
    parser.add_argument("--until", choices=STAGES, default="history")
    parser.add_argument("--root", type=Path)
    parser.add_argument("--client", type=Path, help="use a new build in a separate live run")
    args = parser.parse_args()
    kinds = modes(*locks())
    cap = capture(args, "board")
    cap.setup()
    cap.table("conditions", (dict(name=k, port=p, draft=d, attention=attn, swiglu=g)
                              for k,(p,d,attn,g) in kinds.items()))
    print("fixed", kinds, flush=True)
    if args.until == "setup":
        return
    for name in STAGES[1:]:
        run(cap, name, kinds)
        if name == args.until:
            return


if __name__ == "__main__":
    main()
