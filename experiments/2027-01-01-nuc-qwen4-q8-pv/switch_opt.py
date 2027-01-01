"""Replace an idle QSA guest with a VM-checked Q8/PV guest via signed RAM boot."""
import argparse
from contextlib import closing
import hashlib
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-qsa"))
import switch_qsa
from switch_qsa import channel, handoff, require, serve, switch32

PREVIOUS = "606e39f38126f49c01646dcbd078f3ed589b82ba516364ccb609a31d1f8c9e3d"


def leave_old(q, vm):
    pages, state, wide = q.hello(vm=vm, run_check=False)
    require(vm or (pages == channel.COUNT and q.status() == (pages, 1, 1)),
            "a healthy resident model is required")
    q.memory(pages)
    q.ask("Q4 CHECK", f"Q4 CHECK 80 {wide}")
    q.state(state)
    require(q.status(vm) == (pages, wide, 1), "changed model state")
    switch32.features(q)
    # A mode change could invalidate a live session. Only query the old guest.
    q.ask("Q4 SESSION", "Q4 SESSION 1 2")
    q.ask("Q4 SESSION LAST", "ERROR Q4 session")
    q.ask("Q4 QSA", "Q4 QSA 7")
    q.ask("Q4 OPT", "ERROR Q4 command")
    q.ask("QUIT", "BYE")
    return state, wide


def verify_new(q, vm, state, wide):
    switch_qsa.verify_new(q, vm, state, wide)
    q.ask("Q4 OPT", "Q4 OPT 2 0")
    q.ask("Q4 OPT LAST", "ERROR Q4 no stats")
    q.state(state)


def candidate(blob):
    switch_qsa.candidate(blob)
    require(b"Q4 OPT " in blob and b"OPT LAST" in blob, "missing Q8/PV controls")


def switch(launch, app, key, blob, log, *, vm=False, timeout=180):
    candidate(blob)
    peer = handoff.endpoints(launch, app, vm)
    require(1 <= timeout <= 1800, "listener deadline")
    launch.settimeout(timeout)
    app.settimeout(timeout)
    print("Q4 OPT candidate", hashlib.sha256(blob).hexdigest(), file=log, flush=True)
    require(handoff.waiting(launch, app, timeout) is app, "expected idle QSA guest")
    with handoff.accepted(app, peer) as conn, closing(channel.Channel(conn, log)) as old:
        state, wide = leave_old(old, vm)
    start = time.monotonic()
    handoff.offer(launch, app, key, blob, peer, timeout, log)
    with handoff.accepted(app, peer) as conn, closing(channel.Channel(conn, log)) as new:
        verify_new(new, vm, state, wide)
        new.ask("DETACH", "DETACHED")
    print(f"Q4_SWITCH_OK elapsed_after_bye_s={time.monotonic()-start:.3f}", file=log, flush=True)


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("efi", type=Path)
    p.add_argument("--sha256", required=True, help="VM-verified Q8/PV candidate digest")
    mode = p.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true")
    mode.add_argument("--log", type=Path)
    args = p.parse_args()
    key, blob = handoff.prepare(args.efi, args.sha256)
    candidate(blob)
    if args.check:
        print("Q4 OPT preflight OK", args.sha256)
        return
    with args.log.open("x") as log, serve.listener(serve.HOST) as boot, serve.listener(channel.ADDRESS) as app:
        switch(boot, app, key, blob, log)
    print("Q8/PV guest verified, detached, ready for transfer")


if __name__ == "__main__":
    main()
