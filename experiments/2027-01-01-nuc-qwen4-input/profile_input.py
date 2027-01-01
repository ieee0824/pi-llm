"""Measure first prediction on a resident 4-lane guest. No model text leaves the host."""
import json
from pathlib import Path
import secrets
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / '2027-01-01-nuc-qwen4-bottleneck'))
from analyze import breakdown, trace
from trace_nuc import (COUNT, METHOD, PLAN, STATE, client, measure, prompts, require,
                       save, terminal)
from board import points, digest


def ready(q):
    require(q.hello() == (COUNT, STATE, 1) and q.session_supported()
            and terminal.cpu_mode(q) == (2, (PLAN, 4, 0))
            and terminal.prompt_groups(q)[0] == METHOD and terminal.header_state(q)[0] == 1
            and q.ask("Q4 QSA") == "Q4 QSA 7" and q.ask("Q4 OPT") == "Q4 OPT 2 770000"
            and q.ask("Q4 SPEC") == "Q4 SPEC 0", "unexpected guest")
    q.ask("Q4 SESSION LAST", "ERROR Q4 session")


def run(raw, path):
    d = json.loads((raw / '2025B.json').read_text())["result"]
    cases = [('2025B', d['input']), ('dev4k', prompts('dev4k')['seed'][0])]
    require(not path.exists() and len(d['input']) == 471, "input or destination")
    answers = {digest(d['input']): [tuple(d["tokens"][0])]}
    rows = []
    with client(timeout=20) as q:
        ready(q)
        try:
            for name, ids in cases:
                require(q.clear_session(), "cleanup")
                scope = secrets.token_hex(16)
                for skip in (0, points(ids, 2)[0]):
                    row = measure(q, (name, ids, 1, skip), scope, {}, answers)
                    rows.append(row)
                    save(path, rows)
                    print({k: round(v, 2) for k,v in breakdown(row)['first_ms'].items()}, flush=True)
        finally:
            require(q.clear_session(), "cleanup")
            q.state(STATE)
        require(q.status() == (COUNT, 1, 1), "completion")
        q.ask("Q4 SESSION LAST", "ERROR Q4 session")


if __name__ == '__main__':
    run(*map(Path, sys.argv[1:]))
