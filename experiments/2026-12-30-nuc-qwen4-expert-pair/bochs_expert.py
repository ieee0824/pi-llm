"""Replay all previous checks and exercise the new kernels inside a wide guard."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-block4"))
import bochs_block
from bochs_check import TGL, exercise


def check(ask, cpu):
    bochs_block.check(ask, cpu)
    ask("Q4 EXPERT", "Q4 EXPERT 1")
    ask("Q4 EXPERT LAST", "ERROR Q4 no stats")
    for arg in ("kp-tvfast 2 q8k", "kp-tvfast 1 routes4", "r-k-tvfast 4 q8k",
                "kp-tvfast 4 routes3", "j-kp-tvfast 4 routes2", "pfast 4 routes2"):
        ask("Q4 TEST " + arg, "ERROR Q4 config")
    cmd = "Q4 TEST kp-tvfast 4 q8k"
    if cpu != TGL:
        ask(cmd, "ERROR Q4 config")
        ask("Q4 MODE kg-tvfast 4 0", "ERROR Q4 config")
        return
    line = ask(cmd)
    assert line.startswith(cmd + " 52 "), line
    stats = dict(item.split("=") for item in line.split()[6:])
    assert stats["entered"] == stats["restored"] == "[299,0,0,0]", line
    assert stats["jobs"] == "0" and stats["work"] == "[0,0,0,0]", line
    ask("Q4 EXPERT LAST", "ERROR Q4 no stats")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    args = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(args.bochs, args.efi, args.out / cpu, cpu, swap=True, extra=check, timeout=600)
