"""Hold drafting, attention and the MLP gate fixed; replace only the matrix kernel."""
import argparse
import json
from pathlib import Path

import business
from business import HERE, WORK
import cross
from cross import a, gate, compare25, s


PORTS = ("mix", "zwordpf", "zword3", "zswap")
PAIRS = ((0, 1), (1, 2), (2, 3), (0, 3))


def prompts(stage):
    assert stage == "matrix"
    ids = json.loads(business.INPUTS.read_text())
    rows = [(q, text, tokens) for q, (text, tokens) in
            enumerate(zip(business.questions(), ids, strict=True), 1)]
    assert len(rows) == 8 and len(set(map(tuple, ids))) == 8
    return rows, 192, {}


def settings():
    (port, attention, activation), draft = cross.locks()
    assert (port, draft, attention, activation) == ("zswap", "3:40:dep-80-70-70", "soft", "wide")
    return [(k, draft, attention, activation) for k in PORTS]


def compare(groups):
    assert list(groups) == settings()
    groups = list(groups.values())
    for i, j in PAIRS:
        old, new = groups[i], groups[j]
        paired = compare25.pairing(old, new)
        before, after = s.summary(old), s.summary(new)
        assert all(before[k] == after[k] for k in
                   ("continued", "output_continued", "proposed", "hits", "passes", "w1", "w2", "w3", "w4"))
        for p, q in zip(old, new, strict=True):
            assert all(p[k] == q[k] for k in
                       ("task", "trial", "groups", "key_visits", "glu_rows", "restored", "glu_restored"))
        yield dict(base=PORTS[i], variant=PORTS[j], **paired,
                   saved_s=round(before["decode_s"] - after["decode_s"], 6),
                   total_ratio=round(before["wall_s"] / after["wall_s"], 6))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--live", action="store_true")
    parser.add_argument("--root", type=Path)
    parser.add_argument("--client", type=Path)
    args = parser.parse_args()
    if not args.root:
        if args.client:
            parser.error("--client requires an explicit fresh --root")
        args.root = (WORK if args.live else HERE) / "board"
    order = settings()
    cap = cross.capture(args, "board")
    cap.setup()
    cap.table("conditions", (dict(port=p, draft=d, attention=attn, swiglu=g)
                              for p, d, attn, g in order))
    groups = a.run(cap, "matrix", order, gate_receipts=gate.receipts,
                   gate_pair=compare, question_set=prompts)
    assert all(len(rows) == 16 for rows in groups.values())
    cap.table("matrix/grades", a.grade(groups[order[0]], business))
    print("T and S", list(compare(groups))[2], flush=True)


if __name__ == "__main__":
    main()
