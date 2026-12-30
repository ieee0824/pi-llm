"""Run the previous checks plus 512-column pairs and one-pass 2048-column groups."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-joint"))
import bochs_joint
from bochs_check import TGL, exercise


def check(ask, cpu):
    bochs_joint.check(ask, cpu)
    ask("Q4 BLOCK4", "Q4 BLOCK4 1")
    for arg in ("tvfast 2 block4", "pfast 4 block4", "sfast 4 blocks-pq", "tvfast 4 blocks-xx"):
        ask("Q4 TEST " + arg, "ERROR Q4 config")
    for op in ("share4", "quad4", "both4"):
        ask("Q4 PREFILL " + op, "ERROR Q4 prefill")
    cmd = "Q4 TEST tvfast 4 block4"
    if cpu != TGL:
        ask(cmd, "ERROR Q4 config")
        return
    line = ask(cmd)
    assert line.startswith(cmd + " 2112 "), line
    stats = dict(item.split("=") for item in line.split()[6:])
    assert stats["entered"] == stats["restored"] == "[40,18,18,18]", line
    assert stats["jobs"] == "7" and stats["work"] == "[21,21,21,21]", line


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    args = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(args.bochs, args.efi, args.out / cpu, cpu, swap=True, extra=check, timeout=480)
