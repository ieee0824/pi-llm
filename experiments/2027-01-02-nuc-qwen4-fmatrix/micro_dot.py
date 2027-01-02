"""Check each projection against the scalar oracle before the model transfer."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-q8-pv"))
from micro_opt import STATE, client, clock, require, save, stats

from plan import MICRO_ROWS, order, validate_micro

TEST = "Q4 TEST x-tvfast 4 dot"


def run_one(q, trial, mode):
    cmd = f"Q4 DOT {mode}"
    q.ask(cmd, cmd)
    q.ask("Q4 DOT", cmd)
    hz = clock(q)
    reply = q.ask(TEST)
    prefix = f"{TEST} {4*sum(MICRO_ROWS)} "
    require(reply.startswith(prefix), reply[:250])
    text, timing = reply[len(prefix):].split(" shape=")
    times, rest = timing.split(" prep=")
    prep, dot = rest.split(" dot=")
    row = dict(trial=trial, mode=mode, hz=hz, shape=json.loads(times),
               prep=int(prep), dot=json.loads(dot), stats=stats(text, 4))
    validate_micro(row)
    q.state(STATE)
    return row


def main(out):
    require(not out.exists(), "choose an unused output file")
    rows = []
    with client(timeout=120) as q:
        require(q.hello() == (0, STATE, 1), "need a healthy empty guest")
        q.ask("Q4 OPT", "Q4 OPT 2 0")
        q.ask("Q4 DOT", "Q4 DOT 0")
        q.ask("Q4 QSA", "Q4 QSA 7")
        q.ask("Q4 OPT 2 7", "Q4 OPT 2 7")
        failure = None
        try:
            for trial, mode in order():
                row = run_one(q, trial, mode)
                rows.append(row)
                save(out, rows)
                print(trial, mode, round(row["shape"][2]*1e6/(4*row["hz"]), 2),
                      "us per 2048-column projection", flush=True)
        except Exception as exc:
            failure = exc
        try:
            q.ask("Q4 OPT 2 0", "Q4 OPT 2 0")
            q.ask("Q4 DOT", "Q4 DOT 0")
            q.state(STATE)
            require(q.status() == (0, 1, 1), "guest check after tests")
        except Exception as exc:
            if not failure:
                raise
            print("guest cleanup failed:", exc, file=sys.stderr)
    if failure:
        raise failure
    print("Q4_DOTS_MICRO_OK", len(rows), flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    main(parser.parse_args().out)
