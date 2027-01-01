"""Hand off an idle PR #56 session guest to a VM-verified QSA guest in RAM."""
import argparse
from contextlib import closing
import hashlib
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
SESSION = HERE.parent / "2026-12-31-nuc-qwen4-session-cache"
sys.path.insert(0, str(SESSION))
import switch32
from switch32 import channel, handoff, require, serve

PREVIOUS = "7f6c0324159360210e501d38cd53c13e155fb3757ae008bb44c2e9a620c3bc91"


def leave_old(q, vm):
    pages, state, wide = q.hello(vm=vm, run_check=False)
    require(vm or (pages == channel.COUNT and q.status() == (pages, 1, 1)),
            "a healthy resident model is required")
    q.memory(pages)
    q.ask("Q4 CHECK", f"Q4 CHECK 80 {wide}")
    q.state(state)
    require(q.status(vm) == (pages, wide, 1), "changed model state")
    switch32.features(q)
    # Do not clear a live session or quit a guest that already supports QSA.
    q.ask("Q4 SESSION", "Q4 SESSION 1 2")
    q.ask("Q4 SESSION LAST", "ERROR Q4 session")
    q.ask("Q4 QSA", "ERROR Q4 command")
    q.ask("QUIT", "BYE")
    return state, wide


def verify_new(q, vm, state, wide):
    switch32.verify_new(q, vm, state, wide)
    q.ask("Q4 SESSION LAST", "ERROR Q4 session")
    q.ask("Q4 QSA", "Q4 QSA 7")
    q.ask("Q4 QSA LAST", "ERROR Q4 no stats")
    q.state(state)


def candidate(blob):
    switch32.candidate(blob)
    require(b"Q4 QSA " in blob and b"QSA LAST" in blob, "missing QSA support")


def switch(launch, app, key, blob, log, *, vm=False, timeout=180):
    candidate(blob)
    peer = handoff.endpoints(launch, app, vm)
    require(1 <= timeout <= 1800, "listener deadline")
    launch.settimeout(timeout)
    app.settimeout(timeout)
    print("Q4 QSA candidate", hashlib.sha256(blob).hexdigest(), file=log, flush=True)
    require(handoff.waiting(launch, app, timeout) is app, "expected idle session guest")
    with handoff.accepted(app, peer) as conn, closing(channel.Channel(conn, log)) as old:
        state, wide = leave_old(old, vm)
    start = time.monotonic()
    handoff.offer(launch, app, key, blob, peer, timeout, log)
    with handoff.accepted(app, peer) as conn, closing(channel.Channel(conn, log)) as new:
        verify_new(new, vm, state, wide)
        new.ask("DETACH", "DETACHED")
    print(f"Q4_SWITCH_OK elapsed_after_bye_s={time.monotonic()-start:.3f}", file=log, flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("efi", type=Path)
    parser.add_argument("--sha256", required=True, help="VM-verified QSA candidate digest")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true")
    mode.add_argument("--log", type=Path)
    args = parser.parse_args()
    key, blob = handoff.prepare(args.efi, args.sha256)
    candidate(blob)
    if args.check:
        print("Q4 QSA preflight OK", args.sha256)
        return
    with args.log.open("x") as log, serve.listener(serve.HOST) as boot, serve.listener(channel.ADDRESS) as app:
        switch(boot, app, key, blob, log)
    print("QSA guest verified, detached, ready for transfer")


if __name__ == "__main__":
    main()
