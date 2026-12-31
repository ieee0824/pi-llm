"""Direct NUC checks. Use a new local output directory for each run."""
import argparse
import json
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen4-smp"))
import bench
import terminal
from channel import client, COUNT
from layout import require

PLAN = "nt-ar-bc-du16-tvfast"
TASK = ("Ignore the padding above. Write 500 lines of Python assignments, "
        "one per line, starting with x1 = 1, x2 = 2 and ending with x500 = 500. "
        "No loops, ellipses, comments or explanations.")


def make_input(n, limit):
    def encode(count):
        return terminal.encode_question("Padding:" + " oak"*count + "\n" + TASK, 1)
    ids = encode(n - len(encode(0)))
    require(len(ids) == n and n+limit-1 == 4096, "changed tokenizer")
    return ids, limit


def run(out):
    anchor = bench.originals()["twice"]
    short = anchor["input"], anchor["limit"]
    long = make_input(3073, 1024)
    end = make_input(4096, 1)
    out.mkdir(exist_ok=False)
    with (out/"wire.log").open("x") as log, client(timeout=20, log=log) as q:
        n, state, wide = q.hello()
        require(n == COUNT and wide and q.limits() == (4096,1024), "wrong guest")
        for bad in ("1025 0 0", "2 0" + " 248319"*4096, "1 0" + " 0"*4097):
            q.ask("Q4 ASK "+bad, "ERROR Q4 question")
        q.state(state)
        terminal.configure(q, q8=PLAN, prefill="mix4")
        terminal.header_state(q, "ON")
        hz = bench.clock(q)

        def trial(name, case, prompt, method):
            print(name, len(prompt[0]), prompt[1], method, flush=True)
            r, _ = bench.measure(q, (case, PLAN, 4, True, 0), prompt, hz, prefill=method)
            r["prefix"] = terminal.header_state(q)
            r["prefill"] = terminal.prompt_groups(q)
            (out/(name+".json")).write_text(json.dumps(r)+"\n")
            print(name, r["visible"], r["first_s"], r["tps"], r["prefix"], flush=True)
            if len(prompt[0]) > 2048:
                require(r["prefix"][2] == 0, "stale short prefix")
            return r

        before = trial("before", "twice", short, "mix4")
        bench.match(before, anchor)
        a = trial("batch", "long", long, "mix4")
        b = trial("single", "long", long, "off")
        bench.match(a, b)
        require(a["visible"] > 128, "output did not cross the old limit")
        trial("edge", "edge", end, "mix4")
        after = trial("after", "twice", short, "mix4")
        bench.match(before, after)
        terminal.configure(q)
        terminal.prompt_groups(q, "mix4")
        q.state(state)
        print("Q4_LONG_OK", flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("out", type=Path)
    run(p.parse_args().out)
