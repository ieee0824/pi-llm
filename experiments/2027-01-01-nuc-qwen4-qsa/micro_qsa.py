"""Run index and attention replays on the verified guest before model upload."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-31-nuc-qwen4-session-cache"))
from board import STATE, client, require, save
from probes import clock, stats

LENGTHS = {"qsa": 4191, "qsa32": 32768}


def schedule():
    for trial in range(3):
        for what in ["qsa", "qsa32", "2051", "2052", "4191", "8193", "32768"]:
            modes = [0, 1] if what in LENGTHS else [0, 2, 4, 6]
            if trial == 1:
                modes.reverse()
            if trial == 2:
                modes = modes[1:] + modes[:1]
            for mode in modes:
                yield trial, what, mode


def main(out):
    require(not out.exists(), "choose a fresh file")
    rows = []
    with client(timeout=60) as q:
        require(q.hello() == (0, STATE, 1), "probe before uploading")
        q.ask("Q4 QSA", "Q4 QSA 7")
        try:
            for trial, what, flags in schedule():
                index = what in LENGTHS
                length = LENGTHS[what] if index else int(what)
                cmd = f"Q4 QSA {flags}"
                q.ask(cmd, cmd)
                hz = clock(q)
                cmd = "Q4 TEST fast 4 " + what
                line = q.ask(cmd)
                require(line.startswith(cmd+" "), line[:180])
                ticks, tail = line[len(cmd)+1:].split(" ", 1)
                s = stats(tail, 4)
                ticks = int(ticks)
                require(ticks > 0, "bad clock")
                if index and flags == 0:
                    require(not any(s["work"] + s["entered"]), "expected scalar index")
                else:
                    require(all(s["entered"]) and all(s["work"]), "expected four workers")
                q.state(STATE)
                rows.append(dict(trial=trial, op="index" if index else "attention",
                                 length=length, flags=flags, hz=hz, ticks=ticks,
                                 entered=s["entered"], restored=s["restored"]))
                save(out, rows)
                print(trial, what, flags, round(1e6*ticks/hz, 2), "us", flush=True)
        finally:
            q.ask("Q4 QSA 7", "Q4 QSA 7")
            q.state(STATE)
        require(q.status() == (0, 1, 1), "lost guest")
    print("Q4_LIMITS_OK", len(rows))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", type=Path)
    main(p.parse_args().out)
