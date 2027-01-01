"""Model-free guarded Q8 and PV measurements, before transfer on the direct cable."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-31-nuc-qwen4-session-cache"))
from board import STATE, client, require, save
from probes import clock, stats

WIDTHS = (256, 512, 2048, 4096, 8192)
ROWS = (8192, 2048, 32768, 2048, 256)
LENGTHS = (2051, 2052, 4191, 8193, 32768)


def schedule():
    for trial in range(3):
        for length in (0, *LENGTHS):
            modes = list(range(3 if length else 8))
            if trial == 1:
                modes.reverse()
            if trial == 2:
                modes = modes[1:] + modes[:1]
            for mode in modes:
                yield trial, length, mode


def probe(q, trial, length, mode):
    cmd = f"Q4 OPT {mode} 0" if length else f"Q4 OPT 0 {mode}"
    q.ask(cmd, cmd)
    cmd = f"Q4 TEST fast 4 {length}" if length else "Q4 TEST x-tvfast 4 line"
    hz = clock(q)
    reply = q.ask(cmd)
    require(reply.startswith(cmd+" "), reply[:160])
    value, tail = reply[len(cmd)+1:].split(" ", 1)
    info = dict(trial=trial, length=length, mode=mode, hz=hz)
    if length:
        info["ticks"] = int(value)
        require(info["ticks"] > 0, "elapsed")
    else:
        tail, extra = tail.split(" shape=")
        shape, prep = extra.split(" prep=")
        shape = json.loads(shape)
        require(int(value) == 4*sum(ROWS) and len(shape) == len(WIDTHS)
                and min(shape) > 0 and 0 < int(prep) < sum(shape), "line coverage")
        info.update(ticks=sum(shape), shape=shape)
    s = stats(tail, 4)
    require(all(s["entered"]) and all(s["work"]), "idle CPU")
    if not length:
        require(s["ticks"][1] == info["ticks"] and s["work"] == [sum(ROWS)//8]*4,
                "invalid Q8 work")
    q.state(STATE)
    return dict(**info, entered=s["entered"], restored=s["restored"], jobs=s["jobs"])


def main(out):
    require(not out.exists(), "choose a new path")
    rows = []
    failure = None
    with client(timeout=90) as q:
        require(q.hello() == (0, STATE, 1), "empty model required")
        q.ask("Q4 OPT", "Q4 OPT 2 0")
        q.ask("Q4 QSA", "Q4 QSA 7")
        try:
            for config in schedule():
                row = probe(q, *config)
                rows.append(row)
                save(out, rows)
                us = row["ticks"] * 1e6 / row["hz"] / (1 if row["length"] else 4)
                print(*config, round(us, 2), "us", flush=True)
        except Exception as exc:
            # A halted guest rejects further Q4 commands. Preserve the probe
            # failure and still allow the client to detach on a clean link.
            failure = exc
        try:
            q.ask("Q4 OPT 2 0", "Q4 OPT 2 0")
            q.state(STATE)
            require(q.status() == (0, 1, 1), "lost guest")
        except Exception as exc:
            if failure is None:
                failure = exc
            else:
                print("Probe cleanup failed:", exc, file=sys.stderr)
    if failure is not None:
        raise failure
    print("Q4_LIMITS_OK", len(rows))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    main(parser.parse_args().out)
