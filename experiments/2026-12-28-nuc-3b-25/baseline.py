"""Replay the existing four-worker firmware's longer copy trials, or capture with --live."""
import argparse
import csv
import io
import json
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
PORTS = HERE.parent / "2026-12-27-nuc-ports"
sys.path.insert(0, str(PORTS))
import ports_board as b
import audit_ports as audit

K4 = b.KERNEL["C"]
OUT = HERE / "baseline"
CACHE = ROOT / "build/nuc/25/baseline"
COLUMNS = ("trial", "limit", "task", "inputs", "reuse", "n", "first", "decode", "total",
           "eos", "proposed", "hits", "w1", "w2", "w3", "w4", "jobs", "entered", "digest")


def widths(r, panels, depth):
    # Subtract the prompt (batches of 16), and the head predicting the first token.
    # A 3-position verify uses one double and one single panel per group.
    m = r["inputs"] - r["reuse"]
    pre = [m % 2 * audit.BODY + audit.HEAD, m//2 % 2 * audit.BODY, m//4 * audit.BODY]
    unit = audit.BODY + audit.HEAD
    a, c, d = ((v-u)//unit for u, v in zip(pre, panels, strict=True))
    assert [u+v*unit for u,v in zip(pre, (a,c,d))] == panels
    triples = a + c + d - (r["n"]-1-r["hits"])
    w = (a-triples, c-triples, triples, d)
    assert min(w) >= 0 and not any(w[1+depth:]), (w, depth)
    assert sum(i*k for i,k in enumerate(w)) == r["proposed"]
    assert sum(w) + r["hits"] == r["n"]-1
    return dict(zip(("w1","w2","w3","w4"),w))


def session(text, questions, reference, trial, depth):
    it = iter(b.events(text))
    model = f"MODEL {b.MODEL} {K4}"
    for event in ("REUSE 1","KERNEL "+K4, "PORT mix", f"DRAFT {depth} 80", model, model):
        assert next(it) == event, event
    prev = []
    rows = []
    for (i, _, ids), frame in zip(questions, b.frames(text), strict=True):
        assert frame == reference[i-1], (i, "output differs")
        r = audit.read_answer(it, "C", i, ids, prev, 128)
        prev = ids
        label, name, *values = next(it).split()
        assert (label, name) == ("PORTS", "mix")
        rows.append(dict(r, trial=trial, limit=depth, **widths(r, list(map(int,values)),depth)))
    assert list(it) == ["DETACHED"]
    return rows


def collect(live=False):
    probe = (OUT/"probe.log").read_text()
    assert b.context(probe,2) == b.context((PORTS/"board/probe.log").read_text(),3)
    assert list(b.events(probe)) == [f"MODEL {b.MODEL} {K4}", "POOL OK", "DETACHED"]
    ref = list(b.frames((b.PREV/"board/A.log").read_text()))
    qs = b.prompts("dev")
    assert tuple(i for i,_,_ in qs) == (1,2,5,6) and len(ref)==10
    out = []
    seen = {}
    for trial, order in enumerate([(1,2,3), (3,2,1)],1):
        questions = qs if trial == 1 else qs[::-1]
        for depth in order:
            path = OUT/f"copy-{trial}-{depth}.log"
            if live and not path.exists():
                args = ["--kernel",K4,"--port","mix","--draft",f"{depth}:80","--reuse",
                        "--code","--timing","--length","128"]
                cmds = ["/status"]
                for _, q, _ in questions:
                    cmds += ["/ask "+json.dumps(q,ensure_ascii=False),"/stats","/avx","/pool","/ports"]
                scratch = CACHE/path.name
                b.capture(scratch,args,cmds,executable=ROOT/"build/pillm",timeout="3m")
                with path.open("xb") as f:
                    f.write(scratch.read_bytes())
            rows = session(path.read_text(),questions,ref,trial,depth)
            for row in rows:
                key = depth,row["task"]
                cost = tuple(row[k] for k in ("w1","w2","w3","w4","hits","proposed"))
                assert seen.setdefault(key,cost) == cost
            out.extend(rows)
            print(path.name, "%.4f" % b.summary(rows)[0], flush=True)
    return out


def record(path, cols, rows, live):
    s = io.StringIO()
    w = csv.DictWriter(s, cols, extrasaction="ignore", lineterminator="\n")
    w.writeheader()
    w.writerows(rows)
    if live and not path.exists():
        with path.open("x") as f:
            f.write(s.getvalue())
    assert s.getvalue() == path.read_text(), path.name


def main(live):
    if not __debug__:
        raise RuntimeError("enable assertions")
    rows = collect(live)
    record(OUT/"answers.csv", COLUMNS, rows, live)
    metrics = []
    for n in [1,2,3]:
        group = [r for r in rows if r["limit"]==n]
        a = lambda key:sum(r[key] for r in group)
        count = a("n")-len(group)
        x = dict(limit=n, continued=count, decode=round(a("decode"),6),
                 pps=round(count/a("decode"),6), first=round(median(r["first"] for r in group),6),
                 **{k:a(k) for k in ("proposed","hits","w1","w2","w3","w4")})
        print(x)
        metrics.append(x)
    record(OUT/"rates.csv",tuple(metrics[0]),metrics,live)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--live",action="store_true")
    main(p.parse_args().live)
