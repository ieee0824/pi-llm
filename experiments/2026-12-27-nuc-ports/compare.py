"""Offline comparison of matched tasks. Recheck raw logs before any ratios."""
import argparse
from contextlib import redirect_stdout
import csv
from pathlib import Path
from statistics import median
import sys

from audit_ports import BODY, HEAD, BLOCK, GUIDE, KERNEL, UNFUSED, PORTS
import ports_board as board
import projection


KERNEL_PAIRS = [("H1", "direct", "gpr"), ("H2", "pipe", "shuffle"),
                ("H3", "direct", "pipe"), ("H4", "pipe", "fold"),
                ("byte-split", "pipe", "split"), ("single-position", "mix", "split1"),
                ("four-position", "fold", "mix")]


def conditions(rows):
    return dict.fromkeys((r["kernel"], r["port"]) for r in rows)


def subset(rows, case, trial=0):
    group = [r for r in rows if (r["kernel"], r["port"]) == case and trial in (0, r["trial"])]
    assert group
    return group


def totals(rows):
    def count(field):
        return sum(r[field] for r in rows)
    first = [r["first"] for r in rows]
    response = [r["total"] for r in rows]
    n = count("n") - len(rows)
    two = count("proposed")
    one = n - two - count("hits")
    seconds = count("decode")
    size = (one+two)*(BODY+HEAD)*160
    assert one >= 0 and seconds > 0
    return dict(answers=len(rows), continued=n, decode_s=round(seconds, 6),
                pps=round(n/seconds, 6), pps_excluding_eos=round((n-count("eos"))/seconds, 6),
                first_median_s=round(median(first), 6),
                total_median_s=round(median(response), 6), min_total_s=min(response),
                max_total_s=max(response), response_s=round(sum(response), 6),
                inputs=count("inputs"), reused=count("reuse"), proposed=two,
                hits=count("hits"), single_passes=one, double_passes=two,
                logical_GBs=round(size/seconds/1e9, 5), jobs=count("jobs"),
                overlap=count("overlap"), restores=count("entered"),
                bsp_rows=sum(r["lanes"][-1] for r in rows), rows=count("rows"))


def aggregate(rows):
    for case in conditions(rows):
        for trial in (1, 2, 0):
            yield dict(kernel=case[0], port=case[1], trial=trial or "all",
                       **totals(subset(rows, case, trial)))


def contrasts(rows, confirm):
    # A -> B changes both the layout and work dispatch. Only matched
    # eight-row comparisons are labeled as individual kernel changes.
    choices = list(conditions(rows))
    assert choices[0] == (UNFUSED, "plain")
    yield "layout+dispatch", choices[0], (BLOCK,"stock")
    for k in (BLOCK, GUIDE):
        for case in choices:
            if case[0] == k and case[1] != "stock":
                yield "kernel", (k,"stock"), case
        if not confirm:
            for title, old, new in KERNEL_PAIRS:
                yield title, (k,old), (k,new)
    for p in PORTS:
        if (GUIDE,p) in choices and (BLOCK,p) in choices:
            yield "guide", (BLOCK,p), (GUIDE,p)
    for k,p in choices:
        if k == KERNEL["C"]:
            yield "persistent-APs", (GUIDE,p), (KERNEL["B"],p)
            yield "BSP", (KERNEL["B"],p), (KERNEL["C"],p)


def pairs(rows, confirm, *, history=False, comparisons=None, taskwise=False, task_count=None):
    if comparisons is None:
        comparisons = contrasts(rows, confirm)
    for title, left, right in comparisons:
        def indexed(case):
            sample = subset(rows, case)
            index = {(r["trial"], r["task"]):r for r in sample}
            expected = task_count if task_count is not None else (12 if history else 8 if confirm else 4)
            assert len(index) == len(sample) == 2*expected
            return index
        a, b = indexed(left), indexed(right)
        assert a.keys() == b.keys()
        tasks = sorted(set(q for t, q in a))
        assert len(tasks) == len(a)//2
        for key in a:
            for col in ("digest", "inputs", "reuse", "n"):
                assert a[key][col] == b[key][col]
            if title != "guide":
                for col in ("proposed", "hits", "rows"):
                    assert a[key][col] == b[key][col]
        # Equal numbers of predictions per pair imply speedup = time_A/time_B.
        def ratio(col="decode", trial=0, only=None, omit=None):
            keep = [key for key in a if trial in (0, key[0]) and only in (None, key[1]) and key[1] != omit]
            return sum(a[h][col] for h in keep) / sum(b[h][col] for h in keep)
        qs = [ratio(only=q) for q in tasks]
        if taskwise:
            for q, pooled in zip(tasks, qs, strict=True):
                steps = sum(a[t,q]["n"]-1 for t in (1,2))
                yield dict(contrast=title, baseline=" ".join(left), candidate=" ".join(right),
                           task=q, continued=steps, round1=round(ratio(trial=1,only=q),6),
                           round2=round(ratio(trial=2,only=q),6), pooled=round(pooled,6),
                           first_ratio=round(ratio("first",only=q),6),
                           total_ratio=round(ratio("total",only=q),6))
            continue
        drop = [ratio(omit=q) for q in tasks]
        first, second, gain = ratio(trial=1), ratio(trial=2), ratio()
        decision = "exploratory"
        if confirm and not history and title == "kernel":
            decision = board.judge(first, second, gain)
        stats = dict(round1=first, round2=second, pooled=gain, task_min=min(qs),
                     task_median=median(qs), task_max=max(qs), omit_min=min(drop),
                     omit_max=max(drop), first_ratio=ratio("first"), total_ratio=ratio("total"))
        yield dict(contrast=title, baseline=" ".join(left), candidate=" ".join(right),
                   decision=decision, tasks=len(qs), faster=sum(x>1 for x in qs),
                   **{k:round(v, 6) for k,v in stats.items()})


def diagnostics(rows, folder):
    """Match inner-loop estimates and single-worker tests to measured widths."""
    def costs(name, column):
        # The physical confirmation used the second firmware's linked layout.
        path = board.HERE/"revb"/(name+".csv")
        with path.open() as f:
            return {r["name"]: float(r[column]) for r in csv.DictReader(f)}
    def column(table):
        header = next(table)
        for row in table:
            yield dict(zip(header, row, strict=True))
    mca = costs("summary","cycles")
    uica = costs("uica","predicted")
    data, modes = board.micro.load((folder/"micro.log").read_text(), False)
    assert modes == board.micro.LATEST
    read = None
    # The firmware can legitimately withhold a physical topology.
    if (folder/"smt.log").exists():
        trace = (folder/"smt.log").read_text()
        for r in column(board.contention.table(trace, False)):
            if (r["mode"], r["size"], r["group"]) == ("read", "stream", "all"):
                read = r["logical_GB_per_s"]
        assert read and read > 0
    for k, p in conditions(rows):
        if k not in (BLOCK, GUIDE):
            continue
        runs = subset(rows, (k, p))
        base = totals(subset(rows, (k, "stock")))
        stats = totals(runs)
        one, two = stats["single_passes"], stats["double_passes"]
        assert (one, two) == (base["single_passes"], base["double_passes"])
        # Cross-check the inferred decode work against actual panel counts:
        # prefill covers fresh input and one single-position output head.
        fresh = [r["inputs"]-r["reuse"] for r in runs]
        n1 = sum(r["n1"] for r in runs)-len(runs)*HEAD-BODY*sum(i%2 for i in fresh)
        n2 = sum(r["n2"] for r in runs)-BODY*sum(i//2%2 for i in fresh)
        assert (n1, n2) == (one*(BODY+HEAD), two*(BODY+HEAD))
        def gain(cost):
            def weighted(port):
                return one*cost(port, 1) + two*cost(port, 2)
            return round(weighted("stock")/weighted(p), 6)
        ratios = dict(mca=gain(lambda v,n: mca[projection.loop(v,n)]),
                      uica=gain(lambda v,n: uica[projection.loop(v,n)]))
        for size in board.micro.SETS:
            ratios[size] = gain(lambda v,n: median(data[v,n,size]))
        yield dict(kernel=k, port=p, single=one, double=two, **ratios,
                   measured=round(base["decode_s"]/stats["decode_s"],6),
                   pps=stats["pps"], pps_excluding_eos=stats["pps_excluding_eos"],
                   logical_GBs=stats["logical_GBs"], read_GBs=read,
                   logical_over_read=round(stats["logical_GBs"]/read,6) if read else None)


def save(rows, f):
    writer = None
    for row in rows:
        if writer is None:
            writer = csv.DictWriter(f, fieldnames=list(row), lineterminator="\n")
            writer.writeheader()
        writer.writerow(row)
    assert writer


def generate(stages, table, folder):
    for stage, rows in stages:
        if table == "diagnostics":
            data = diagnostics(rows, folder)
        elif table == "summary":
            data = aggregate(rows)
        else:
            assert table in ("pairs", "tasks")
            data = pairs(rows, stage!="dev", history=stage=="history", taskwise=table=="tasks")
        for row in data:
            yield dict(stage=stage, **row)


if __name__ == "__main__":
    if not __debug__:
        raise RuntimeError("assertions must be enabled")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("folder", type=Path)
    parser.add_argument("table", choices=["summary","pairs","tasks","diagnostics","quality"])
    parser.add_argument("--history", action="store_true", help="only the earlier 12 tasks")
    args = parser.parse_args()
    if args.history and args.table=="quality":
        parser.error("quality applies only to the eight new tasks")
    with redirect_stdout(sys.stderr):
        if args.history:
            stages = [("history", board.history(args.folder))]
        else:
            dev, hold = board.run(args.folder)
            stages = [("dev", dev), ("confirm", hold)]
    if args.table=="quality":
        save(board.grades(hold),sys.stdout)
    else:
        save(generate(stages, args.table, args.folder), sys.stdout)
