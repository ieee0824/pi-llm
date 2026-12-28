"""Compare kernels under both SMT siblings. Offline unless --live is explicit."""
import argparse
from contextlib import redirect_stdout
from io import StringIO
import json
from pathlib import Path

import compare
import four_tasks as tasks
import ports_board as b
import repeat_hot
import replay

K3, K4 = b.KERNEL["B"], b.KERNEL["C"]


def schedule(challenger=None):
    if challenger is None:
        cases = [(K4, p) for p in b.PORTS]
    else:
        assert challenger in b.PORTS and challenger not in ("stock", "mix")
        cases = [(b.UNFUSED, "plain"), (K3, "stock"), (K4, "stock"),
                 (K4, "mix"), (K3, "mix"), (K3, challenger), (K4, challenger)]
    for trial, order in enumerate((cases, cases[::-1]), 1):
        for k, p in order:
            yield trial, k, p


def select(development):
    assert list(compare.conditions(development)) == [(K4, p) for p in b.PORTS]
    candidates = [p for p in b.PORTS if p not in ("stock", "mix")]
    return max(candidates, key=lambda p: b.speed(development, K4, p))


def questions():
    ids = json.loads(tasks.INPUTS.read_text())
    assert len(ids) == len(set(map(tuple, ids))) == 8
    return [(i, q, seq) for i, (q, seq) in enumerate(zip(tasks.questions(), ids, strict=True), 1)]


def contrasts(challenger=None):
    if challenger is None:
        for port in b.PORTS[1:]:
            yield "kernel", (K4, "stock"), (K4, port)
        for name, x, y in compare.KERNEL_PAIRS:
            yield name, (K4, x), (K4, y)
    else:
        for k in (K3, K4):
            for x, y in (("stock", "mix"), ("mix", challenger), ("stock", challenger)):
                yield "kernel", (k, x), (k, y)
        for p in ("stock", "mix", challenger):
            yield "BSP", (K3, p), (K4, p)


def pairs(dev, hold, challenger, *, taskwise=False):
    for stage, rows, choice in (("dev", dev, None), ("confirm", hold, challenger)):
        for row in compare.pairs(rows, choice is not None, comparisons=contrasts(choice), taskwise=taskwise):
            yield dict(stage=stage, **row)


def interaction(hold, challenger):
    for trial in (1, 2, 0):
        def gain(p):
            return b.speed(hold, K4, p, trial) / b.speed(hold, K3, p, trial)
        base = gain("stock")
        for port in ("mix", challenger):
            other = gain(port)
            yield dict(trial=trial or "all", port=port, stock_4_over_3=round(base, 6),
                       variant_4_over_3=round(other, 6), interaction=round(other/base, 6))


def check_context(root, live, phase, *, subdir="four"):
    assert phase in ("start", "end")
    cmds = ["/status", "/vstate", "/poolcheck", "/vstate"]
    if phase == "end":
        cmds += ["/microcheck", "/vstate"]
    text = b.save(root/subdir/(phase+".log"), [], cmds, live)
    initial = b.context((root/"probe.log").read_text(), 3)
    assert initial[2] and b.context(text, cmds.count("/vstate")) == initial
    model, again, *rest = b.events(text)
    assert model == again and model.startswith(f"MODEL {b.MODEL} ")
    assert rest == ["POOL OK"] + ([b.CHECK] if phase == "end" else []) + ["DETACHED"]


def store(folder, name, rows, live):
    path = folder/(name+".csv")
    out = StringIO()
    compare.save(rows, out)
    if live:
        with path.open("x") as stream:
            stream.write(out.getvalue())
    assert path.read_bytes() == out.getvalue().encode(), f"{name}: stale table"


def run(root, live=False):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    folder = root/"four"
    if live:
        with redirect_stdout(StringIO()):
            repeat_hot.collect(root, False)
        folder.mkdir(exist_ok=False)
    check_context(root, live, "start")
    previous = list(b.frames((b.PREV/"board/A.log").read_text()))
    dev = b.series(folder, "dev", live, b.prompts("dev"), 128, schedule(), previous)
    replay.verify(folder/"dev.csv", b.report, dev)
    challenger = select(dev)
    path = folder/"selection.json"
    if live:
        with path.open("x") as f:
            json.dump({K4: challenger}, f, indent=2)
            f.write("\n")
    assert json.loads(path.read_text()) == {K4: challenger}
    print("selected using 4-worker development only", challenger, flush=True)
    hold = b.series(folder, "confirm", live, questions(), 192, schedule(challenger))
    replay.verify(folder/"confirm.csv", b.report, hold)
    check_context(root, live, "end")
    stages = [("dev", dev), ("confirm", hold)]
    store(folder, "summary", compare.generate(stages, "summary", root), live)
    store(folder, "pairs", pairs(dev, hold, challenger), live)
    store(folder, "tasks", pairs(dev, hold, challenger, taskwise=True), live)
    store(folder, "interaction", interaction(hold, challenger), live)
    store(folder, "quality", b.grades(hold, tasks), live)
    print("4-worker exploration verified", replay.summarize(dev))
    print("matched 3- vs 4-worker test verified", replay.summarize(hold))
    return dev, hold


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    parser.add_argument("--live", action="store_true", help="one new experiment on the existing link")
    args = parser.parse_args()
    run(args.root, args.live)
