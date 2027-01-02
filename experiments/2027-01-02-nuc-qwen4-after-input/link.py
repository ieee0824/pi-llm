"""Idle connection timings. No prompts, mode changes, or session operations."""
from contextlib import contextmanager
import json
from pathlib import Path
import sys
from time import monotonic, sleep
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
from probe import COUNT, STATE, client, require, terminal


def measure():
    last = None
    rows = []
    for delay in (None, 0., .4, 1.2, 1.2, .4, 0.):
        entry = dict(delay=delay)

        @contextmanager
        def observed(**kwargs):
            start = monotonic()
            with client(**kwargs) as q:
                require("accept_s" not in entry, "unexpected reconnect")
                entry["accepted"] = monotonic()
                entry["accept_s"] = entry["accepted"]-start
                entry["idle_s"] = start-last if last else None
                yield q

        if delay:
            sleep(delay)
        with patch.object(terminal, "client", observed), terminal.OpenCodeLink() as link:
            with link.connection() as (q, hello):
                entry["hello_s"] = monotonic()-entry.pop("accepted")
                require(hello == (COUNT, STATE, 1) and q.guide_state(), "different guest")
                q.ask("Q4 SESSION LAST", "ERROR Q4 session")
            t = monotonic()
            with link.connection() as (same, status):
                entry["probe_s"] = monotonic()-t
                require(q is same and status == hello, "socket changed")
        last = monotonic()
        rows.append(entry)
        print(entry, flush=True)
    return rows


if __name__ == "__main__":
    with Path(sys.argv[1]).open("x") as f:
        json.dump(measure(), f, indent=2)
        f.write("\n")
