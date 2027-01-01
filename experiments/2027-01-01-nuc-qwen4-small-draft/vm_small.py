"""SPEC-to-small-draft loopback handoff, followed by serial TGL and SKX checks."""
import argparse
import hashlib
import os
from pathlib import Path
import subprocess
import sys
from types import SimpleNamespace

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import switch_small
from switch_small import PREVIOUS, require
import vm_spec
from vm_spec import BUILD, TGL, session


def exchange(ask):
    switch_small.probe(ask)
    for ids, count in ((" 11 12 13", 3), ("", 0)):
        ask("Q4 DRAFT TEST", "Q4 DRAFT 4182 4")
        ask("Q4 OFFER 4182" + ids, f"Q4 DRAFT TEST {count}")


def serial_check(ask, cpu):
    state = ask("VSTATE")
    vm_spec.serial_check(ask, cpu)
    exchange(ask)
    ask("VSTATE", state)


def tcp_check(q):
    vm_spec.tcp_check(q)
    exchange(q.ask)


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
    session.vm_switch.run(options, vm_key=key, handoff=switch_small.switch, extra=tcp_check)
    require("Q4 SESSION TEST 66158592" in options.log.read_text().splitlines(),
            "missing full decoder checkpoint round trip")


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("efi", type=Path)
    p.add_argument("sha")
    p.add_argument("out", type=Path)
    p.add_argument("--only", choices=("bochs", "qemu"))
    p.add_argument("--bochs", type=Path, default=session.ROOT/"build/nuc/25/bochs")
    p.add_argument("--old", type=Path, default=BUILD/"spec1/esp/EFI/BOOT/BOOTX64.EFI")
    args = p.parse_args()
    args.out = args.out.resolve()
    args.out.mkdir(parents=True, exist_ok=False)
    blob = args.efi.read_bytes()
    require(hashlib.sha256(blob).hexdigest() == args.sha, "different EFI")
    switch_small.candidate(blob)
    if args.only != "bochs":
        qemu(args)
    if args.only != "qemu":
        for cpu in (TGL, "corei7_skylake_x"):
            session.exercise(args.bochs, args.efi, args.out/cpu, cpu, swap=True,
                             extra=serial_check, timeout=900)
    require(hashlib.sha256(args.efi.read_bytes()).hexdigest() == args.sha, "EFI changed")
    print("Q4_SMALL_VM_OK", args.only or "both", args.sha, flush=True)


if __name__ == "__main__":
    main()
