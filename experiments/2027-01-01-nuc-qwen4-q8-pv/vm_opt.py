"""QSA-to-Q8/PV loopback handoff, followed by serial TGL and SKX checks."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import subprocess
import sys
from types import SimpleNamespace

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import switch_opt
from switch_opt import PREVIOUS, require
import vm_qsa
from vm_qsa import BUILD, TGL, session

LINE = "Q4 TEST x-tvfast 4 line-lite"
PV = "Q4 TEST fast 4 4191"
DEFAULT = "Q4 OPT 2 0"


def select(ask, pv, q8):
    text = str(q8)
    canonical = text[0] if len(set(text)) == 1 else text
    expected = f"Q4 OPT {pv} {canonical}"
    ask(f"Q4 OPT {pv} {text}", expected)
    ask("Q4 OPT", expected)


def settings(ask):
    ask("Q4 QSA", "Q4 QSA 7")
    ask("Q4 OPT", DEFAULT)
    ask("Q4 OPT LAST", "ERROR Q4 no stats")
    for pv in range(3):
        for q8 in range(8):
            select(ask, pv, q8)
    select(ask, 2, "333333")
    select(ask, 0, "000001")
    select(ask, 2, "751234")
    for bad in ("", "2", "2 ", "3 0", "0 8", "+1 0", "1 -1", "02 0", "1 07",
                "1 0 ", " 1 0", "1  2", "1 2 3", "1 12345", "1 1234567",
                "1 123a56", "1 123458", "1 800000", "LAST 1", "last"):
        ask("Q4 OPT " + bad, "ERROR Q4 opt")
        ask("Q4 OPT", "Q4 OPT 2 751234")
    select(ask, 2, 0)
    ask("Q4 QSA", "Q4 QSA 7")
    ask("Q4 OPT LAST", "ERROR Q4 no stats")


def check_line(line):
    # OPT 1..7 use 48 rows per worker for each shape. The inherited Q8=0
    # check still expects its original five 64-row outputs.
    vm_qsa.check_probe(LINE, line)
    require(line.startswith(f"{LINE} 960 "), "incomplete Q8 fixture")
    fields = dict(pair.split("=", 1) for pair in line.split()[6:])
    require(re.fullmatch(r"\[[1-9]\d*(?:,[1-9]\d*){4}\]", fields["shape"]),
            "missing Q8 shape timings")


def serial_check(ask, cpu):
    state = ask("VSTATE")
    seen = []
    defaults = (PV, "Q4 TEST fast 4 8193", "Q4 TEST fast 4 32768")

    def checked(cmd, expected=None):
        # The inherited QSA suite already tests all three lengths. Confirm
        # their modes without duplicating the slow 8K and 32K fixtures.
        if cpu == TGL and cmd in defaults:
            ask("Q4 OPT", DEFAULT)
            ask("Q4 QSA", "Q4 QSA 7")
            seen.append(cmd)
        line = ask(cmd, expected)
        if cmd == "Q4 CHECK":
            settings(ask)
            if cpu == TGL:
                select(ask, 1, 0)
                vm_qsa.check_probe(PV, ask(PV))
                ask("VSTATE", state)
                for q8 in range(1, 8):
                    select(ask, 2, q8)
                    check_line(ask(LINE))
                    ask("VSTATE", state)
                select(ask, 2, 0)
            ask("Q4 QSA", "Q4 QSA 7")
            ask("VSTATE", state)
            seen.append(cmd)
        return line

    vm_qsa.serial_check(checked, cpu)
    require(seen == ["Q4 CHECK", *(defaults if cpu == TGL else ())], "missing OPT coverage")
    ask("Q4 OPT", DEFAULT)
    ask("VSTATE", state)


def tcp_check(q):
    settings(q.ask)
    vm_qsa.tcp_check(q)
    q.ask("Q4 OPT", DEFAULT)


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
    session.vm_switch.run(options, vm_key=key, handoff=switch_opt.switch, extra=tcp_check)
    require("Q4 SESSION TEST 66158592" in options.log.read_text().splitlines(),
            "missing full decoder checkpoint round trip")


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("efi", type=Path)
    p.add_argument("sha")
    p.add_argument("out", type=Path)
    p.add_argument("--only", choices=("bochs", "qemu"))
    p.add_argument("--bochs", type=Path, default=session.ROOT/"build/nuc/25/bochs")
    p.add_argument("--old", type=Path, default=BUILD/"qsa1/esp/EFI/BOOT/BOOTX64.EFI")
    args = p.parse_args()
    args.out = args.out.resolve()
    args.out.mkdir(parents=True, exist_ok=False)
    blob = args.efi.read_bytes()
    require(hashlib.sha256(blob).hexdigest() == args.sha, "different EFI")
    switch_opt.candidate(blob)
    if args.only != "bochs":
        qemu(args)
    if args.only != "qemu":
        for cpu in (TGL, "corei7_skylake_x"):
            session.exercise(args.bochs, args.efi, args.out/cpu, cpu, swap=True,
                             extra=serial_check, timeout=900)
    require(hashlib.sha256(args.efi.read_bytes()).hexdigest() == args.sha, "EFI changed")
    print("Q4_OPT_VM_OK", args.only or "both", args.sha, flush=True)


if __name__ == "__main__":
    main()
