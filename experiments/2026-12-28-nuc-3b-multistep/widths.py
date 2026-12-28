"""Measure verification widths 1..4 on the old firmware, independent of new heads."""
from pathlib import Path
import argparse
import json
import sys
import arrivals

HERE = Path(__file__).resolve().parent
PREV = HERE.parent / "2026-12-28-nuc-3b-25"
WORK = HERE.parents[1] / "build/nuc/multistep"
sys.path.insert(0, str(PREV))
import measure as m
import baseline
from measure import K4, ONE, OLD, b

PORT = "zwordpf"
OPTIONS = [ONE, OLD, "2:80", "3:80"]
WIDTHS = ["w1", "w2", "w3", "w4"]


def parse(text, qs, ref, trial, draft, kernel=K4, port=PORT, state=True):
    if state:
        assert b.context(text, 2) == m.BASE_STATE
    it = iter(b.events(text))
    model = f"MODEL {b.MODEL} {kernel}"
    for expected in ("REUSE 1", "KERNEL " + kernel, "PORT " + port,
                     "DRAFT " + draft.replace(":", " "), model, model):
        assert next(it) == expected
    depth = 0 if draft == ONE else int(draft.split(":")[0])
    prev = []
    rows = []
    for (task, _, ids), frame in zip(qs, b.frames(text), strict=True):
        assert ref[task] == frame, (trial, draft, task)
        r = m.audit.read_answer(it, "C", task, ids, prev, 128)
        prev = ids
        tag, name, *panels = next(it).split()
        assert (tag, name) == ("PORTS", port)
        c = baseline.widths(r, list(map(int, panels)), depth)
        rows.append(dict(r, trial=trial, draft=draft, **c))
    assert list(it) == ["DETACHED"]
    return rows


def totals(rows):
    for trial in (1, 2, 0):
        costs = []
        for i, draft in enumerate(OPTIONS):
            g = [r for r in rows if r["draft"] == draft and (not trial or r["trial"] == trial)]
            assert len(g) == (4 if trial else 8)
            def total(k):
                return sum(r[k] for r in g)
            counts = [total(k) for k in WIDTHS]
            n, secs = total("n") - len(g), total("decode")
            assert n == sum(counts) + total("hits")
            assert counts[i] and not any(counts[i+1:])
            rest = secs - sum(c*v for c, v in zip(counts[:i], costs, strict=True))
            costs.append(rest / counts[i])
            yield dict(trial=trial or "all", draft=draft, continued=n, proposed=total("proposed"),
                       hits=total("hits"), **dict(zip(WIDTHS, counts)),
                       seconds=round(secs, 6), pps=round(n/secs, 6),
                       output_ps=round((n-total("eos"))/secs, 6),
                       width=i+1, estimated_ms=round(1000*costs[-1], 6))


def collect(session):
    tasks, limit, ref = m.question_set("kernels")
    rows = []
    seen = {}
    events = []
    dev=m.decisions.load()
    prompts={i:ids for i,_,ids in tasks}
    for trial, direction in enumerate([1, -1], 1):
        qs = tasks[::direction]
        for draft in OPTIONS[::direction]:
            args = ["--kernel", K4, "--port", PORT, "--reuse", "--timing", "--draft", draft,
                    "--code", "--length", str(limit)]
            cmds = ["/status", "/vstate"]
            for _, q, _ in qs:
                cmds += ["/ask " + json.dumps(q, ensure_ascii=False), "/stats", "/avx",
                         "/pool", "/ports"]
            cmds += ["/vstate"]
            name = f"{trial}-" + draft.replace(":", "-")
            path = session.root/(name+".log")
            if session.live and not path.exists():
                arrivals.capture(session.exe,path,args,cmds)
            text = session.query(name, args, cmds)
            answers = parse(text, qs, ref, trial, draft)
            events.extend(arrivals.groups(prompts,dev,answers,path.with_suffix(".times"),limit))
            for r in answers:
                key = r["task"], draft
                value = tuple(r[k] for k in [*WIDTHS, "proposed", "hits", "digest"])
                assert seen.setdefault(key, value) == value
            print(trial, draft, round(b.summary(answers)[0], 5), flush=True)
            rows.extend(answers)
    session.table("answers", ({k: v for k, v in r.items() if k not in ("output", "lanes")}
                              for r in rows))
    table = list(totals(rows))
    session.table("fits", table)
    session.table("bursts", events)
    session.table("direct", arrivals.stats(events))
    print(m.csv_text(table), end="")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--live", action="store_true")
    parser.add_argument("--root", type=Path)
    a = parser.parse_args()
    collect(m.Capture(a.root or (WORK if a.live else HERE)/"widths", a.live))
