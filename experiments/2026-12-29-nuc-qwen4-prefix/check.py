"""Before uploading the new image's weights, check the exact resident CPU extension."""
import argparse
import json
from pathlib import Path
import sys

HERE=Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen4-smp"))
from paired import prefix, SNAP
from probes import client, hello, probe, require
from analyze import Replay


def check(q, batch=False):
    start = hello(q, 0)
    require(not start["runtime"], "already initialized")
    prefix(q, "", False, False, False)
    q.ask("Q4 PREFIX TEST", f"Q4 PREFIX TEST {SNAP}")
    q.state()
    prefix(q, "ON", True, False, False)
    prefix(q, "CLEAR", False, False, False)
    q.ask("Q4 MODE sfast 4 0", "ERROR Q4 pack required")
    a = probe(q, "pfast", 4, "pages")
    b = probe(q, "sfast", 4, "pages")
    require(a["jobs"] == b["jobs"] and a["work"] == b["work"], "different job split")
    require(b["entered"] == [a["entered"][0] + 1] + a["entered"][1:], "one seed pass on BSP")
    extra = {}
    if batch:
        q.ask("Q4 PREFILL", "Q4 PREFILL off 0 0")
        q.ask("Q4 PREFILL pair4", "ERROR Q4 prefill")
        q.ask("Q4 PREFILL pair8", "ERROR Q4 prefill")
        for m in ("pfast", "sfast"):
            extra[m] = probe(q, m, 4, "prefill")
    end = q.memory(0)
    require(not end["runtime"] and end["free_bytes"] + (1 << 20) >= start["free_bytes"],
            "unexpected memory retained")
    return dict(before=start, after=end, previous=a, candidate=b, **extra)


if __name__ == "__main__":
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("path", type=Path)
    p.add_argument("--run",action="store_true")
    p.add_argument("--batch", action="store_true", help="also check the shared QKVZ projection")
    a=p.parse_args()
    if a.run:
        with a.path.open("x") as log, client(150, log) as q:
            report=check(q, a.batch)
    replay = Replay(a.path)
    data=check(replay, a.batch)
    replay.end()
    if a.run:
        require(data==report, "replay")
    print(json.dumps(data,indent=2))
    print("Q4_TEMPLATE_OK")
