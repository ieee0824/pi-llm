"""Measure the existing Q4 counters on the idle, resident NUC. Synthetic IDs only."""
import argparse
from collections import Counter
import json
from pathlib import Path
import re
import secrets
import sys
import time

HERE = Path(__file__).resolve().parent
LAST = HERE.parent / "2026-12-31-nuc-qwen4-session-cache"
sys.path.insert(0, str(LAST))
from board import (COUNT, STATE, METHOD, PLAN, SUFFIX, bench, client, digest,
                   prompts, require, save, terminal, timing, valid_question)
from probes import clock

LENGTHS = [512, 2048, 2052, 4384, 8192, 32768]


def inputs():
    jp = prompts("jp")
    seed, _ = jp["seed"]
    full, _ = jp["follow"]
    label, count = Counter(full).most_common(1)[0]
    start = full.index(label)
    require(count == 4022 and full[start:start+count] == [label]*count, "padding changed")
    short = full[:start] + full[start+4000:]
    cross = full[:start] + full[start+2230:]
    cases = [("short1", short, 400, 0), ("seed", seed, 1, 0),
             ("hit", full, 400, 4048), ("repeat", full, 400, 4160),
             ("a1", cross, 101, 0), ("b1", cross, 200, 1936),
             ("b2", cross, 200, 1936), ("a2", cross, 101, 1936),
             ("short2", short, 400, 0)]
    refs = json.loads((LAST / "measurements.json").read_text())["references"]
    for name, ids, limit, skip in cases:
        require(ids[-len(SUFFIX):] == SUFFIX and skip < len(ids), "boundary")
        valid_question(ids, limit)
        if name in ("seed", "hit", "repeat"):
            require(refs[digest(ids)]["limit"] == limit, "reference changed")
    return cases, refs


def counters(q, cmd, n):
    line = q.ask(cmd)
    require(re.fullmatch(cmd + r"(?: [0-9]+)" + "{%d}" % n, line), "counter format")
    return list(map(int, line[len(cmd):].split()))


def validate(row):
    t0, q0, p0, t1, q1, p1 = row["phase"]
    d = row["decode"]
    whole = row["ticks"]
    n = row["predictions"] - 1
    require(t1 >= t0 > 0 and t1 == row["total"] and q1 == whole[1]
            and q1-q0 == d[1] and 0 <= p1-p0 <= d[1] and 0 <= p0 <= q0,
            "phase counters")
    require(all(a >= b >= 0 for a, b in zip(whole, d[:7], strict=True))
            and sum(d[:7]) <= t1-t0 and sum(whole)-sum(d[:7]) <= t0,
            "interval overlap")
    require(not any(d[9:]) and bool(n) == bool(d[7]) == bool(d[8]) == (t1 > t0),
            "decode counters")
    sent, early, tx, pending = row["emit"]
    require(sent == n+1 and early == 0 and tx > 0 and pending == 0, "delivery")
    require(len(row["gaps_ms"]) == n and all(dt > 0 for dt in row["gaps_ms"]),
            "prediction timing")


def measure(q, case, scope, refs, answers):
    name, ids, limit, skip = case
    print(name, len(ids), limit, "starting", flush=True)
    stamps = []
    require(terminal.prompt_groups(q, METHOD) == (METHOD, 0, 0), "prefill")
    hz = clock(q)
    start = time.monotonic()
    r, _ = q.decode(ids, limit, False, session=(scope, len(ids)-len(SUFFIX), 2),
                    progress=lambda: stamps.append(time.monotonic()))
    wall = time.monotonic()-start
    require(len(stamps) == len(ids)-1 and r["session"]["skipped"] == skip, "restore")
    require(r["eog"] or len(r["tokens"]) == limit, "short generation")
    q.state(STATE)
    prefix = f"Q4 LAST {PLAN} 4 "
    reply = q.ask("Q4 LAST")
    require(reply.startswith(prefix), "plan changed")
    stats = bench.stats(reply[len(prefix):], 4, False)
    bench.validate_stats(dict(stats=stats, width=4, calls=r["calls"], mode=PLAN, audit=False))
    require(terminal.prompt_groups(q) == (METHOD, (len(ids)-1-skip)%4//2, (len(ids)-1-skip)//4)
            and q.status() == (COUNT, 1, 1), "runtime")
    key = digest(ids)
    predictions = digest(r["tokens"])
    if key in refs:
        require(refs[key]["predictions"] == predictions and refs[key]["eog"] == r["eog"],
                "different top two scores from the previous run")
    prior = answers.get(key, [])
    common = min(len(prior), len(r["tokens"]))
    require(prior[:common] == r["tokens"][:common], "changed predictions")
    if len(r["tokens"]) > len(prior):
        answers[key] = r["tokens"]
    s = r["received_s"]
    row = dict(name=name, inputs=len(ids), skipped=skip, limit=limit, eog=r["eog"],
               input_hash=key, top2_hash=predictions, predictions=len(s),
               first_input_s=stamps[0]-r["ask_s"],
               skip_span_s=stamps[skip-1]-stamps[0] if skip else 0.,
               last_input_s=stamps[-1]-r["ask_s"],
               gaps_ms=[round((b-a)*1000, 5) for a,b in zip(s, s[1:])],
               hz=hz, phase=counters(q, "Q4 PHASE", 6),
               decode=counters(q, "Q4 DECODE LAST", 13),
               emit=counters(q, "Q4 EMIT LAST", 4),
               total_s=r["total_s"], wall_s=wall, **timing(r), **stats)
    validate(row)
    print(name, "first %.3f s, INPUT skip %.3f s, %d predictions, %.3f s" %
          (s[0], row["skip_span_s"], len(s), wall), flush=True)
    return row


def micro(q, length):
    hz = clock(q)
    cmd = f"Q4 TEST fast 4 {length}"
    reply = q.ask(cmd)
    require(reply.startswith(cmd+" "), "attention probe failed")
    elapsed, rest = reply[len(cmd)+1:].split(" ",1)
    stats = bench.stats(rest, 4)
    require(all(stats["entered"]) and int(elapsed)>0, "no attention work")
    q.state(STATE)
    return dict(length=length, hz=hz, ticks=int(elapsed), restored=stats["restored"])


def run(out, cases, refs):
    doc = dict(plan=PLAN, prefill=METHOD, rows=[], attention=[])
    answers = {}
    require(not out.exists(), "use a new file")
    with client(timeout=15) as q:
        require(q.hello() == (COUNT, STATE, 1) and q.session_supported() and
                terminal.cpu_mode(q) == (2, (PLAN, 4, 0)) and
                terminal.prompt_groups(q)[0] == METHOD, "unexpected guest")
        q.ask("Q4 SESSION LAST", "ERROR Q4 session")
        require(terminal.header_state(q)[0] == 1, "check header")
        try:
            for case in cases:
                if not case[3]:
                    require(q.clear_session(), "session cleanup")
                    scope = secrets.token_hex(16)
                doc["rows"].append(measure(q, case, scope, refs, answers))
                save(out, doc)
            require(q.clear_session(), "session cleanup")
            for length in LENGTHS + LENGTHS[::-1]:
                doc["attention"].append(micro(q, length))
                save(out, doc)
        finally:
            require(q.clear_session(), "cleanup failure")
            q.state(STATE)
            require(q.status() == (COUNT, 1, 1) and
                    terminal.cpu_mode(q) == (2, (PLAN, 4, 0)) and
                    terminal.prompt_groups(q)[0] == METHOD and terminal.header_state(q)[0] == 1,
                    "changed settings")
    print("PROFILE_OK", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--board", type=Path, metavar="OUTPUT")
    args = parser.parse_args()
    cases, refs = inputs()
    if args.board:
        run(args.board, cases, refs)
    else:
        for name, ids, limit, skip in cases:
            print(name, len(ids), limit, skip, digest(ids)[:12])
