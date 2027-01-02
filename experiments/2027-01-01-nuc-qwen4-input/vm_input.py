"""Signed loopback input upgrade, followed by serial TGL and SKX checks."""
import argparse
from functools import partial
import hashlib
import os
from pathlib import Path
import subprocess
import sys
from types import SimpleNamespace

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import switch_input
from switch_input import PREVIOUS, FIRST, require
import vm_small
from vm_small import BUILD, TGL, session


def settings(ask):
    ask("Q4 GUIDE CLEAR","Q4 GUIDE 1 256 0")
    prefix = "Q4 SESSION USE " + "1"*32 + " "
    for bad in ("272 2 GUIDE", "273 2 GUIDE 1", "273 2 guide", "273 2 GUIDE "):
        ask(prefix+bad, "ERROR Q4 session")
    ask(prefix+"273 2 GUIDE","Q4 SESSION READY")
    ask("Q4 SESSION","Q4 SESSION 1 2")
    for value in ("8 1", "16 63", "16 127", "16 191", "4 0"):
        cmd = "Q4 BATCH " + value
        ask(cmd, cmd)
        for bad in ("0 1", "4 00", "8 192", "16 256", "16 -1", "16 1 ", "16 1 1", "32 0"):
            ask("Q4 BATCH " + bad, "ERROR Q4 batch")
            ask("Q4 BATCH", cmd)


def check_dots(ask, cpu, state):
    default = "Q4 DOT 0"
    test = "Q4 TEST x-tvfast 4 dot-lite"
    ask("Q4 DOT", default)
    ask("Q4 DOT LAST", "ERROR Q4 no stats")
    ask("Q4 DOT 1", "ERROR Q4 dot")
    ask(test, "ERROR Q4 config")
    ask("Q4 OPT 2 7", "Q4 OPT 2 7")
    for mode in range(5):
        cmd = f"Q4 DOT {mode}"
        ask(cmd, cmd)
        for bad in ("", "01", "-1", "5", "4 ", "0 0", "LAST 1"):
            ask("Q4 DOT " + bad, "ERROR Q4 dot")
        ask("Q4 DOT", cmd)
        if cpu == TGL:
            reply = ask(test)
            counts = ("[0,0,0]" if mode == 0 else "[7168,3584,3584]" if mode == 1
                      else "[0,0,14336]")
            require(reply.startswith(test + " 992 ") and reply.endswith(" dot=" + counts),
                    f"joint dot test {mode} failed: {reply[:300]}")
        else:
            ask(test, "ERROR Q4 config")
        ask("VSTATE", state)
    ask("Q4 OPT 2 0", "Q4 OPT 2 0")
    ask("Q4 DOT", default)


def serial_check(ask, cpu, *, index=False, dot=False):
    state = ask("VSTATE")
    vm_small.serial_check(ask, cpu)
    settings(ask)
    switch_input.probe(ask, cpu == TGL)
    if index or dot:
        ask("Q4 INDEX", switch_input.INDEX)
        ask("Q4 INDEX 0", "ERROR Q4 command")
    if dot:
        check_dots(ask, cpu, state)
    ask("VSTATE", state)


def tcp_check(q):
    vm_small.tcp_check(q)
    settings(q.ask)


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
    previous = hashlib.sha256(args.old.read_bytes()).hexdigest()
    allowed = (switch_input.INDEXED,) if args.dot else (
        (switch_input.SECOND,) if args.index else (PREVIOUS, FIRST))
    require(previous in allowed, "unexpected predecessor")
    options = SimpleNamespace(stage=stage, old=args.old, old_sha=previous,
                              new=args.efi, sha=args.sha, console=args.out/"switch.console",
                              log=args.out/"switch.log", from_line=True, from_long=True,
                              expect_emit=True, from_q8=False, from_joint=False,
                              from_block=False, from_expert=False, from_mixer=False,
                              from_decode=False, from_batch=False, from_smp2=False,
                              from_prefix=False)
    upgrade = partial(switch_input.switch, index=args.index, dot=args.dot)
    session.vm_switch.run(options, vm_key=key, handoff=upgrade, extra=tcp_check)
    require("Q4 SESSION TEST 66158592" in options.log.read_text().splitlines(),
            "missing full decoder checkpoint round trip")


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("efi", type=Path)
    p.add_argument("sha")
    p.add_argument("out", type=Path)
    p.add_argument("--only", choices=("bochs", "qemu"))
    source = p.add_mutually_exclusive_group()
    source.add_argument("--dot", action="store_true", help="indexed sessions to joint dots only")
    source.add_argument("--index", action="store_true", help="input2 to indexed sessions only")
    p.add_argument("--bochs", type=Path, default=session.ROOT/"build/nuc/25/bochs")
    p.add_argument("--old", type=Path, default=BUILD/"small-draft1/esp/EFI/BOOT/BOOTX64.EFI")
    args = p.parse_args()
    args.out = args.out.resolve()
    args.out.mkdir(parents=True, exist_ok=False)
    blob = args.efi.read_bytes()
    require(hashlib.sha256(blob).hexdigest() == args.sha, "different EFI")
    switch_input.candidate(blob, index=args.index, dot=args.dot)
    if args.only != "bochs":
        qemu(args)
    if args.only != "qemu":
        for cpu in (TGL, "corei7_skylake_x"):
            session.exercise(args.bochs, args.efi, args.out/cpu, cpu, swap=True,
                             extra=partial(serial_check, index=args.index, dot=args.dot), timeout=900)
    require(hashlib.sha256(args.efi.read_bytes()).hexdigest() == args.sha, "EFI changed")
    marker = "Q4_DOT_VM_OK" if args.dot else "Q4_INDEX_VM_OK" if args.index else "Q4_INPUT_VM_OK"
    print(marker, args.only or "both", args.sha, flush=True)


if __name__ == "__main__":
    main()
