"""Verify an existing transcript or time one real reconnect using the Mac launcher."""
from pathlib import Path
import argparse
import json
import re
import subprocess
import time
import hashlib

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
PREVIOUS = HERE.parent/"2026-12-28-nuc-efi-lan"
LAUNCH = ROOT/"nuc/NUC-LAN.command"


def check(ok, reason):
    if not ok:
        raise ValueError(reason)


def record(path):
    with path.open("x") as f:
        argv = [str(LAUNCH), "--code"]
        stdin = (PREVIOUS/"terminal.in").read_bytes()
        start = time.monotonic()
        r = subprocess.run(argv, cwd=ROOT, input=stdin, capture_output=True, timeout=100)
        elapsed = time.monotonic()-start
        hashes = {str(p.relative_to(ROOT)): hashlib.sha256(p.read_bytes()).hexdigest()
                  for p in (LAUNCH, ROOT/"nuc/NUC-3B-Fast.command", ROOT/"build/pillm")}
        json.dump(dict(seconds=elapsed, code=r.returncode, stdin=stdin.decode(),
                       stdout=r.stdout.decode(), stderr=r.stderr.decode(), sha256=hashes),
                  f, ensure_ascii=False, indent=2)
        f.write("\n")


def verify(path):
    trial = json.loads(path.read_text())
    check(trial["code"] == 0, "terminal failed")
    check(trial["stdin"] == (PREVIOUS/"terminal.in").read_text(), "input changed")
    stdout, stderr = trial["stdout"], trial["stderr"]
    check("RAMにある3B" in stdout and "Verified in NUC RAM" not in stdout and
          "NUC LOAD" not in stderr, "unexpected upload")
    kernel = "pi-block-guide-avx2-pool4"
    for item in ("resident kernel "+kernel, "port zswap", "swiglu wide", "attention soft",
                 "MODEL QW41 1929527360 1ef377ed "+kernel):
        check("NUC "+item in stderr, "missing "+item)
    old = (PREVIOUS/"terminal-2.stdout").read_bytes()[-126:]
    check(len(old) == 126 and stdout.encode().endswith(old), "different code")
    states = re.findall(r"NUC state (.+)", stderr)
    check(len(states) == 2 and states[0] == states[1] and "xcr0=0xe7" in states[0], "state")
    sec, = re.findall(r"NUC timing inputs=153 reused=0 predictions=35 .*?decode_s=([\d.]+)", stderr)
    (first, request), = re.findall(r"NUC request first_s=([\d.]+) total_s=([\d.]+)", stderr)
    print(f"wall={trial['seconds']:.6f} first={first} request={request} decode={sec} "
          f"tps={33/float(sec):.2f} match=125")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("path", type=Path)
    p.add_argument("--live", action="store_true")
    a = p.parse_args()
    if a.live:
        record(a.path)
    verify(a.path)
