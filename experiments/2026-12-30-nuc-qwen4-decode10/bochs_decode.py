"""Check the retained paths and single-position variants using CPU emulation."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-hc-batch"))
import bochs_mixer
from bochs_check import TGL, exercise


def check(ask, cpu):
    bochs_mixer.check(ask, cpu)
    ask("Q4 DECODE", "Q4 DECODE 1")
    ask("Q4 DECODE LAST", "ERROR Q4 no stats")
    for arg in ("x-tvfast 1 decode", "z-tvfast 2 decode-lite", "j-x-tvfast 4 decode-lite",
                "x-tvfast 4 decode2", "pfast 4 decode-lite", "tvfast 4 decode"):
        ask("Q4 TEST " + arg, "ERROR Q4 config")
    for mode, hc in (("kp-tvfast", False), ("z-tvfast", False), ("b-tvfast", False),
                     ("x-tvfast", True)):
        cmd = f"Q4 TEST {mode} 4 decode-lite"
        if cpu != TGL:
            ask(cmd, "ERROR Q4 config")
            ask(f"Q4 MODE {mode} 4 0", "ERROR Q4 config")
            continue
        line = ask(cmd)
        assert line.startswith(cmd + (" 88 " if hc else " 56 ")), line
        info = dict(pair.split("=") for pair in line.split()[6:])
        guard = "[3,3,3,3]" if hc else "[2,2,2,2]"
        assert info["entered"] == info["restored"] == guard, line
        assert info["jobs"] == ("3" if hc else "2"), line
        assert info["work"] == ("[15,15,15,15]" if hc else "[14,14,14,14]"), line
    ask("Q4 DECODE LAST", "ERROR Q4 no stats")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    args = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(args.bochs, args.efi, args.out / cpu, cpu, swap=True, extra=check, timeout=900)
