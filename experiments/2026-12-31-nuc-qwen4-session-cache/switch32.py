"""One signed RAM handoff from the healthy pre-session 32K guest."""
import argparse
from contextlib import closing
import hashlib
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen4-smp"))
import switch as handoff
from switch import channel, require, serve

SLOT_BYTES = 66_158_592


def features(q):
    q.ask("Q4 LIMITS", "Q4 LIMITS 32768 1024")
    q.ask("Q4 SMP", "Q4 SMP 2")
    for name in "Q8 JOINT BLOCK4 EXPERT MIXER DECODE STREAM DENSE LINE STRIDE EMIT".split():
        q.ask("Q4 " + name, "Q4 " + name + " 1")


def leave_old(q, vm):
    pages, state, wide = q.hello(vm=vm, run_check=False)
    require(vm or (pages == channel.COUNT and q.status() == (pages, 1, 1)),
            "a healthy resident model is required")
    q.memory(pages)
    q.ask("Q4 CHECK", f"Q4 CHECK 80 {wide}")
    q.state(state)
    require(q.status(vm) == (pages, wide, 1), "changed model state")
    features(q)
    q.ask("Q4 SESSION", "ERROR Q4 command")
    q.ask("QUIT", "BYE")
    return state, wide


def verify_new(q, vm, state, wide):
    require(q.hello(vm=vm) == (0, state, wide), "new guest identity")
    features(q)
    q.ask("Q4 PREFIX", "Q4 PREFIX 0 0 0 0")
    q.ask("Q4 PREFILL", "Q4 PREFILL off 0 0")
    q.ask("Q4 SESSION", "Q4 SESSION 1 2")
    q.ask("Q4 SESSION TEST", f"Q4 SESSION TEST {SLOT_BYTES}")
    q.state(state)
    q.ask("Q4 SESSION CLEAR", "Q4 SESSION CLEARED")
    require(q.status(vm) == (0, wide, 1), "changed probe state")


def candidate(blob):
    handoff.check_features(blob, False, False, from_line=True, from_long=True)
    require(b"Q4 SESSION 1 2" in blob and b"Q4 SESSION READY" in blob, "missing session support")


def switch(launch, app, key, blob, log, *, vm=False, timeout=180):
    candidate(blob)
    peer = handoff.endpoints(launch, app, vm)
    require(1 <= timeout <= 1800, "listener deadline")
    launch.settimeout(timeout)
    app.settimeout(timeout)
    print("Q4 candidate", hashlib.sha256(blob).hexdigest(), file=log, flush=True)
    require(handoff.waiting(launch, app, timeout) is app, "expected 32K guest")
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
    parser.add_argument("--sha256", required=True, help="VM-verified candidate digest")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true")
    mode.add_argument("--log", type=Path)
    args = parser.parse_args()
    key, blob = handoff.prepare(args.efi, args.sha256)
    candidate(blob)
    if args.check:
        print("Q4 session preflight OK", args.sha256)
        return
    with args.log.open("x") as log, serve.listener(serve.HOST) as boot, serve.listener(channel.ADDRESS) as app:
        switch(boot, app, key, blob, log)
    print("32K session guest verified, detached, ready for transfer")


if __name__ == "__main__":
    main()
