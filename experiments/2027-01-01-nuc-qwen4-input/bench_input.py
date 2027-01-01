"""Single-client TTFT. One audit and separate timed rounds, never replay an ASK."""
import argparse
from collections import Counter
from datetime import datetime
import hashlib
import json
from pathlib import Path
import secrets
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from fixtures import DEV, HOLDOUT, inputs, common, digest, points, SUFFIX, valid_question
from profile_input import COUNT, STATE, PLAN, METHOD, client, ready, require, terminal, save, trace
from board import SESSION_BYTES, bench, check_identity, expected_skip, set_mode, timing, verify

CONTROL = "4-0"
SCREEN = (CONTROL, "4-1", "8-1", "16-1", "16-3", "16-7", "16-15",
          "16-31", "16-47", "16-63")


def select(q, mode):
    width, flags = map(int, mode.split("-"))
    require(width in (4, 8, 16) and flags in range(192), "invalid plan")
    cmd = f"Q4 BATCH {width} {flags}"
    q.ask(cmd, cmd)
    q.ask("Q4 BATCH", cmd)


def counts(length, skip, mode):
    width, flags = map(int, mode.split("-"))
    require(width in (4,8,16) and flags in range(192)
            and skip % 16 == 0 and 0 <= skip < length <= 32768, "schedule")
    left = length - 1 - skip
    groups = Counter()
    for n in (16,8,4,2,1):
        if n <= width:
            groups[n], left = divmod(left, n)
    writes = (skip + 63)//64 + sum(groups.values()) if flags & 1 else length - 1
    return groups, writes


def validate(row):
    length, skip = row["inputs"], row["skipped"]
    groups, writes = counts(length, skip, row["mode"])
    eight, sixteen, sends, exact, packed, offsets = row["batch"]
    require((eight,sixteen,sends) == (groups[8],groups[16],writes), "input schedule")
    mult = sum(n * k for n,k in groups.items() if n > 1)
    jobs = sum(k for n,k in groups.items() if n > 1)
    expert_jobs, expert_positions, pairs = row["experts"]
    require((expert_jobs, expert_positions) == (40*jobs,40*mult)
            and 0 <= 2*pairs <= 8*expert_positions, "expert schedule")
    flags = int(row["mode"].split("-")[1])
    require((0 < exact <= 80*mult if flags & 8 and mult else exact == 0)
            and packed == ((8*expert_positions-2*pairs if flags & 16 else 0)
                           + (2*pairs if flags & 192 else 0))
            and offsets == (140*(mult-2*groups[2]) if flags & 32 else 0), "input accelerators")
    d = row["decode"]
    t0,q0,p0,t1,q1,p1 = row["phase"]
    stats = row["stats"]
    require(0 < t0 <= t1 == stats["total"] and 0 <= p0 <= q0 and q1-q0 == d[1]
            and p1 >= p0 and q1 == stats["ticks"][1] and sum(d[:7]) <= t1-t0
            and sum(stats["ticks"])-sum(d[:7]) <= t0
            and all(x>=y for x,y in zip(stats["ticks"],d[:7],strict=True)),
            "phase accounting")
    require(0 <= p1-p0 <= d[1] and (row["predictions"] > 1) == bool(d[7]) == bool(d[8]) == (t1 > t0),
            "decode counters")
    predicted, early, ticks, pending = row["emit"]
    require(predicted == row["predictions"] and early == pending == 0 and ticks > 0, "delivery")
    require(stats["entered"] == stats["restored"] and all(stats["entered"])
            and all(bool(x) == row["audit"] for x in d[9:]), "guard state")
    require(0 < row["first_s"] < row["total_s"] and 0 <= row["skip_s"] < row["first_s"]
            and row["hz"] > 0 and row["predictions"] > 0, "clock")


def measure(q, out, case, mode, rnd, step, scope, ids, previous, limit, *, guide=False, public_hit=False):
    audit = not rnd
    skip = expected_skip(previous, ids, 2)
    if public_hit:
        require(guide and skip == 0, "unexpected guide instead of session")
        skip = 256
    valid_question(ids, limit)
    require(terminal.prompt_groups(q, METHOD) == (METHOD, 0, 0), "prefill")
    stamps = []
    hz = trace.clock(q)
    print(datetime.now().isoformat(timespec="seconds"), case, mode, rnd, step, len(ids), flush=True)
    start = time.monotonic()
    r, scores = q.decode(ids, limit, audit, session=(scope, len(ids)-len(SUFFIX), 2), guide=guide,
                         progress=lambda: stamps.append(time.monotonic()))
    wall = time.monotonic()-start
    q.state(STATE)
    hit = r["session"]
    require((hit["reason"] == "guide") == public_hit, "unexpected fixed guide reuse")
    require(hit["skipped"] == skip and hit["points"] == points(ids, 2)
            and hit["lcp"] == common(previous or [], ids)
            and hit["bytes"] == 2*SESSION_BYTES
            and len(stamps) == len(ids)-1 and terminal.header_state(q)[2] == 0, "checkpoint")
    left = len(ids)-1-skip
    require(terminal.prompt_groups(q) == (METHOD, left % 4 // 2, left // 4), "tail")
    prefix = f"Q4 LAST {PLAN} 4 "
    line = q.ask("Q4 LAST")
    require(line.startswith(prefix) and q.status() == (COUNT, 1, 1), "mode/status")
    stats = bench.stats(line[len(prefix):], 4, audit)
    r.update(stats=stats, mode=PLAN, width=4, backend="nuc", audit=audit, **timing(r))
    if audit:
        r.update(sha256=hashlib.sha256(scores).hexdigest())
        verify(r, scores)
    bench.validate_stats(r)
    require(r["eog"] or len(r["tokens"]) == limit, "truncated response")
    first_hash = digest(r["tokens"][:1])
    for base in json.loads((HERE / "baseline.json").read_text()):
        if base["input_hash"] == digest(ids):
            require(base["top2_hash"] == first_hash, "different first prediction from previous firmware")
    label = "cold" if step == "repeat" else step
    identity = check_identity(out, case, label, r, scores, stats)
    row = dict(mode=mode, round=rnd, step=step, inputs=len(ids), limit=limit, skipped=skip, reason=hit["reason"],
               first_hash=first_hash, predictions=len(r["tokens"]), audit=audit, identity=identity, stats=stats, hz=hz,
               first_s=r["first_s"], total_s=r["total_s"], wall_s=wall, tps=r["tps"],
               skip_s=stamps[skip-1]-stamps[0] if skip else 0.,
               free=q.memory(COUNT)["free_bytes"],
               phase=trace.counters(q, "Q4 PHASE", 6), decode=trace.counters(q, "Q4 DECODE LAST", 13),
               batch=trace.counters(q, "Q4 BATCH LAST", 6),
               experts=trace.counters(q, "Q4 EXPERT LAST", 3),
               emit=trace.counters(q, "Q4 EMIT LAST", 4),
               qsa=trace.counters(q, "Q4 QSA LAST", 4))
    save(out / "last-observation.json", row)
    validate(row)
    print("first %.4fs, skipped %d, progress %.4fs" % (r["first_s"],skip,row["skip_s"]),
          row["batch"], flush=True)
    return row


def order(modes, rnd):
    if rnd == 0:
        return modes
    # Each reversed pair cancels monotonic drift. Rotate pairs in the screen.
    offset = ((rnd-1)//2) % len(modes) if len(modes)>2 else 0
    rotated = modes[offset:]+modes[:offset]
    return rotated if rnd % 2 else rotated[::-1]


def run(args):
    seq = inputs(args.case, args.raw)
    modes = args.modes.split(",") if args.modes else list(SCREEN)
    require(modes[0] == CONTROL and len(set(modes)) == len(modes) >= 2, "control must run first")
    steps = ("cold",) if args.cold else ("cold","repeat","follow")
    require(args.cold or len(seq) == 2, "no follow-up")
    out = args.out
    out.mkdir(mode=0o700, parents=True)
    doc = dict(case=args.case, modes=modes, rounds=args.rounds, steps=steps, limit=args.tokens,
               hashes=[digest(x) for x in seq], rows=[])
    save(out / "run.partial", doc)
    with client(timeout=30) as q:
        ready(q)
        original = terminal.input_plan(q)
        require(original is not None and original in ((4, 0), terminal.INPUT_DEFAULT), "custom input plan")
        try:
            for rnd in range(args.rounds+1):
                for mode in order(modes, rnd):
                    require(q.clear_session(), "cleanup")
                    select(q, mode)
                    set_mode(q, rnd == 0)
                    scope, previous = secrets.token_hex(16), None
                    for step in steps:
                        ids = seq[int(step == "follow")]
                        row = measure(q,out,args.case,mode,rnd,step,scope,ids,previous,args.tokens)
                        doc["rows"].append(row)
                        save(out / "run.partial", doc)
                        previous = ids
        finally:
            require(q.clear_session(), "cleanup")
            select(q, "%d-%d" % original)
            set_mode(q, False)
            terminal.header_state(q, "ON")
            q.ask("Q4 SESSION LAST","ERROR Q4 session")
            q.ask("Q4 OPT","Q4 OPT 2 770000")
            q.ask("Q4 QSA","Q4 QSA 7")
            q.state(STATE)
    (out / "run.partial").replace(out / "run.json")
    print("INPUT_TRIAL_OK", args.case, len(doc["rows"]), flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("case", choices=DEV+HOLDOUT)
    parser.add_argument("out", type=Path)
    parser.add_argument("--raw", type=Path)
    parser.add_argument("--modes")
    parser.add_argument("--rounds", type=int, choices=range(0,9), default=4)
    parser.add_argument("--tokens", type=int, choices=range(1,129), metavar="1..128", default=8)
    parser.add_argument("--cold", action="store_true")
    run(parser.parse_args())
