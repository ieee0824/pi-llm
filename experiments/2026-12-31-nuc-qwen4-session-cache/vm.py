"""Model-free SESSION checks. Use only private serial PTYs and a loopback QEMU.

The QEMU launcher uses an in-memory signing key generated for this run.
The two tested applications are the same binaries used on the board.
"""
import argparse
import hashlib
import os
from pathlib import Path
import subprocess
import sys
from types import SimpleNamespace

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
BUILD = ROOT / "build/nuc/qwen-moe/smp"
sys.path[:0] = [str(HERE.parent / d) for d in (
    "2026-12-31-nuc-qwen4-32k", "2026-12-29-nuc-qwen4-smp",
    "2026-12-29-nuc-qwen-moe", "2026-12-28-nuc-efi-lan",
)]
# Import the prior loopback VM harness before adding this directory to sys.path.
import vm_switch
from bochs32 import exercise, check as prior, TGL
from layout import require

PREVIOUS = "de88c5efeab19ab265536e6ecb5ecda670f60da1d51a7e32cbd5412d6b507f49"
SCOPE = "0123456789abcdef" * 2


def protocol(ask):
    ask("Q4 SESSION", "Q4 SESSION 1 2")
    ask("Q4 SESSION CLEAR", "Q4 SESSION CLEARED")
    ask("Q4 SESSION LAST", "ERROR Q4 session")
    for invalid in (
        "", f"{SCOPE} 64", f"{SCOPE} 64 1 extra", f"{SCOPE} 064 2",
        f"{SCOPE} 0 1", f"{SCOPE} 32769 1", f"{SCOPE} 64 0", f"{SCOPE} 64 3",
        f"{SCOPE[:-1]} 64 2", f"{SCOPE}0 64 2", f"{SCOPE.upper()} 64 2",
        f"{SCOPE[:-1]}z 64 2",
    ):
        ask("Q4 SESSION USE " + invalid, "ERROR Q4 session")
    for body_end, slots in ((1, 1), (4059, 2), (32768, 1)):
        ask(f"Q4 SESSION USE {SCOPE} {body_end} {slots}", "Q4 SESSION READY")
        # Even a valid reservation cannot bypass the weight check.
        ask("Q4 ASK 1 0 123", "ERROR Q4 incomplete")
        ask("Q4 SESSION LAST", "ERROR Q4 session")
    ask(f"Q4 SESSION USE {SCOPE} 64 2", "Q4 SESSION READY")
    ask("PING", "PONG")
    ask("Q4 SESSION CLEAR", "Q4 SESSION CLEARED")
    ask("Q4 SESSION LAST", "ERROR Q4 session")


def serial_check(ask, cpu):
    prior(ask, cpu)
    protocol(ask)


def tcp_check(q):
    protocol(q.ask)
    q.ask(f"Q4 SESSION USE {SCOPE} 32761 2", "Q4 SESSION READY")
    q.ask("Q4 ASK 1 0" + " 248319"*32768, "ERROR Q4 incomplete")
    q.ask("PING", "PONG")
    q.ask("Q4 SESSION LAST", "ERROR Q4 session")


def qemu(args):
    sys.path.insert(0, str(HERE))
    import switch32

    key = vm_switch.lab.serve.Ed25519PrivateKey.generate()
    public = args.out / "public"
    with public.open("xb") as f:
        f.write(key.public_key().public_bytes_raw())
    stage = args.out / "stage"
    subprocess.run(["make", "-j1", "nuc-lanboot",
                    f"NUC_LANBOOT_PUBLIC={public}",
                    f"NUC_LANBOOT_DIR={BUILD/'session-vm-loader'}",
                    f"NUC_LANBOOT_ESP={stage}"], cwd=ROOT, check=True,
                   env={**os.environ, "CARGO_NET_OFFLINE": "true"})
    require((stage / "nuc.cfg").read_bytes() == b"ram tcp 10.0.2.15 10.0.2.100 24041\n",
            "wrong loopback VM configuration")
    # from_long activates the existing 32K command, SMP and boundary tests.
    # Only the predecessor handshake differs for the 32K-to-SESSION switch.
    options = SimpleNamespace(stage=stage, old=args.old, old_sha=args.old_sha,
                              new=args.efi, sha=args.sha, console=args.out/"switch.console",
                              log=args.out/"switch.log", from_line=True, from_long=True,
                              expect_emit=True, from_q8=False, from_joint=False,
                              from_block=False, from_expert=False, from_mixer=False,
                              from_decode=False, from_batch=False, from_smp2=False,
                              from_prefix=False)
    vm_switch.run(options, vm_key=key, handoff=switch32.switch, extra=tcp_check)
    require("Q4 SESSION TEST 66158592" in options.log.read_text().splitlines(),
            "missing full decoder checkpoint round trip in QEMU")


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("efi", type=Path)
    p.add_argument("sha")
    p.add_argument("out", type=Path)
    p.add_argument("--only", choices=("bochs", "qemu"))
    p.add_argument("--bochs", type=Path, default=ROOT/"build/nuc/25/bochs")
    p.add_argument("--old", type=Path, default=BUILD/"ctx32b/esp/EFI/BOOT/BOOTX64.EFI")
    p.add_argument("--old-sha", default=PREVIOUS)
    args = p.parse_args()
    args.out = args.out.resolve()
    args.out.mkdir(parents=True, exist_ok=False)
    require(hashlib.sha256(args.efi.read_bytes()).hexdigest() == args.sha, "different EFI")
    if args.only != "bochs":
        qemu(args)
    if args.only != "qemu":
        for cpu in (TGL, "corei7_skylake_x"):
            exercise(args.bochs, args.efi, args.out/cpu, cpu, swap=True, extra=serial_check,
                     timeout=900)
    require(hashlib.sha256(args.efi.read_bytes()).hexdigest() == args.sha, "EFI changed")
    print("Q4_SESSION_VM_OK", args.only or "both", args.sha, flush=True)


if __name__ == "__main__":
    main()
