"""Audit the guide threshold experiment. No network operations without --live."""
import argparse
from contextlib import redirect_stdout
from io import StringIO
import json
from pathlib import Path

import threshold_tasks as tasks
import compare
import four
import ports_board as b
import replay

ORDER = (80, 50, 95, 35, 65)
CANDIDATES = tuple(x for x in ORDER if x < 80)
COUNTS = {"dev":10, "confirm":8, "history":12}
KERNEL = four.K4
FOLDER = "threshold"


def prompts(stage):
    if stage == "confirm":
        questions = tasks.questions()
        ids = json.loads(tasks.INPUTS.read_text())
    else:
        key = {"dev":"dev", "history":"confirm"}[stage]
        questions = b.preflight.questions(key)
        ids = json.loads((b.PREV/"inputs.json").read_text())[key]
    assert len(ids) == len(set(map(tuple, ids))) == COUNTS[stage]
    return [(i, q, seq) for i,(q,seq) in enumerate(zip(questions,ids,strict=True), 1)]


def schedule(stage, choice):
    if stage == "dev":
        assert choice is None
        order = ORDER
    else:
        assert choice in CANDIDATES and stage in ("confirm", "history")
        order = (0, 80, choice) if stage == "confirm" else (80, choice)
    for trial, values in enumerate((order, order[::-1]), 1):
        for percent in values:
            yield trial, percent


def case(percent):
    if percent == 0:
        return b.UNFUSED, "plain"
    assert percent in ORDER
    return KERNEL, f"mix@1:{percent}"


def phase(folder, live, stage, choice=None):
    questions = prompts(stage)
    limit = 128 if stage == "dev" else 192
    rows, refs, work = [], {}, {}
    if stage != "confirm":
        name = "A" if stage == "dev" else "A1"
        old = list(b.frames((b.PREV/f"board/{name}.log").read_text()))
        assert len(old) == len(questions)
    for trial, percent in schedule(stage, choice):
        qs = questions if trial == 1 else questions[::-1]
        kernel, label = case(percent)
        args = ["--kernel", kernel, "--reuse", "--code", "--timing", "--length", str(limit)]
        if percent:
            args += ["--port", "mix", "--draft", f"1:{percent}"]
        cmds = ["/status"]
        for _, q, _ in qs:
            cmds += ["/ask "+json.dumps(q,ensure_ascii=False), "/stats", "/avx", "/pool", "/ports"]
        path = folder/f"{stage}-{trial}-{percent or 'plain'}.log"
        raw = b.save(path, args, cmds, live)
        data = b.session(raw, kernel, "mix" if percent else "plain", qs, limit,
                         trial, draft_percent=percent)
        for r, frame in zip(data, b.frames(raw), strict=True):
            i = r["task"]
            if stage != "confirm":
                assert frame == old[i-1], (path, i, "archived prediction mismatch")
            assert refs.setdefault(i, frame) == frame, (path, i, "changed predictions")
            key = (percent, i)
            counts = (r["proposed"], r["hits"])
            assert work.setdefault(key, counts) == counts, (path, i, "proposal count changed")
            # Port labels in these CSVs include the independently verified DRAFT.
            rows.append(dict(r, port=label))
        print(path.stem, "pps, first, total", *(f"{x:.4f}" for x in b.summary(data)), flush=True)
    assert len(refs) == len(questions)
    path = folder/(stage+".csv")
    if live:
        with path.open("x") as out:
            b.report(rows, out)
    replay.verify(path, b.report, rows)
    return rows


def choose(dev):
    assert list(compare.conditions(dev)) == [case(v) for v in ORDER]
    return max(CANDIDATES, key=lambda v: b.speed(dev, *case(v)))


def comparisons(stage, rows, choice, *, taskwise=False):
    alternatives = [x for x in ORDER if x != 80] if stage == "dev" else [choice]
    # Changing the threshold changes the number of verified positions. Match
    # inputs and predictions, allowing different proposal counts and row counts.
    contrasts = [("guide", case(80), case(v)) for v in alternatives]
    for pair in compare.pairs(rows, stage != "dev", history=stage == "history",
                              comparisons=contrasts, task_count=COUNTS[stage], taskwise=taskwise):
        if stage == "confirm" and not taskwise:
            pair["decision"] = verdict(rows, choice)
        yield dict(stage=stage, **pair)


def verdict(hold, choice):
    return b.judge(*(b.speed(hold, *case(choice), t)/b.speed(hold, *case(80), t)
                     for t in (1,2,0)))


def run(root, live=False):
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    folder = root/FOLDER
    if live:
        with redirect_stdout(StringIO()):
            four.run(root)
        folder.mkdir(exist_ok=False)
    four.check_context(root, live, "start", subdir=FOLDER)
    dev = phase(folder, live, "dev")
    choice = choose(dev)
    path = folder/"selection.json"
    selection = {"kernel":KERNEL, "port":"mix", "draft":f"1:{choice}"}
    if live:
        with path.open("x") as out:
            json.dump(selection, out, indent=2)
            out.write("\n")
    assert json.loads(path.read_text()) == selection
    print("selected on original development tasks only", selection, flush=True)
    hold = phase(folder, live, "confirm", choice)
    decision = verdict(hold, choice)
    print("decision", decision, flush=True)
    stages = [("dev",dev), ("confirm",hold)]
    if decision == "supported":
        stages.append(("history",phase(folder,live,"history",choice)))
    else:
        assert not any(folder.glob("history*"))
    four.check_context(root, live, "end", subdir=FOLDER)
    four.store(folder, "summary", compare.generate(stages,"summary",root), live)
    for name in ("pairs","tasks"):
        tab = (r for stage, rows in stages for r in
               comparisons(stage, rows, choice, taskwise=name=="tasks"))
        four.store(folder, name, tab, live)
    four.store(folder, "quality", b.grades(hold,tasks), live)
    for stage, rows in stages:
        print(stage, "verified", replay.summarize(rows))
    return stages


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", type=Path)
    parser.add_argument("--live", action="store_true", help="one test on the existing NUC link after the 4-worker run")
    args = parser.parse_args()
    run(args.root, args.live)
