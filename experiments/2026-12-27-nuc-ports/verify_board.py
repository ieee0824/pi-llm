"""One offline check of the archived real-NUC traces. No weights or tools required."""
from contextlib import redirect_stderr, redirect_stdout
from io import StringIO
import json
import sys

from audit_ports import BSP, HERE, PREV
import board as pool
import compare
import controls
import four
import ports_board as b
import repeat_hot
import replay

sys.path.insert(0, str(HERE.parent/"2026-12-28-nuc-guide-threshold"))
import threshold
import cost


def counts(name, rows):
    # Never average speeds or answer grades over these heterogeneous inputs.
    four_way = [r for r in rows if r["mode"] == "C"]
    return dict(phase=name, prompts=len({r["digest"] for r in rows}),
                **replay.summarize(rows), pool4_jobs=sum(r["jobs"] for r in four_way),
                pool4_overlap=sum(r["overlap"] for r in four_way),
                pool4_rows=sum(r["rows"] for r in four_way))


def verify_pool():
    text = StringIO()
    with redirect_stdout(text):
        results = pool.measure(BSP/"board")
    assert text.getvalue() == (BSP/"board/results.txt").read_text()
    return results


def verify_terminal(root, text):
    """One normal-CLI reconnect after the measurements. Excluded from rates."""
    assert b.context(text, 4) == b.context((root/"probe.log").read_text(), 3)
    checks = {"POOL OK", b.CHECK}
    events = list(b.events(text))
    assert events[6:8] == ["POOL OK", b.CHECK]
    assert sum(e in checks for e in events) == 2
    session = "\n".join(l for l in text.splitlines() if l.removeprefix("> ") not in checks)
    task = b.prompts("confirm")[5]
    answer, = b.session(session, b.KERNEL["C"], "mix", [task], 192, 1)
    previous = (root/f"confirm-1-{b.UNFUSED}-plain.log").read_text()
    assert list(b.frames(text)) == [list(b.frames(previous))[5]]
    assert answer["eos"] and answer["jobs"] == answer["overlap"]
    return answer


def combine(phases, inputs):
    same, all_rows = {}, []
    for name, group, rows in phases:
        assert {r["task"] for r in rows} <= inputs[group].keys()
        for r in rows:
            ids = tuple(inputs[group][r["task"]])
            assert len(ids) == r["inputs"]
            assert same.setdefault(ids,r["digest"]) == r["digest"], (name,r["task"])
        yield counts(name, rows)
        all_rows.extend(rows)
    assert len(same) == sum(map(len,inputs.values())) == len(set(same.values()))
    yield counts("all", all_rows)


def table():
    root = HERE/"board"
    with redirect_stdout(StringIO()), redirect_stderr(StringIO()):
        replay.pilot(HERE/"pilot")
        # controls.run also rechecks the main logs, all timing tables,
        # the frozen selection, micro/SMT runs and the 12-question replay.
        control = controls.run(root, False)
        repeat_hot.collect(root, False)
        dev, hold = b.run(root)
        previous = b.history(root)
        pooled = verify_pool()
        search, cross = four.run(root)
        extra = threshold.run(root)
        for mode in ("fits", "estimates"):
            replay.verify(root/threshold.FOLDER/(mode+".csv"), compare.save, cost.tables(extra,mode))
        verify_terminal(root, (HERE/"revb/terminal-smoke.log").read_text())
    phases = [("dev","dev",dev), ("confirm","confirm",hold), ("bsp","bsp",pooled),
              ("history","history",previous), ("control","dev",control),
              ("four-dev","dev",search), ("four-confirm","four",cross)]
    phases += [("threshold-"+stage, "threshold" if stage=="confirm" else stage, rows)
               for stage,rows in extra]
    old = json.loads((PREV/"inputs.json").read_text())
    inputs = {"dev":old["dev"], "history":old["confirm"]}
    for name, path in [("confirm",HERE/"inputs.json"), ("bsp",BSP/"inputs.json"),
                       ("four",four.tasks.INPUTS), ("threshold",threshold.tasks.INPUTS)]:
        inputs[name] = json.loads(path.read_text())
    numbered = {k:dict(enumerate(v,1)) for k,v in inputs.items()}
    yield from combine(phases, numbered)


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    compare.save(list(table()),sys.stdout)
