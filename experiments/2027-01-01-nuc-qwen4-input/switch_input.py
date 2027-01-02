"""Replace an idle predecessor with a VM-checked input guest via signed RAM boot."""
import argparse
from contextlib import closing
import hashlib
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2027-01-01-nuc-qwen4-small-draft"))
import switch_small
from switch_small import channel, handoff, require, serve, switch32

PREVIOUS = "f242b1a037234f112daa75e4ca359ae11b8cfd3d7ee194f14de700d19817d0cc"
FIRST = "d9f79748f8c502fdfdf5871e72ec2a1f007f18cea9534b786afe0652b9fc009d"
SECOND = "a0792d0e62d4190391788f836dab4c1e267553a5e5eab981b6c73598b995856f"
INDEXED = "710723c33dfd38dd74d8d6b80e3eb9393d373c4ef94668df5de3af60bc1a90d0"
DRAFT = "Q4 DRAFT 1 3"
INDEX = "Q4 INDEX 1 2051"


def leave_old(q, vm, *, index=False, dot=False):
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
    q.ask("Q4 DRAFT", DRAFT)
    if index or dot:
        q.ask("Q4 BATCH", "Q4 BATCH 4 0" if vm else "Q4 BATCH 16 127")
        guide = q.guide_state()
        require(guide is not None and (not vm or not guide), "unexpected public header")
        q.ask("Q4 INDEX", INDEX if dot else "ERROR Q4 command")
        if dot:
            q.ask("Q4 DOT", "ERROR Q4 command")
    else:
        require(q.ask("Q4 BATCH") in ("ERROR Q4 command", "Q4 BATCH 4 0"), "unknown or tuned guest")
        q.ask("Q4 GUIDE", "ERROR Q4 command")
    q.ask("QUIT", "BYE")
    return state, wide


def probe(ask, wide):
    ask("Q4 BATCH", "Q4 BATCH 4 0")
    ask("Q4 BATCH LAST", "ERROR Q4 no stats")
    ask("Q4 GUIDE", "Q4 GUIDE 1 256 0")
    ask("Q4 BATCH TEST", "Q4 BATCH TEST 5760" if wide else "ERROR Q4 config")


def verify_new(q, vm, state, wide, *, index=False, dot=False):
    switch_small.verify_new(q, vm, state, wide)
    probe(q.ask, wide)
    if index or dot:
        q.ask("Q4 INDEX", INDEX)
    if dot:
        q.ask("Q4 DOT", "Q4 DOT 0")
        q.ask("Q4 DOT LAST", "ERROR Q4 no stats")
    q.state(state)
    require(q.status(vm) == (0, wide, 1), "incorrect status after input test")


def candidate(blob, *, index=False, dot=False):
    switch_small.candidate(blob)
    require(b"Q4 BATCH " in blob and b"Q4 input probe" in blob and b"Q4 GUIDE 1 " in blob, "missing BATCH controls")
    require((b"Q4 INDEX 1 " in blob) == (index or dot), "wrong session index version")
    require(not (index and dot) and (b"Q4 DOT LAST " in blob) == dot, "wrong joint dot version")


def switch(launch, app, key, blob, log, *, vm=False, timeout=180, index=False, dot=False):
    candidate(blob, index=index, dot=dot)
    peer = handoff.endpoints(launch, app, vm)
    require(1 <= timeout <= 1800, "listener deadline")
    launch.settimeout(timeout)
    app.settimeout(timeout)
    print("Q4 BATCH candidate", hashlib.sha256(blob).hexdigest(), file=log, flush=True)
    require(handoff.waiting(launch, app, timeout) is app, "expected idle predecessor")
    with handoff.accepted(app, peer) as conn, closing(channel.Channel(conn, log)) as old:
        state, wide = leave_old(old, vm, index=index, dot=dot)
    start = time.monotonic()
    handoff.offer(launch, app, key, blob, peer, timeout, log)
    with handoff.accepted(app, peer) as conn, closing(channel.Channel(conn, log)) as new:
        verify_new(new, vm, state, wide, index=index, dot=dot)
        new.ask("DETACH", "DETACHED")
    print(f"Q4_SWITCH_OK elapsed_after_bye_s={time.monotonic()-start:.3f}", file=log, flush=True)


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("efi", type=Path)
    p.add_argument("--sha256", required=True, help="VM-verified input candidate digest")
    source = p.add_mutually_exclusive_group()
    source.add_argument("--dot", action="store_true", help="indexed sessions to joint dots only")
    source.add_argument("--index", action="store_true", help="input2 to indexed sessions only")
    mode = p.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true")
    mode.add_argument("--log", type=Path)
    args = p.parse_args()
    key, blob = handoff.prepare(args.efi, args.sha256)
    candidate(blob, index=args.index, dot=args.dot)
    if args.check:
        print("Q4 BATCH preflight OK", args.sha256)
        return
    marker = "Q4_DOT_VM_OK both" if args.dot else (
        "Q4_INDEX_VM_OK both" if args.index else "Q4_INPUT_VM_OK both")
    for filename, marker in [("vm.log", marker), ("boot.log", "Q4_VM_OK")]:
        require(f"{marker} {args.sha256}" in (args.log.parent / filename).read_text().splitlines(),
                "missing same-image VM check")
    with args.log.open("x") as log, serve.listener(serve.HOST) as boot, serve.listener(channel.ADDRESS) as app:
        switch(boot, app, key, blob, log, index=args.index, dot=args.dot)
    print("Input guest verified, detached, ready for transfer")


if __name__ == "__main__":
    main()
