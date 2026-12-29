"""Cold resets through the actual runtime service in one isolated QEMU."""
import argparse
from contextlib import nullcontext
import hashlib
from pathlib import Path
import sys
import time
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-28-nuc-efi-lan"))
import vm
from vm import serve, check
import restart


def exercise(app, key, stale, skipped_first):
    with vm.accepted(app) as conn, conn.makefile("rb") as f:
        state = restart.status(conn, f)
        observed = None
        if skipped_first:
            check(state.current != state.first, "expected a skipped boot option")
            observed = f"{state.current:04x}/{state.first:04x}"
            for req in ("RESTART COLD 0",f"RESTART COLD 0 OBSERVED {state.first:04x}/{state.current:04x}"):
                check(restart.ask(conn,f,req)=="ERROR restart-not-ready", "unconfirmed boot accepted")
            print("rejected missing and reversed boot pair",flush=True)
        check(state.allowed(0,observed), "wrong USB option or unclean lab")
        check(restart.ask(conn,f,"RESTART COLD 1") == "ERROR restart-not-ready", "wrong count")
        for bad in ("missing", "wrong-key", "previous"):
            q = restart.ask(conn,f,"RESTART COLD 0" + (f" OBSERVED {observed}" if observed else ""))
            valid = restart.signature(q,key,state,observed)
            if bad == "missing":
                invalid_signature = bytes(64)
            elif bad == "wrong-key":
                invalid_signature = serve.Ed25519PrivateKey.generate().sign(b"not a reset")
            else:
                invalid_signature = stale
                check(stale and invalid_signature != valid, "challenge must change")
            if stale is None:
                stale = valid
            conn.sendall(invalid_signature)
            check(restart.line(f) == "ERROR restart-denied", "unexpected authorization")
            check(restart.ask(conn,f,"PING") == "PONG", "cannot resume after denial")
            print("rejected", bad, flush=True)
        restart.issue(conn,f,state,0,key,observed)
        return stale, observed


def cli_reset(a, boot, app, observed):
    # Run the Mac entry point against the two isolated, pre-bound loopback
    # sockets. Neither fixed LAN address is ever bound in this test.
    sockets = {serve.HOST: boot, restart.HOST: app}
    def local_listener(addr):
        return nullcontext(sockets[addr])
    args = ["--restart","0","--next-efi",a.after[0],"--sha256",a.after[1],"--timeout","60"]
    if observed is not None:
        args += ["--observed-boot",observed]
    with patch.object(serve,"DEFAULT",a.keys), patch.object(serve,"NUC","127.0.0.1"), \
            patch.object(serve,"listener",side_effect=local_listener):
        restart.main(args)
    print("RESET_CLI_OK", flush=True)


def run(a):
    key = serve.signer(a.keys)
    files = [a.stage/"EFI/BOOT/BOOTX64.EFI", a.stage/"nuc.cfg"]
    check(files[1].read_bytes() == b"ram tcp 10.0.2.15 10.0.2.100 24041\n","wrong profile")
    blob, other = [serve.application(Path(path), digest) for path,digest in (a.restart,a.after)]
    public = key.public_key().public_bytes_raw()
    check(public in files[0].read_bytes() and public in blob and blob != other, "unexpected pairing")
    def hashes():
        return [hashlib.sha256(p.read_bytes()).hexdigest() for p in files]
    before = hashes()
    stale = None
    with vm.listen() as boot, vm.listen() as app, vm.vm(
            a.stage, boot, app, a.console, reboot=True, skipped_first=a.skipped_first):
        for n in range(3):
            with vm.accepted(boot) as conn:
                if n:
                    print(f"launcher_after_reset={n} seconds={time.monotonic()-start:.3f}", flush=True)
                serve.transfer(conn,key,blob if n<2 else other)
            if n == 2:
                vm.program(app,True)
                break
            if n == 1 and a.cli:
                cli_reset(a,boot,app,observed)
                vm.program(app,True)
                break
            stale, observed = exercise(app,key,stale,a.skipped_first)
            start = time.monotonic()
        with vm.accepted(boot) as conn, conn.makefile("rb") as f:
            serve.challenge(f,key)
    console = a.console.read_bytes()
    check(console.count(b"BdsDxe: starting Boot")==3 and
          console.count(b"PILLM LAN waiting for signed EFI")==4, "wrong number of firmware starts")
    check(hashes()==before, "read-only USB changed")
    print("USB unchanged", *before)
    print("RESET_VM_OK resets=2 images=3 starts=3", flush=True)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--cli",action="store_true",help="exercise --next-efi on the second reset")
    p.add_argument("--skipped-first",action="store_true")
    p.add_argument("stage", type=Path)
    p.add_argument("keys", type=Path)
    p.add_argument("console", type=Path)
    for name in ("restart","after"):
        p.add_argument("--"+name, nargs=2, required=True, metavar=("EFI","SHA256"))
    run(p.parse_args())
