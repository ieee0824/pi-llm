"""Prepare the same four-lane layout as the control, once after RAM transfer."""
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from profile_input import COUNT, METHOD, PLAN, STATE, client, require, terminal


def prepare():
    with client(timeout=30) as q:
        require(q.hello() == (COUNT, STATE, 1), "resident model required")
        q.ask("Q4 SESSION LAST", "ERROR Q4 session")
        q.ask("Q4 BATCH", "Q4 BATCH 4 0")
        q.ask("Q4 QSA", "Q4 QSA 7")
        q.ask("Q4 SPEC", "Q4 SPEC 0")
        q.ask("Q4 DRAFT", "Q4 DRAFT 1 3")
        print("before", q.memory(COUNT), flush=True)
        require(terminal.configure(q, q8=PLAN, prefill=METHOD) == (2, METHOD), "layout")
        terminal.prefer_large_projections(q)
        terminal.header_state(q, "ON")
        terminal.prompt_groups(q, METHOD)
        q.ask("Q4 OPT", "Q4 OPT 2 770000")
        require(terminal.cpu_mode(q) == (2, (PLAN, 4, 0)) and q.status() == (COUNT, 1, 1),
                "incomplete setup")
        q.state(STATE)
        print("after", q.memory(COUNT), flush=True)
    print("INPUT_RESIDENT_OK")


if __name__ == '__main__':
    prepare()
