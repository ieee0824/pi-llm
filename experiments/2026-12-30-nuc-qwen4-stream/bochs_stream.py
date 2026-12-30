"""Check the optional layouts and their runtime rejection using CPU emulation."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-decode10"))
import bochs_decode
from bochs_check import TGL, exercise


def check(ask, cpu):
    bochs_decode.check(ask, cpu)
    ask("Q4 STREAM", "Q4 STREAM 1")
    ask("Q4 STREAM INFO", "Q4 STREAM INFO 0 0")
    for key in ("EXPERTS", "ROUTERS"):
        ask("Q4 STREAM "+key, "ERROR Q4 incomplete")
    for arg in ("du16-tvfast 1 stream", "wu16-tvfast 2 stream-lite", "j-d16-tvfast 4 stream",
                "w16-tvfast 4 decode", "u16-tvfast 4 rows", "kp-tvfast 4 stream"):
        ask("Q4 TEST " + arg, "ERROR Q4 config")
    for stem in ("x", "d16", "w16", "u16", "du16", "wu16"):
        cmd = f"Q4 TEST {stem}-tvfast 4 stream-lite"
        if cpu != TGL:
            ask(cmd, "ERROR Q4 config")
            ask(f"Q4 MODE {stem}-tvfast 4 0", "ERROR Q4 config")
            continue
        ask(f"Q4 MODE {stem}-tvfast 4 0", "ERROR Q4 pack required")
        line = ask(cmd)
        assert line.startswith(cmd+" 384 "), line
        info = dict(pair.split("=") for pair in line.split()[6:])
        guard = "[3,3,3,3]" if "u" in stem else "[6,6,6,6]"
        assert info["entered"] == info["restored"] == guard, line
        assert info["jobs"] == "3", line
        assert info["work"] == "[96,96,96,96]", line
    ask("Q4 STREAM INFO", "Q4 STREAM INFO 0 0")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    args = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(args.bochs, args.efi, args.out / cpu, cpu, swap=True, extra=check, timeout=900)
