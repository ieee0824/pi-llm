"""Validate the grouped HC projections before accepting the model on the NUC."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-q8"))
from micro import Replay, client, clock, hello, require, stats


def accounting(small):
    entries = [0]*4
    work = [0]*4
    jobs = count = 0
    for kind in ("Q8", "BF16"):
        for n in (2, 4):
            for cols, rows in ((8192, 260), (256, 8192)):
                if small:
                    rows = 8
                count += n*rows
                cap = 1 if cols == 8192 else 16//n
                chunks = n if cols == 8192 else 1
                lanes = 1 if small else 4
                each = rows//8//lanes
                require(each % cap == 0 or each < cap, "verify split")
                jobs += int(lanes > 1)
                if kind == "Q8":
                    entries[0] += n
                for i in range(lanes):
                    entries[i] += ((each+cap-1)//cap)*chunks
                    work[i] += each
                if rows % 8:
                    # Four original GGUF rows. One extra job per position.
                    jobs += n
                    for i in range(4):
                        work[i] += n
                        entries[i] += n
    return count, jobs, work, entries


def probe(q, small):
    cmd = "Q4 TEST tvfast 4 " + ("hc-lite" if small else "hc-batch")
    response = q.ask(cmd)
    require(response.startswith(cmd+" "), response[:160])
    count, line = response[len(cmd)+1:].split(" ", 1)
    s = stats(line, 4)
    require((int(count), s["jobs"], s["work"], s["entered"]) == accounting(small),
            "wrong mixer work or guard intervals")
    ticks = s["ticks"]
    require(ticks[1] > 0 and ticks[2] > 0 and ticks[1]+ticks[2] == sum(ticks)
            and s["total"] >= sum(ticks), "wrong mixer timers")
    q.state()
    return dict(count=int(count), **s)


def collect(q):
    before = hello(q, 0)
    for name in ("Q8", "JOINT", "BLOCK4", "EXPERT", "MIXER"):
        q.ask("Q4 "+name, "Q4 "+name+" 1")
    q.ask("Q4 MIXER LAST", "ERROR Q4 no stats")
    hz = clock(q)
    short = probe(q, True)
    full = probe(q, False)
    q.ask("Q4 MIXER LAST", "ERROR Q4 no stats")
    require(q.status() == (0, 1, 1), "state changed during probe")
    return dict(hz=hz, short=short, full=full, before=before, after=q.memory(0))


def evaluate(path, live=False):
    wire = path / "wire.log"
    if live:
        path.mkdir()
        with wire.open("x") as f, client(180, f) as q:
            current = collect(q)
    replay = Replay(wire)
    result = collect(replay)
    replay.end()
    summary = path / "summary.json"
    if live:
        require(current == result, "transcript changed")
        with summary.open("x") as f:
            print(json.dumps(result, indent=2, allow_nan=False), file=f)
    require(json.loads(summary.read_text()) == result, "probe summary")
    return result


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("folder", type=Path)
    p.add_argument("--run", action="store_true")
    a = p.parse_args()
    data = evaluate(a.folder, a.run)
    for size in ("short", "full"):
        print(size, data[size]["count"], data[size]["work"], data[size]["entered"])
