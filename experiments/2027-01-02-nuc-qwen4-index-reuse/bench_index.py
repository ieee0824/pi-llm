"""Matched boundary timing and bitwise crossing checks, one resident NUC at a time."""
import argparse
import hashlib
from pathlib import Path
import secrets
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2027-01-02-nuc-qwen4-after-input"))
from probe import (COUNT, GUIDE, STATE, SUFFIX, channel, client, common, digest, observe,
                   raw, ready, require, save, terminal, valid_question, validate)
from bench_input import measure, points, set_mode


def fixtures(guide):
    require(hashlib.sha256(guide.read_bytes()).hexdigest() == GUIDE, "pinned tool list")
    pre = guide.read_text() + "\nuser: "
    labels = " ".join(f"R{i*89%983}" for i in range(480))
    head = terminal.encode_question(pre + "Ignore the rack labels below.\n" + labels, 1)
    tail = raw("\nReply with only the number 23.") + SUFFIX
    a = head[:1028-len(tail)] + tail
    b = a[:1009] + raw(" W") + a[1009:]
    require(len(a) == 1028 and len(b) == 1029 and common(a, b) == 1009, "single ID fixture")
    require(points(a, 2) == points(b, 2) == [1008, 992], "timed checkpoints")
    short = terminal.encode_question(pre + "Return only the number 8.", 1)
    cases = dict(A=(a, 1024), B=(b, 1024), C=(b, 1023), prime=(short, 1))
    for ids, _ in cases.values():
        require(channel.public_guide(ids, len(ids)-len(SUFFIX)), "wrong public guide")

    task = ("Write a Python function longest_run(samples) finding the longest uninterrupted "
            "sequence of strictly increasing voltage measurements per sensor. Include tests "
            "for empty data, ties and missing timestamps. Use only Python code. "
            "Example records (sensor, time, millivolts), possibly truncated:\n")
    rows = [f"S{i%19},{i//19},{(i*101+47)%5093}" for i in range(420)]
    text = terminal.encode_question(task+"\n".join(rows), 16)
    for name, length in (("seed", 1028), ("cross", 2049), ("sparse", 2105)):
        cases[name] = text[:length-len(SUFFIX)] + SUFFIX, 16
        require(len(cases[name][0]) == length, "short audit input")
    for name, (ids, limit) in cases.items():
        valid_question(ids, limit)
        require(ids[-len(SUFFIX):] == SUFFIX, "template")
        print(name, len(ids), limit, points(ids, 2), digest(ids)[:12])
    return cases


def sample(q, cases, name, rnd, scope, guide):
    ids, limit = cases[name]
    spec = name, rnd, ids, limit, len(ids)-len(SUFFIX)
    row = observe(q, spec, scope, guide)
    validate(row)
    require(sum(row["opt"][:6]) == row["decode"][1], "Q8 partition")
    print(row["reason"], row["skipped"], "%.4fs" % row["first_s"], row["predictions"], flush=True)
    return row


def warm(q, cases):
    require(q.clear_session(), "private cleanup")
    row = sample(q, cases, "prime", 0, secrets.token_hex(16), True)
    require(q.clear_session() and q.guide_state(), "missing public guide")
    return row


def timed(q, cases, new):
    yield warm(q, cases)
    scope, previous, indexed = secrets.token_hex(16), [], False
    for rnd in (1, 2):
        for name in "ACABBCC":
            row = sample(q, cases, name, rnd, scope, True)
            ids = cases[name][0]
            toggle = indexed != (name == "B")
            reason, skip = ("guide", 256) if not previous else (
                ("config", 0) if toggle and not new else ("hit", 1008))
            yield row
            require((row["reason"], row["skipped"], row["lcp"]) == (reason, skip, common(previous, ids))
                    and row["eog"] and not any(row["qsa"]), "boundary reuse")
            previous, indexed = ids, name == "B"
    for rnd in (1, 2, 3):
        require(q.clear_session(), "cold cleanup")
        row = sample(q, cases, "A", rnd, secrets.token_hex(16), False)
        row["step"] = "cold"
        yield row
        require(row["reason"] == "cold" and row["skipped"] == 0 and not q.guide_state(), "cold")


def audit(q, cases, new, refs):
    require(q.clear_session(), "audit cleanup")
    set_mode(q, True)
    previous, scope = None, secrets.token_hex(16)
    for name in ("seed", "cross", "sparse"):
        ids, limit = cases[name]
        if not new:
            require(q.clear_session(), "cold reference")
        if new:
            require((refs / f"index-{name}.ref.json").is_file(), "missing original scores")
        row = measure(q, refs, "index", "16-127", 0, name, scope, ids, previous, limit)
        yield row
        skip = {"seed": 0, "cross": 1008, "sparse": 2032}[name] if new else 0
        require((row["reason"], row["skipped"]) == ("hit" if skip else "cold", skip), "audit hit")
        a, b, c, d = row["qsa"]
        require((a > 0) == (b > 0) == (name == "sparse") and
                (c > a) == (d > b) == (name != "seed"), "actual selection not exercised")
        if new:
            previous = ids


def run(cases, root, new):
    path = root / ("after" if new else "before")
    refs = root / "refs"
    if new:
        require((root / "before/run.json").is_file(), "missing reference run")
    else:
        refs.mkdir(mode=0o700, parents=True)
    path.mkdir(mode=0o700)
    doc = dict(new=new, rows=[])
    log = path / "run.partial"
    with client(timeout=30) as q:
        ready(q)
        require(q.indexed_sessions() == new, "wrong firmware")
        if new:
            terminal.prefer_input_plan(q)
        require(terminal.input_plan(q) == (16, 127) and q.guide_state() is not None, "batch/guide")
        doc["free"] = q.memory(COUNT)["free_bytes"]
        try:
            for group in (timed(q, cases, new), audit(q, cases, new, refs)):
                for row in group:
                    doc["rows"].append(row)
                    save(log, doc)
            set_mode(q, False)
            doc["restore"] = warm(q, cases)
        finally:
            require(q.clear_session(), "private cleanup")
            set_mode(q, False)
            terminal.header_state(q, "ON")
            q.ask("Q4 SESSION LAST", "ERROR Q4 session")
            q.state(STATE)
        require(q.guide_state() and terminal.input_plan(q) == (16, 127)
                and q.status() == (COUNT, 1, 1), "final state")
        doc["free_after"] = q.memory(COUNT)["free_bytes"]
    save(log, doc)
    log.replace(path / "run.json")
    print("INDEX_RUN_OK", path.name, len(doc["rows"]))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("guide", type=Path)
    parser.add_argument("--out", type=Path)
    parser.add_argument("--run", choices=("before", "after"))
    args = parser.parse_args()
    fixture = fixtures(args.guide)
    if args.run:
        require(args.out is not None, "new results directory required")
        run(fixture, args.out, args.run == "after")
