"""Q8/PV-to-SPEC loopback handoff, followed by serial TGL and SKX checks."""
import argparse
import hashlib
import os
from pathlib import Path
import subprocess
import sys
from types import SimpleNamespace

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import switch_spec
from switch_spec import PREVIOUS, require
import vm_opt
from vm_opt import BUILD, TGL, session

DEFAULT = "Q4 SPEC 0"
EMPTY = "Q4 SPEC LAST 0 0 0 0"


def settings(ask):
    ask("Q4 SPEC", DEFAULT)
    ask("Q4 SPEC LAST", EMPTY)
    for mode in range(6):
        value = f"Q4 SPEC {mode}"
        ask(value, value)
        ask("Q4 SPEC", value)
        ask("Q4 SPEC LAST", EMPTY)
    for bad in ("", "6", "9", "10", "05", "-1", "+1", "5 ", " 5", "1 2", "LAST 0", "last"):
        ask("Q4 SPEC " + bad, "ERROR Q4 spec")
        ask("Q4 SPEC", "Q4 SPEC 5")
    # No model in these VMs. Speculation cannot bypass the completeness check.
    ask("Q4 ASK 4 0 123", "ERROR Q4 incomplete")
    ask("Q4 SPEC LAST", EMPTY)
    ask(DEFAULT, DEFAULT)
    ask("Q4 SPEC", DEFAULT)
    ask("Q4 OPT", vm_opt.DEFAULT)
    ask("Q4 QSA", "Q4 QSA 7")


def serial_check(ask, cpu):
    state = ask("VSTATE")
    # Reuse the TGL Q8 projection, QSA, 4K/8K/32K and fallback checks.
    vm_opt.serial_check(ask, cpu)
    settings(ask)
    ask("VSTATE", state)


def tcp_check(q):
    settings(q.ask)
    vm_opt.tcp_check(q)
    q.ask("Q4 SPEC", DEFAULT)
    q.ask("Q4 SPEC LAST", EMPTY)


def qemu(args):
    # Pin the predecessor and use a dedicated ephemeral VM launcher key.
    key = session.vm_switch.lab.serve.Ed25519PrivateKey.generate()
    public = args.out / "public"
    with public.open("xb") as f:
        f.write(key.public_key().public_bytes_raw())
    stage = args.out / "stage"
    subprocess.run(["make", "-j1", "nuc-lanboot", f"NUC_LANBOOT_PUBLIC={public}",
                    f"NUC_LANBOOT_DIR={BUILD/'session-vm-loader'}",
                    f"NUC_LANBOOT_ESP={stage}"], cwd=session.ROOT, check=True,
                   env={**os.environ, "CARGO_NET_OFFLINE": "true"})
    require((stage / "nuc.cfg").read_bytes() == b"ram tcp 10.0.2.15 10.0.2.100 24041\n",
            "wrong VM profile")
    options = SimpleNamespace(stage=stage, old=args.old, old_sha=PREVIOUS,
                              new=args.efi, sha=args.sha, console=args.out/"switch.console",
                              log=args.out/"switch.log", from_line=True, from_long=True,
                              expect_emit=True, from_q8=False, from_joint=False,
                              from_block=False, from_expert=False, from_mixer=False,
                              from_decode=False, from_batch=False, from_smp2=False,
                              from_prefix=False)
    session.vm_switch.run(options, vm_key=key, handoff=switch_spec.switch, extra=tcp_check)
    require("Q4 SESSION TEST 66158592" in options.log.read_text().splitlines(),
            "missing full decoder checkpoint round trip")


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("efi", type=Path)
    p.add_argument("sha")
    p.add_argument("out", type=Path)
    p.add_argument("--only", choices=("bochs", "qemu"))
    p.add_argument("--bochs", type=Path, default=session.ROOT/"build/nuc/25/bochs")
    p.add_argument("--old", type=Path, default=BUILD/"q8pv1/esp/EFI/BOOT/BOOTX64.EFI")
    args = p.parse_args()
    args.out = args.out.resolve()
    args.out.mkdir(parents=True, exist_ok=False)
    blob = args.efi.read_bytes()
    require(hashlib.sha256(blob).hexdigest() == args.sha, "different EFI")
    switch_spec.candidate(blob)
    if args.only != "bochs":
        qemu(args)
    if args.only != "qemu":
        for cpu in (TGL, "corei7_skylake_x"):
            session.exercise(args.bochs, args.efi, args.out/cpu, cpu, swap=True,
                             extra=serial_check, timeout=900)
    require(hashlib.sha256(args.efi.read_bytes()).hexdigest() == args.sha, "EFI changed")
    print("Q4_SPEC_VM_OK", args.only or "both", args.sha, flush=True)


if __name__ == "__main__":
    main()
