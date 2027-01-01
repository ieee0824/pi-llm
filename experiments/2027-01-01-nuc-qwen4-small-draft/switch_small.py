"""Replace an idle SPEC guest with a VM-checked small draft guest via signed RAM boot."""
import argparse
from contextlib import closing
import hashlib
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-spec"))
import switch_spec
from switch_spec import channel, handoff, require, serve, switch32

PREVIOUS = "278d9d8e996de6fa8d62b008fccc21534bbf22e515a115819824bc45e6af4ffa"
DRAFT = "Q4 DRAFT 1 3"


def leave_old(q, vm):
    pages, state, wide = q.hello(vm=vm, run_check=False)
    if vm:
        require(pages == 0, "expected empty VM")
    else:
        require(pages == channel.COUNT and q.status() == (pages, 1, 1),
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
    q.ask("Q4 SPEC", "Q4 SPEC 0")
    q.ask("Q4 DRAFT", "ERROR Q4 command")
    q.ask("QUIT", "BYE")
    return state, wide


def probe(ask):
    ask("Q4 DRAFT", DRAFT)
    ask("Q4 DRAFT ASK 4 0 123", "ERROR Q4 incomplete")
    ask("Q4 SPEC", "Q4 SPEC 0")
    ask("Q4 SPEC LAST", "Q4 SPEC LAST 0 0 0 0")


def verify_new(q, vm, state, wide):
    switch_spec.verify_new(q, vm, state, wide)
    probe(q.ask)
    q.state(state)


def candidate(blob):
    switch_spec.candidate(blob)
    require(DRAFT.encode() in blob and b"Q4 invalid offer" in blob, "missing DRAFT controls")


def switch(launch, app, key, blob, log, *, vm=False, timeout=180):
    candidate(blob)
    peer = handoff.endpoints(launch, app, vm)
    require(1 <= timeout <= 1800, "listener deadline")
    launch.settimeout(timeout)
    app.settimeout(timeout)
    print("Q4 DRAFT candidate", hashlib.sha256(blob).hexdigest(), file=log, flush=True)
    require(handoff.waiting(launch, app, timeout) is app, "expected idle SPEC guest")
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
    p.add_argument("--sha256", required=True, help="VM-verified small draft candidate digest")
    mode = p.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true")
    mode.add_argument("--log", type=Path)
    args = p.parse_args()
    key, blob = handoff.prepare(args.efi, args.sha256)
    candidate(blob)
    if args.check:
        print("Q4 DRAFT preflight OK", args.sha256)
        return
    with args.log.open("x") as log, serve.listener(serve.HOST) as boot, serve.listener(channel.ADDRESS) as app:
        switch(boot, app, key, blob, log)
    print("Small draft guest verified, detached, ready for transfer")


if __name__ == "__main__":
    main()
