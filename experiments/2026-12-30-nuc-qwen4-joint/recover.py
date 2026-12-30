"""Repeat only the recorded h/j recovery actions. No model transfer, reset or USB writes."""
import argparse
from contextlib import closing
import hashlib
from pathlib import Path
import sys
import time

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen4-smp"))
from switch import (LauncherIO, accepted, channel, check_features, endpoints, offer, prepare,
                    require, serve, waiting)

# These are the actual VM-tested binaries for this experiment.
H = "6d0bc6854a55b3a99c4fb8883db0ed06dd7a8885ae4ec77223c88dd3ca719737"
J = "1b9501cd2436c1a2982b1e4c47083c837b51cf67ea8a4d1a5f1c4da2349361c6"
FAILED = ["> QUIT", "BYE", "EFI offer 1", "EFI VERIFIED 1", "EFI offer 2", "EFI VERIFIED 2"]


def prerequisite(lines, from_empty):
    if from_empty:
        require(len(lines) > 2 and lines[0] == f"Q4 recovery {H}"
                and lines[-1].startswith("Q4_RECOVERY_OK ") and lines[-2] == "DETACHED"
                and "Q4 STATUS 1 1 0 491 0 32897838496 1 0" in lines, "not the empty control log")
    else:
        require(len(lines) > 6 and lines[0] == f"Q4 candidate {J}"
                and lines[-6:] == FAILED and lines.count("BYE") == 1
                and lines.count(channel.STATE) == 2, "not the original interrupted switch")


def verify_empty(q, joint, leaving=False):
    require(q.hello() == (0, channel.STATE, 1), "Q4 guest not empty or wrong CPU state")
    if leaving:
        require(not joint and not q.memory(0)["runtime"], "expected no workspace")
    q.ask("Q4 SMP", "Q4 SMP 2")
    q.ask("Q4 PREFIX", "Q4 PREFIX 0 0 0 0")
    q.ask("Q4 PREFILL", "Q4 PREFILL off 0 0")
    q.ask("Q4 Q8", "Q4 Q8 1")
    q.ask("Q4 PHASE", "ERROR Q4 no stats")
    q.ask("Q4 JOINT", "Q4 JOINT 1" if joint else "ERROR Q4 command")
    if joint:
        q.ask("Q4 JOINT LAST", "ERROR Q4 no stats")
    if leaving:
        q.ask("QUIT", "BYE")
    else:
        q.ask("DETACH", "DETACHED")


def run(boot, app, key, blob, log, *, from_empty, timeout=150):
    sha = hashlib.sha256(blob).hexdigest()
    require(sha == J or (sha == H and not from_empty), "unknown recovery image")
    check_features(blob, False, False, from_batch=sha == H, from_q8=sha == J)
    peer = endpoints(boot, app, False)
    boot.settimeout(timeout)
    app.settimeout(timeout)
    if from_empty:
        print("Q4 candidate", sha, file=log, flush=True)
        require(waiting(boot, app, timeout) is app, "expected the control application")
        with accepted(app, peer) as conn, closing(channel.Channel(conn, log)) as q:
            verify_empty(q, False, leaving=True)
        start = time.monotonic()
        offer(boot, app, key, blob, peer, timeout, log)
        label = "Q4_SWITCH_OK elapsed_after_bye_s"
    else:
        start = time.monotonic()
        print("Q4 recovery", sha, file=log, flush=True)
        require(waiting(boot, app, timeout) is boot, "expected the launcher")
        print("EFI recovery offer", file=log, flush=True)
        with accepted(boot, peer) as conn:
            serve.transfer(LauncherIO(conn), key, blob)
        print("EFI recovery VERIFIED", file=log, flush=True)
        require(waiting(boot, app, timeout) is app, "launcher returned without the child")
        label = "Q4_RECOVERY_OK elapsed_s"
    with accepted(app, peer) as conn, closing(channel.Channel(conn, log)) as q:
        verify_empty(q, sha == J)
    print(f"{label}={time.monotonic()-start:.3f}", file=log, flush=True)


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("image", type=Path)
    p.add_argument("--sha256", required=True, choices=(H, J))
    p.add_argument("--after", required=True, type=Path, help="previous local handoff log")
    p.add_argument("--log", required=True, type=Path)
    p.add_argument("--from-empty-control", action="store_true", help="quit only an empty h control")
    args = p.parse_args()
    prerequisite(args.after.read_text().splitlines(), args.from_empty_control)
    key, blob = prepare(args.image, args.sha256)
    with args.log.open("x") as log, serve.listener(serve.HOST) as boot, \
            serve.listener(channel.ADDRESS) as app:
        run(boot, app, key, blob, log, from_empty=args.from_empty_control)


if __name__ == "__main__":
    main()
