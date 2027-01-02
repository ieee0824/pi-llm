"""Same-image, single-client Q8 A/B. Never replay a failed generation."""
import argparse
from datetime import datetime
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from plan import DEV, FRESH, check_series, choose, compare_identity, metrics, require, schedule, validate
from cases import case
from bench_index import client, digest, fixtures, ready, save, set_mode, terminal, warm
from probe import METHOD, PLAN, STATE, bench, trace
from bench_input import validate as validate_input


def measure(q, name, sample, trial, mode):
    audit = trial == 0
    cmd = f"Q4 DOT {mode}"
    q.ask(cmd, cmd)
    q.ask("Q4 DOT", cmd)
    print(datetime.now().isoformat(timespec="seconds"), name, trial, mode, end=" ", flush=True)
    hz = trace.clock(q)
    r, scores = bench.measure(q, (name, PLAN, 4, audit, trial), sample, hz, prefill=METHOD)
    q.ask("Q4 DOT", cmd)
    q.ask("Q4 OPT", "Q4 OPT 2 770000")
    q.ask("Q4 SESSION LAST", "ERROR Q4 session")
    require(terminal.header_state(q) == (0, 0, 0, 0)
            and terminal.input_plan(q) == (16, 127), "unexpected prefix or input mode")
    fields = [("opt", "OPT LAST", 8), ("dot", "DOT LAST", 3), ("phase", "PHASE", 6),
              ("decode", "DECODE LAST", 13), ("batch", "BATCH LAST", 6),
              ("experts", "EXPERT LAST", 3), ("emit", "EMIT LAST", 4), ("qsa", "QSA LAST", 4)]
    row = {key: trace.counters(q, "Q4 " + cmd, n) for key, cmd, n in fields}
    row.update({k: r[k] for k in ("stats", "case", "audit", "hz", "limit", "eog", "visible",
                                 "first_s", "total_s", "decode_s", "tps")})
    row.update(inputs=len(r["input"]), predictions=len(r["tokens"]), first=r["sha256"],
               input_hash=digest(r["input"]), top2=digest(r["tokens"]), free=r["memory"]["free_bytes"],
               mode="16-127", skipped=0, skip_s=0, variant=mode, round=trial)
    return row, scores, r


def execute(q, folder, name, sample, winner, prior):
    rows = []
    ref = None
    for trial, mode in schedule(name, winner):
        row, scores, result = measure(q, name, sample, trial, mode)
        rows.append(row)
        save(folder / "run.partial", rows)
        validate(row)
        validate_input(row)
        if ref is None:
            require(trial == mode == 0, "first request must be the audited control")
            if prior:
                compare_identity(prior[0], row)
                require(scores == prior[1], "changed first logits since the primary series")
            ref = result, scores
            (folder / "first.f32").write_bytes(scores)
        else:
            bench.match(ref[0], result)
            require(scores == ref[1], "different first logits")
        m = metrics(row)
        print("%.3f ms target %.3f ms Q8 %.3f tok/s" % (m["target_ms"], m["q8_ms"], m["tps"]),
              row["dot"], flush=True)
    check_series(rows, name, winner)
    return rows


def run(name, out, control, digits):
    sample = case(name)
    prior = None
    if name == DEV:
        require(control is None and not digits, "development takes no control")
        winner = None
    else:
        require(control is not None, "require a completed development series")
        winner, wins, supported = choose(json.loads((control / "samples.json").read_text()))
        print("selected", winner, wins, supported, flush=True)
        if digits:
            require(winner != 1, "primary already includes the packed kernel")
            for key in FRESH:
                path = control.parent / key
                previous = json.loads((path / "samples.json").read_text())
                check_series(previous, key, winner)
                if name == key:
                    prior = previous[0], (path / "first.f32").read_bytes()
            winner = 1
            print("additional packed comparison", flush=True)
    out.mkdir(mode=0o700, parents=True, exist_ok=False)
    failure = None
    with client(timeout=45) as q:
        ready(q)
        q.ask("Q4 DOT", "Q4 DOT 0")
        require(q.indexed_sessions() and not q.guide_state()
                and terminal.header_state(q) == (1, 0, 0, 0), "require an unused guest")
        terminal.prefer_input_plan(q)
        require(terminal.input_plan(q) == (16, 127), "wrong input plan")
        try:
            require(terminal.header_state(q, "OFF") == (0, 0, 0, 0), "prefix")
            rows = execute(q, out, name, sample, winner, prior)
        except Exception as exc:
            failure = exc
        try:
            q.ask("Q4 DOT 0", "Q4 DOT 0")
            set_mode(q, False)
            terminal.header_state(q, "ON")
            q.state(STATE)
            q.ask("Q4 SESSION LAST", "ERROR Q4 session")
            q.ask("Q4 DOT", "Q4 DOT 0")
        except Exception as exc:
            if failure is None:
                raise
            print("cleanup failed:", exc, file=sys.stderr)
    if failure is not None:
        raise failure
    (out / "run.partial").rename(out / "samples.json")
    if name == DEV:
        print("winner, wins, supported", choose(rows))
    print("Q4_DOTS_OK", name, len(rows))


def restore(guide):
    tasks = fixtures(guide)
    with client(timeout=45) as q:
        ready(q)
        q.ask("Q4 DOT", "Q4 DOT 0")
        require(terminal.input_plan(q) == (16, 127) and q.indexed_sessions(), "unexpected setup")
        if not q.guide_state():
            warm(q, tasks)
        set_mode(q, False)
        require(q.guide_state() and terminal.header_state(q)[0] == 1, "public guide")
        q.ask("Q4 SESSION LAST", "ERROR Q4 session")
        q.state(STATE)
    print("Q4_DOTS_RESTORED")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("name", choices=(DEV, *FRESH, "restore"))
    parser.add_argument("path", type=Path, help="new output directory, or guide.txt for restore")
    parser.add_argument("--control", type=Path, help="completed development directory")
    parser.add_argument("--digits", action="store_true", help="extra comparison after primary tests")
    args = parser.parse_args()
    if args.name == "restore":
        restore(args.path)
    else:
        run(args.name, args.path, args.control, args.digits)
