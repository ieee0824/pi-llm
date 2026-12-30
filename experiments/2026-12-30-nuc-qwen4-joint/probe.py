"""Run or replay the 18 pre-upload joint Q8 checks."""
import argparse
from pathlib import Path
import sys
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-q8"))
from q8study import KERNELS, Replay, client, hello, require
from probes import stats


def collect(q):
    hello(q, 0)
    q.ask("Q4 Q8", "Q4 Q8 1")
    q.ask("Q4 JOINT", "Q4 JOINT 1")
    q.ask("Q4 JOINT LAST", "ERROR Q4 no stats")
    count = 0
    for base in KERNELS:
        for prefix in ("", "r-", "j-"):
            cmd = f"Q4 TEST {prefix}{base} 4 joint"
            result = q.ask(cmd)
            start = cmd + " 800 "
            require(result.startswith(start), result[:130])
            s = stats(result[len(start):], 4)
            joined = prefix == "j-"
            guards = [9, 10, 9, 9] if joined else [13] * 4
            if "v" in base:
                guards[0] += 3 if prefix else 7
            require(s["jobs"] == (3 if joined else 13)
                    and s["work"] == [3 if joined else 25] * 4
                    and s["entered"] == guards and not any(s["ticks"]) and s["total"] == 0,
                    "unexpected grouped work or partial restore")
            count += 800
            q.state()
    require(q.status() == (0, 1, 1), "lost guest")
    q.memory(0)
    return count


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("file", type=Path)
    p.add_argument("--run", action="store_true")
    args = p.parse_args()
    if args.run:
        with args.file.open("x") as f, client(120, f) as q:
            collect(q)
    replay = Replay(args.file)
    total = collect(replay)
    replay.end()
    print("JOINT_OK", total)
