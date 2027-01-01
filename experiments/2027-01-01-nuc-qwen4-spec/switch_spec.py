"""Replace an idle Q8/PV guest with a VM-checked SPEC guest via signed RAM boot."""
import argparse
from contextlib import closing
import hashlib
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-q8-pv"))
import switch_opt
from switch_opt import channel, handoff, require, serve, switch32

PREVIOUS = "615e4a4430001dc468203a68ed90b4cb19131dfc423ba3a34d0299eda3266c1d"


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
    q.ask("Q4 OPT", "Q4 OPT 2 0" if vm else "Q4 OPT 2 770000")
    q.ask("Q4 SPEC", "ERROR Q4 command")
    q.ask("QUIT", "BYE")
    return state, wide


def verify_new(q, vm, state, wide):
    switch_opt.verify_new(q, vm, state, wide)
    q.ask("Q4 SPEC", "Q4 SPEC 0")
    q.ask("Q4 SPEC LAST", "Q4 SPEC LAST 0 0 0 0")
    q.state(state)


def candidate(blob):
    switch_opt.candidate(blob)
    require(b"Q4 SPEC " in blob and b"SPEC LAST" in blob, "missing SPEC controls")


def switch(launch, app, key, blob, log, *, vm=False, timeout=180):
    candidate(blob)
    peer = handoff.endpoints(launch, app, vm)
    require(1 <= timeout <= 1800, "listener deadline")
    launch.settimeout(timeout)
    app.settimeout(timeout)
    print("Q4 SPEC candidate", hashlib.sha256(blob).hexdigest(), file=log, flush=True)
    require(handoff.waiting(launch, app, timeout) is app, "expected idle Q8/PV guest")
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
    p.add_argument("--sha256", required=True, help="VM-verified SPEC candidate digest")
    mode = p.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true")
    mode.add_argument("--log", type=Path)
    args = p.parse_args()
    key, blob = handoff.prepare(args.efi, args.sha256)
    candidate(blob)
    if args.check:
        print("Q4 SPEC preflight OK", args.sha256)
        return
    with args.log.open("x") as log, serve.listener(serve.HOST) as boot, serve.listener(channel.ADDRESS) as app:
        switch(boot, app, key, blob, log)
    print("SPEC guest verified, detached, ready for transfer")


if __name__ == "__main__":
    main()
