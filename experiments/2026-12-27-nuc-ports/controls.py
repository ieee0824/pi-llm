"""Paired no-counter controls on the same previously seen development prompts."""
import argparse
from contextlib import redirect_stdout, redirect_stderr
from io import StringIO
import json
from pathlib import Path

import compare
import ports_board as b
import replay


def contrasts(winners):
    alternatives = list(dict.fromkeys((winners[b.GUIDE], winners[b.BLOCK])))
    for kernel in (b.BLOCK, b.GUIDE):
        yield "counting", (kernel, "default"), (kernel, "stock")
        for port in alternatives:
            yield "vs-default", (kernel, "default"), (kernel, port)
            yield "kernel", (kernel, "stock"), (kernel, port)
    for port in ("default", "stock", *alternatives):
        yield "guide", (b.BLOCK, port), (b.GUIDE, port)


def run(root, live):
    # Require an intact main experiment, frozen selection and archived-workload replay.
    with redirect_stdout(StringIO()), redirect_stderr(StringIO()):
        replay.board(root, True)
    winners = json.loads((root/"selection.json").read_text())
    folder = root/"control"
    if live:
        folder.mkdir(exist_ok=False)
    data = b.model(folder, "control", live, winners)
    state = b.save(folder/"end.log", [], ["/status", "/vstate", "/microcheck", "/vstate"], live)
    assert b.context(state, 2) == b.context((root/"probe.log").read_text(), 3)
    first, again, check, done = b.events(state)
    assert first == again == f"MODEL {b.MODEL} {b.BLOCK}"
    assert check == b.CHECK and done == "DETACHED"
    replay.verify(folder/"control.csv", b.report, data)
    for name, rows in (("summary", compare.aggregate(data)),
                       ("pairs", compare.pairs(data, False, comparisons=contrasts(winners)))):
        path = folder/(name+".csv")
        buffer = StringIO()
        compare.save(rows, buffer)
        if live:
            with path.open("x") as f:
                f.write(buffer.getvalue())
        assert path.read_text() == buffer.getvalue()
    print("controls verified", replay.summarize(data))
    return data


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    parser.add_argument("--live", action="store_true", help="append a new control directory on the existing link")
    args = parser.parse_args()
    run(args.root, args.live)
