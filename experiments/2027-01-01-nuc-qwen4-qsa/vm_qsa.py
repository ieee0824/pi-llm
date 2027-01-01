"""Validate the SESSION-to-QSA handoff on loopback, then test two Bochs CPUs."""
import argparse
import hashlib
from importlib.util import module_from_spec, spec_from_file_location
import os
from pathlib import Path
import re
import subprocess
import sys
from types import SimpleNamespace

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import switch_qsa
from switch_qsa import PREVIOUS, SESSION, require

# The signed launcher and the session test have different modules named vm.
# Import the session harness privately so verify_boot still loads the launcher.
spec = spec_from_file_location("session_vm", SESSION / "vm.py")
session = module_from_spec(spec)
spec.loader.exec_module(session)

BUILD = session.BUILD
TGL = session.TGL


def settings(ask):
    ask("Q4 QSA", "Q4 QSA 7")
    ask("Q4 QSA LAST", "ERROR Q4 no stats")
    for mode in range(8):
        ask(f"Q4 QSA {mode}", f"Q4 QSA {mode}")
        ask("Q4 QSA", f"Q4 QSA {mode}")
    for bad in ("", "8", "10", "+1", "-1", "07", "0 1", "7 ", " 0", "last", "LAST 1"):
        ask("Q4 QSA " + bad, "ERROR Q4 qsa")
        ask("Q4 QSA", "Q4 QSA 7")
    ask("Q4 QSA LAST", "ERROR Q4 no stats")
    for probe in ("qsa", "qsa32"):
        ask(f"Q4 TEST fast 2 {probe}", "ERROR Q4 config")
        ask(f"Q4 TEST kv 4 {probe}", "ERROR Q4 config")


def check_probe(cmd, line):
    require(line.startswith(cmd + " "), "failed " + cmd)
    value, *fields = line[len(cmd)+1:].split()
    require(int(value) > 0, "empty QSA probe")
    stats = dict(field.split("=", 1) for field in fields)

    def vector(name):
        raw = stats[name]
        require(re.fullmatch(r"\[\d+,\d+,\d+,\d+\]", raw), "bad " + name)
        return tuple(map(int, raw[1:-1].split(",")))

    require(len(set(vector("ids"))) == 4, "expected four CPU IDs")
    require(int(stats["jobs"]) > 0 and all(vector("work")), "inactive QSA worker")
    entered = vector("entered")
    require(all(entered) and entered == vector("restored"), "unbalanced QSA CPU state")


def serial_check(ask, cpu):
    state = ask("VSTATE")
    seen = set()

    def checked(cmd, expected=None):
        line = ask(cmd, expected)
        if cmd == "Q4 CHECK":
            settings(ask)
            if cpu == TGL:
                for what in ("qsa", "qsa32", "2052", "4191"):
                    probe = "Q4 TEST fast 4 " + what
                    check_probe(probe, ask(probe))
                    ask("VSTATE", state)
            else:
                ask("Q4 TEST fast 4 qsa", "ERROR Q4 config")
                ask("Q4 TEST fast 4 qsa32", "ERROR Q4 config")
            ask("Q4 QSA", "Q4 QSA 7")
            seen.add("settings")
        elif cpu == TGL and cmd in ("Q4 TEST fast 4 8193", "Q4 TEST fast 4 32768"):
            # The earlier 32K suite already probes these relatively slow lengths.
            check_probe(cmd, line)
            ask("VSTATE", state)
            seen.add(cmd)
        return line

    session.serial_check(checked, cpu)
    require("settings" in seen and (cpu != TGL or len(seen) == 3), "missing QSA coverage")
    ask("Q4 QSA", "Q4 QSA 7")
    ask("VSTATE", state)


def tcp_check(q):
    settings(q.ask)
    # No VNNI support under the loopback TCG configuration.
    q.ask("Q4 TEST fast 4 qsa", "ERROR Q4 config")
    q.ask("Q4 TEST fast 4 qsa32", "ERROR Q4 config")
    session.tcp_check(q)


def qemu(args):
    # A fresh launcher receives only the ephemeral public key. No hardware keys.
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
    session.vm_switch.run(options, vm_key=key, handoff=switch_qsa.switch, extra=tcp_check)
    require("Q4 SESSION TEST 66158592" in options.log.read_text().splitlines(),
            "missing full decoder checkpoint round trip")


def main():
    p = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    p.add_argument("efi", type=Path)
    p.add_argument("sha")
    p.add_argument("out", type=Path)
    p.add_argument("--only", choices=("bochs", "qemu"))
    p.add_argument("--bochs", type=Path, default=session.ROOT/"build/nuc/25/bochs")
    p.add_argument("--old", type=Path, default=BUILD/"session1/esp/EFI/BOOT/BOOTX64.EFI")
    args = p.parse_args()
    args.out = args.out.resolve()
    args.out.mkdir(parents=True, exist_ok=False)
    blob = args.efi.read_bytes()
    require(hashlib.sha256(blob).hexdigest() == args.sha, "different EFI")
    switch_qsa.candidate(blob)
    if args.only != "bochs":
        qemu(args)
    if args.only != "qemu":
        for cpu in (TGL, "corei7_skylake_x"):
            session.exercise(args.bochs, args.efi, args.out/cpu, cpu, swap=True,
                             extra=serial_check, timeout=900)
    require(hashlib.sha256(args.efi.read_bytes()).hexdigest() == args.sha, "EFI changed")
    print("Q4_QSA_VM_OK", args.only or "both", args.sha, flush=True)


if __name__ == "__main__":
    main()
