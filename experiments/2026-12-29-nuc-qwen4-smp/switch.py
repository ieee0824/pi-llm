"""Hand a healthy, resident Qwen4 application back to its signed LAN launcher.

The CLI only listens on the fixed private cable. QUIT releases all model
pages. This program never sends weights, resets the machine or writes the USB.
"""
import argparse
from contextlib import closing, contextmanager
import hashlib
from pathlib import Path
import re
import select
import sys
import time

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
sys.path[:0] = [str(ROOT / "nuc/lanboot"), str(HERE.parent / "2026-12-29-nuc-qwen-moe")]
import serve
import channel
from chunks import parts
from fetch import CACHE, DISK
from layout import require

OLD_SHA = "59ba304cb825ae6b8116d6d0771302c018cb9e23b114c596b76fea774d4c6f8d"
PAGE_SHA = "25d21a9846382e1c7f9e03380b77a3f4a8baa74bda668897847528d5e5487ce5"


def signed_image(path, sha):
    """Check the EFI, signer and manifest, also for a loopback-only VM."""
    blob = serve.application(path, sha)
    require(sha != OLD_SHA and b"Q4 SMP 2" in blob, "expected the guarded SMP v2 candidate")
    key = serve.signer(serve.DEFAULT)
    manifest = channel.MANIFEST.read_bytes()
    require(len(manifest) == channel.COUNT * 32
            and hashlib.sha256(manifest).hexdigest() == PAGE_SHA
            and manifest in blob, "different Q4 page manifest")
    return key, blob


def prepare(path, sha):
    """A physical handoff drops all resident weights. Require the source drive."""
    key, blob = signed_image(path, sha)
    # Only metadata here. The separate upload checks every byte against the
    # same pinned SHA-256 table at both ends of the cable.
    require(DISK.is_mount() and CACHE.stat().st_dev == DISK.stat().st_dev, "Cache missing")
    for part, _, _ in parts(CACHE):
        require(part.stat().st_dev == DISK.stat().st_dev, "shard outside Cache")
    return key, blob


def endpoints(launch, app, vm):
    a, b = launch.getsockname(), app.getsockname()
    if vm:
        require(a[0] == b[0] == "127.0.0.1" and a != b, "expected two loopback VM ports")
        return "127.0.0.1"
    require((a, b) == (serve.HOST, channel.ADDRESS) and serve.NUC == channel.PEER,
            "expected dedicated NUC listeners")
    return channel.PEER


@contextmanager
def accepted(listener, peer):
    conn, address = listener.accept()
    with conn:
        require(address[0] == peer and conn.getsockname() == listener.getsockname(),
                "unexpected endpoint")
        conn.settimeout(150)
        yield conn


def waiting(launch, app, timeout):
    ready, _, _ = select.select([launch, app], [], [], timeout)
    require(len(ready) == 1, "missing or ambiguous NUC connection")
    return ready[0]


class LauncherIO:
    """Distinguish a clean disconnect from a rejected line in serve.transfer."""
    def __init__(self, conn):
        self.conn = conn
        self.sendall = conn.sendall
        self.settimeout = conn.settimeout

    @contextmanager
    def makefile(self, mode):
        with self.conn.makefile(mode) as self.stream:
            yield self

    def readline(self, limit):
        line = self.stream.readline(limit)
        if not line:
            raise EOFError("launcher closed")
        return line  # malformed or truncated lines still fail the normal checks


def leave_old(q, vm, from_smp1, from_smp2=False, from_prefix=False, from_batch=False, from_q8=False, from_joint=False, from_block=False, from_expert=False, from_mixer=False, from_decode=False, from_line=False, from_long=False):
    """A full store is required on the NUC. The small test VM may own fewer pages."""
    from_line = from_line or from_long
    has_mixer = from_mixer or from_decode or from_line
    has_q8 = from_q8 or from_joint or from_block or from_expert or has_mixer
    n, state, wide = q.hello(vm=vm, run_check=False)
    require(vm or n == channel.COUNT, "incomplete old model")
    if not vm:
        require(q.status() == (channel.COUNT, 1, 1), "unchecked old model")
    q.memory(n)
    q.ask("Q4 CHECK", f"Q4 CHECK 80 {wide}")
    q.state(state)
    require(q.status(vm) == (n, wide, 1), "old Q4 state changed")
    # The predecessor is explicit. An unexpected image must never get QUIT.
    if from_prefix or from_batch or has_q8:
        q.ask("Q4 SMP", "Q4 SMP 2")
        require(re.fullmatch(r"Q4 PREFIX [01] (?:0 0 0|1 (?:0|16) 66813952)", q.ask("Q4 PREFIX")),
                "expected a fixed-header guest")
        if from_batch or has_q8:
            suffix = r"|qkv4|proj4" if has_q8 else ""
            if from_block or from_expert or has_mixer:
                suffix += r"|share4|quad4|both4"
            if has_mixer:
                suffix += r"|mixq4|mixb4|mix4"
            require(re.fullmatch(r"Q4 PREFILL (?:off|(?:order|reuse|pair)[24]" + suffix +
                                 r") [0-9]+ [0-9]+", q.ask("Q4 PREFILL")),
                    "expected prompt group guest")
            q.ask("Q4 Q8", "Q4 Q8 1" if has_q8 else "ERROR Q4 command")
            if has_q8:
                q.ask("Q4 JOINT", "Q4 JOINT 1" if from_joint or from_block or from_expert or has_mixer else "ERROR Q4 command")
            if from_joint or from_block or from_expert or has_mixer:
                q.ask("Q4 BLOCK4", "Q4 BLOCK4 1" if from_block or from_expert or has_mixer else "ERROR Q4 command")
            if from_block or from_expert or has_mixer:
                q.ask("Q4 EXPERT", "Q4 EXPERT 1" if from_expert or has_mixer else "ERROR Q4 command")
            if from_expert or has_mixer:
                q.ask("Q4 MIXER", "Q4 MIXER 1" if has_mixer else "ERROR Q4 command")
            if has_mixer:
                q.ask("Q4 DECODE", "Q4 DECODE 1" if from_decode or from_line else "ERROR Q4 command")
            if from_line:
                for tag in ("STREAM", "DENSE", "LINE"):
                    q.ask("Q4 "+tag, "Q4 "+tag+" 1")
                if from_long:
                    q.ask("Q4 STRIDE", "Q4 STRIDE 1")
                    q.ask("Q4 EMIT", "Q4 EMIT 1")
                    q.ask("Q4 LIMITS", "Q4 LIMITS 4096 1024")
                else:
                    q.ask("Q4 STRIDE", "ERROR Q4 command")
            elif from_decode:
                q.ask("Q4 STREAM", "ERROR Q4 command")
        else:
            q.ask("Q4 PREFILL", "ERROR Q4 command")
    elif from_smp2:
        q.ask("Q4 SMP", "Q4 SMP 2")
        q.ask("Q4 PREFIX", "ERROR Q4 command")
    else:
        q.ask("Q4 SMP", "Q4 SMP 1" if from_smp1 else "ERROR Q4 command")
    q.ask("QUIT", "BYE")
    return state, wide


def offer(launch, app, key, blob, peer, timeout, log):
    """A second offer requires a fresh launcher connection and the same frozen blob."""
    listener = waiting(launch, app, timeout)
    for attempt in (1, 2):
        require(listener is launch, "expected launcher after BYE")
        print("EFI offer", attempt, file=log, flush=True)
        try:
            with accepted(launch, peer) as conn:
                serve.transfer(LauncherIO(conn), key, blob)
        except (ConnectionError, EOFError, TimeoutError) as error:
            # Never infer VERIFIED from a child connection or retry a
            # protocol/key/digest rejection. QUIT is never repeated.
            if attempt == 2:
                raise
            print("EFI transfer interrupted", type(error).__name__, file=log, flush=True)
            listener = waiting(launch, app, timeout)
            continue
        print("EFI VERIFIED", attempt, file=log, flush=True)
        listener = waiting(launch, app, timeout)
        if listener is app:
            return
    raise ValueError("launcher returned twice before application")


def switch(launch, app, key, blob, log, *, timeout=180, vm=False, from_smp1=False, from_smp2=False,
           from_prefix=False, from_batch=False, from_q8=False, from_joint=False, from_block=False, from_expert=False, from_mixer=False, from_decode=False, from_line=False, from_long=False):
    """With both ports listening, take one old connection and leave the new app detached.

    The VM harness can pass its two lab.listen() sockets and vm=True after
    booting the old EFI. No CLI argument enables alternate addresses.
    """
    require(1 <= timeout <= 1800, "listener deadline")
    require(sum((from_smp1, from_smp2, from_prefix, from_batch, from_q8, from_joint, from_block, from_expert, from_mixer, from_decode, from_line, from_long)) <= 1,
            "ambiguous predecessor")
    from_line = from_line or from_long
    check_features(blob, from_smp2, from_prefix, from_batch, from_q8, from_joint, from_block, from_expert, from_mixer, from_decode, from_line, from_long)
    has_mixer = from_mixer or from_decode or from_line
    expects_joint = from_q8 or from_joint or from_block or from_expert or has_mixer
    peer = endpoints(launch, app, vm)
    launch.settimeout(timeout)
    app.settimeout(timeout)
    print("Q4 candidate", hashlib.sha256(blob).hexdigest(), file=log, flush=True)
    require(waiting(launch, app, timeout) is app, "no active Q4 application")
    with accepted(app, peer) as conn, closing(channel.Channel(conn, log)) as old:
        state, wide = leave_old(old, vm, from_smp1, from_smp2, from_prefix, from_batch, from_q8, from_joint, from_block, from_expert, from_mixer, from_decode, from_line, from_long)
    start = time.monotonic()
    offer(launch, app, key, blob, peer, timeout, log)
    with accepted(app, peer) as conn, closing(channel.Channel(conn, log)) as new:
        require(new.hello(vm=vm) == (0, state, wide), "unexpected new application state")
        new.ask("Q4 SMP", "Q4 SMP 2")
        if from_smp2 or from_prefix or from_batch or expects_joint:
            new.ask("Q4 PREFIX", "Q4 PREFIX 0 0 0 0")
        if from_prefix or from_batch or expects_joint:
            new.ask("Q4 PREFILL", "Q4 PREFILL off 0 0")
        if from_batch or expects_joint:
            new.ask("Q4 Q8", "Q4 Q8 1")
            new.ask("Q4 PHASE", "ERROR Q4 no stats")
        if expects_joint:
            new.ask("Q4 JOINT", "Q4 JOINT 1")
            new.ask("Q4 JOINT LAST", "ERROR Q4 no stats")
        if from_joint or from_block or from_expert or has_mixer:
            new.ask("Q4 BLOCK4", "Q4 BLOCK4 1")
        if from_block or from_expert or has_mixer:
            new.ask("Q4 EXPERT", "Q4 EXPERT 1")
            new.ask("Q4 EXPERT LAST", "ERROR Q4 no stats")
        if from_expert or has_mixer:
            new.ask("Q4 MIXER", "Q4 MIXER 1")
            new.ask("Q4 MIXER LAST", "ERROR Q4 no stats")
        if has_mixer:
            new.ask("Q4 DECODE", "Q4 DECODE 1")
            new.ask("Q4 DECODE LAST", "ERROR Q4 no stats")
        if from_decode or from_line:
            new.ask("Q4 STREAM", "Q4 STREAM 1")
            new.ask("Q4 STREAM INFO", "Q4 STREAM INFO 0 0")
        if from_line:
            for tag in ("DENSE", "LINE"):
                new.ask("Q4 "+tag, "Q4 "+tag+" 1")
                new.ask("Q4 "+tag+" INFO", "Q4 "+tag+" INFO 0")
            new.ask("Q4 STRIDE", "Q4 STRIDE 1")
            if b"Q4 EMIT 1" in blob:
                new.ask("Q4 EMIT", "Q4 EMIT 1")
                new.ask("Q4 EMIT LAST", "ERROR Q4 no stats")
        if from_long:
            new.ask("Q4 LIMITS", "Q4 LIMITS 32768 1024")
        new.ask("DETACH", "DETACHED")
    print(f"Q4_SWITCH_OK elapsed_after_bye_s={time.monotonic()-start:.3f}",
          file=log, flush=True)


def check_features(blob, from_smp2, from_prefix, from_batch=False, from_q8=False, from_joint=False, from_block=False, from_expert=False, from_mixer=False, from_decode=False, from_line=False, from_long=False):
    has_mixer = from_mixer or from_decode or from_line
    expects_joint = from_q8 or from_joint or from_block or from_expert or has_mixer
    if from_smp2 or from_prefix or from_batch or expects_joint:
        require(b"Q4 PREFIX " in blob, "missing prefix support")
    if from_prefix or from_batch or expects_joint:
        require(b"Q4 PREFILL " in blob, "missing prompt group support")
    if from_batch or expects_joint:
        require(b"Q4 Q8 1" in blob and b"Q4 PHASE " in blob, "missing Q8 probes")
    if expects_joint:
        require(b"Q4 JOINT 1" in blob and b"Q4 JOINT LAST " in blob, "missing joint counters")
    if from_joint or from_block or from_expert or has_mixer:
        require(b"Q4 BLOCK4 1" in blob, "missing four-position kernels")
    if from_block or from_expert or has_mixer:
        require(b"Q4 EXPERT 1" in blob and b"Q4 EXPERT LAST " in blob, "missing expert kernels")
    if from_expert or has_mixer:
        require(b"Q4 MIXER 1" in blob and b"Q4 MIXER LAST " in blob, "missing mixer kernels")
    if has_mixer:
        require(b"Q4 DECODE 1" in blob and b"Q4 DECODE LAST " in blob, "missing decode kernels")
    if from_decode or from_line:
        require(b"Q4 STREAM 1" in blob and b"Q4 STREAM INFO " in blob, "missing stream layouts")
    if from_line:
        for marker in (b"Q4 DENSE 1", b"Q4 LINE 1", b"Q4 STRIDE 1"):
            require(marker in blob, "missing stride feature "+marker.decode())
    if from_long:
        for marker in (b"Q4 EMIT 1", b"Q4 EMIT LAST ", b"Q4 LIMITS "):
            require(marker in blob, "missing long feature "+marker.decode())


def main():
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("efi", type=Path, help="candidate already checked in the VM")
    parser.add_argument("--sha256", required=True, help="digest from the successful VM run")
    parser.add_argument("--timeout", type=int, default=180)
    source = parser.add_mutually_exclusive_group()
    source.add_argument("--from-smp1", action="store_true", help="require the first SMP guest")
    source.add_argument("--from-smp2", action="store_true", help="require SMP 2 without PREFIX")
    source.add_argument("--from-prefix", action="store_true", help="require PREFIX without PREFILL")
    source.add_argument("--from-batch", action="store_true", help="require PREFILL without Q8")
    source.add_argument("--from-q8", action="store_true", help="require Q8 without JOINT")
    source.add_argument("--from-joint", action="store_true", help="require JOINT without BLOCK4")
    source.add_argument("--from-block", action="store_true", help="require BLOCK4 without EXPERT")
    source.add_argument("--from-expert", action="store_true", help="require EXPERT without MIXER")
    source.add_argument("--from-mixer", action="store_true", help="require MIXER without DECODE")
    source.add_argument("--from-decode", action="store_true", help="require DECODE without STREAM")
    source.add_argument("--from-line", action="store_true", help="require LINE without STRIDE")
    source.add_argument("--from-long", action="store_true", help="require EMIT and the 4096-position guest")
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--check", action="store_true", help="local preflight only, no LAN")
    mode.add_argument("--log", type=Path, help="new transcript file, perform the switch")
    args = parser.parse_args()
    key, blob = prepare(args.efi, args.sha256)
    check_features(blob, args.from_smp2, args.from_prefix, args.from_batch, args.from_q8, args.from_joint, args.from_block, args.from_expert, args.from_mixer, args.from_decode, args.from_line or args.from_long, args.from_long)
    if args.check:
        print("Q4 local preflight OK", args.sha256)
        return
    with args.log.open("x") as log, serve.listener(serve.HOST) as boot, \
            serve.listener(channel.ADDRESS) as app:
        switch(boot, app, key, blob, log, timeout=args.timeout,
               from_smp1=args.from_smp1, from_smp2=args.from_smp2, from_prefix=args.from_prefix,
               from_batch=args.from_batch, from_q8=args.from_q8, from_joint=args.from_joint, from_block=args.from_block, from_expert=args.from_expert, from_mixer=args.from_mixer, from_decode=args.from_decode, from_line=args.from_line, from_long=args.from_long)
    print("Q4 SMP ready and detached, no model uploaded.")


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, EOFError) as exc:
        sys.exit(f"Q4 switch stopped ({exc})")
