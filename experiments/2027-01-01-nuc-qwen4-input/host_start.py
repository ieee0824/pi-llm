"""Measure only the part of the local drafter currently paid before ASK."""
from pathlib import Path
import sys
from time import monotonic

sys.path.insert(0, str(Path(__file__).resolve().parent))
from fixtures import question, terminal, require
import opencode_draft


def measure():
    d = opencode_draft.configured()
    require(d and d.policy == "utility" and opencode_draft.DEFAULT_MODEL.is_file(), "helper")
    d.target = tuple(terminal.vocabulary())
    d.enabled = True
    for k in range(4):
        start = monotonic()
        ids = terminal.encode_question(question("deque"), 8)
        encoded = monotonic()
        with d.request() as worker:
            opened = monotonic()
            require(worker is not None, "helper disabled")
            worker.prime(ids)
            primed = monotonic()
        require(d.enabled, "draft error")
        print(k + 1, len(ids), round(encoded-start,4), round(opened-encoded,4), round(primed-opened,4),
              round(primed-start,4), flush=True)


if __name__ == "__main__":
    measure()
