"""Time one synthetic series on an idle resident NUC. Defaults to offline checks."""
import argparse
from datetime import datetime
import hashlib
from pathlib import Path
import secrets
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-input"))
from bench_input import (COUNT, METHOD, PLAN, STATE, SUFFIX, bench, client, common,
                         digest, ready, require, save, terminal, trace, valid_question,
                         validate)
from board import timing, vocab
import channel

GUIDE = "be8886a4390e68d07c6408b29efaa7d31a74482604dec86bb3d4b501cde79c32"
LENGTHS = (512, 2304, 4096, 8192)


def raw(s):
    return list(map(int, vocab("raw", s.encode()).split()))


def fixtures(case, path):
    require(hashlib.sha256(path.read_bytes()).hexdigest() == GUIDE, "need the pinned tool list")
    pre = path.read_text() + "\nuser: "
    if case == "boundary":
        labels = ", ".join(f"K{i*73%997}" for i in range(310))
        head = terminal.encode_question(pre + "Ignore these labels.\n" + labels, 1)
        tail = raw("\nReturn only the number 42.") + SUFFIX
        a = head[:1028-len(tail)] + tail
        b = a[:1009] + raw(" X") + a[1009:]
        require(len(a) == 1028 and len(b) == 1029 and common(a, b) >= 1008, "one ID")
        for i in (1, 2):
            for label in "ACABBCC":
                ids = a if label == "A" else b
                yield label, i, ids, 1023 if label == "C" else 1024, len(ids)-len(SUFFIX)
        return

    if case == "inventory":
        rows = [f"item{i%31},store{i%11},{(i*107)%121-55}" for i in range(1100)]
        task = ("Implement a Python function inventory(records) returning a dictionary "
                "mapping store to a sorted list of (item, total) pairs with positive stock. "
                "Each record is (item, store, delta). Negative changes are allowed.")
    else:
        rows = [f"room{i%29},{(i*31)%1000},{(i*31)%1000+i%39+1}" for i in range(1100)]
        task = ("Implement a Python function calendar(records) that finds overlapping meetings "
                "in each room. Records are (room, start, end) and ends are exclusive. "
                "Return every conflicting pair of original indices in sorted order.")
    body = terminal.encode_question(pre + "Examples of records, last line may be truncated.\n"
                                    + "\n".join(rows), 1)[:-len(SUFFIX)]
    goal = raw("\nEnd of examples. " + task + " Include docstrings, type annotations and at least "
               "four executable unit tests with edge cases. Use only the standard library. "
               "Do not call any tools. Answer only with Python code.")
    tail = raw("\n" + "\n".join(rows[-10:]))[-(122-len(goal)):] + goal + SUFFIX
    require(len(goal) < 122 and len(tail) == 129 and len(body) > max(LENGTHS), "fixture size")
    for p in LENGTHS:
        yield "seed", 0, body[:p+1]+SUFFIX, 1, p+1
        for i in (1, 2, 3):
            yield "tail", i, body[:p]+tail, 65, p+1
    # Return the public guide to short-input mode after the last indexed request.
    ids = terminal.encode_question(pre + "Return only the number 5.", 1)
    yield "restore", 0, ids, 1, len(ids)-len(SUFFIX)


def prepare(case, path):
    series = list(fixtures(case, path))
    for label, rnd, ids, limit, end in series:
        valid_question(ids, limit)
        require(ids[-len(SUFFIX):] == SUFFIX and channel.public_guide(ids, end), "guide or suffix")
        if rnd < 2:
            print(label, len(ids), limit, end, digest(ids)[:12])
    return series


def observe(q, spec, scope, guide, drafter=None):
    step, rnd, ids, limit, end = spec
    stamps = []
    hz = trace.clock(q)
    print(datetime.now().isoformat(timespec="seconds"), step, rnd, len(ids), limit, flush=True)
    r, _ = q.decode(ids, limit, False, session=(scope, end, 2), guide=guide, drafter=drafter,
                    progress=lambda: stamps.append(time.monotonic()))
    q.state(STATE)
    header = f"Q4 LAST {PLAN} 4 "
    line = q.ask("Q4 LAST")
    require(line.startswith(header) and q.status() == (COUNT, 1, 1), "guest changed")
    stats = bench.stats(line[len(header):], 4)
    bench.validate_stats(dict(stats=stats, width=4, calls=r["calls"], mode=PLAN, audit=False))
    hit = r["session"]
    skip = hit["skipped"]
    when = r["received_s"]
    read = lambda cmd, n: trace.counters(q, "Q4 " + cmd, n)
    require(len(stamps) == len(ids)-1 and (r["eog"] or len(when) == limit), "partial response")
    left = len(ids)-1-skip
    require(terminal.prompt_groups(q) == (METHOD, left % 4 // 2, left // 4), "prefill groups")
    return dict(step=step, round=rnd, mode="16-127", audit=False, inputs=len(ids), limit=limit,
                end=end, input_hash=digest(ids), top2_hash=digest(r["tokens"]), eog=r["eog"],
                predictions=len(when), total_s=r["total_s"], first_s=when[0],
                decode_s=timing(r)["decode_s"], skip_s=stamps[skip-1]-stamps[0] if skip else 0.,
                hz=hz, stats=stats, phase=read("PHASE", 6), decode=read("DECODE LAST", 13),
                batch=read("BATCH LAST", 6), experts=read("EXPERT LAST", 3),
                emit=read("EMIT LAST", 4), qsa=read("QSA LAST", 4), opt=read("OPT LAST", 8), **hit)


def run(series, case, out):
    out.mkdir(mode=0o700, parents=True)
    doc = dict(case=case, rows=[])
    save(out / "run.partial", doc)
    with client(timeout=30) as q:
        ready(q)
        require(terminal.input_plan(q) == (16, 127), "custom batch plan")
        guide = q.guide_state()
        require(guide is not None, "no public guide support")
        doc["guide"] = guide
        scope, previous, answers = secrets.token_hex(16), [], {}
        try:
            for spec in series:
                step, _, ids, _, end = spec
                if step == "restore":
                    if not guide:
                        break
                    require(q.clear_session(), "private cleanup")
                    previous, scope = [], secrets.token_hex(16)
                row = observe(q, spec, scope, guide)
                doc["rows"].append(row)
                save(out / "run.partial", doc)
                print(row["reason"], row["skipped"], "%.4fs" % row["first_s"],
                      row["predictions"], row["eog"], row["opt"][6:], flush=True)
                validate(row)
                require(sum(row["opt"][:6]) == row["decode"][1], "Q8 partition")
                require(row["lcp"] == common(previous, ids), "prefix accounting")
                if step == "tail":
                    require(row["reason"] == "hit" and row["skipped"] == end-1, "tail restore")
                identity = row["top2_hash"], row["eog"]
                require(answers.setdefault(row["input_hash"], identity) == identity, "prediction change")
                previous = ids
        finally:
            require(q.clear_session(), "private cleanup")
            q.ask("Q4 SESSION LAST", "ERROR Q4 session")
            q.state(STATE)
            require(q.guide_state() == guide and terminal.input_plan(q) == (16, 127)
                    and q.status() == (COUNT, 1, 1), "check public guide and runtime")
    (out / "run.partial").replace(out / "run.json")
    print("DETACHED", case, len(doc["rows"]), "guide", guide)


if __name__ == "__main__":
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("case", choices=["boundary", "inventory", "calendar"])
    ap.add_argument("--guide", type=Path, required=True)
    ap.add_argument("--out", type=Path, help="Connect to the resident guest only with this option")
    args = ap.parse_args()
    series = prepare(args.case, args.guide)
    if args.out:
        run(series, args.case, args.out)
