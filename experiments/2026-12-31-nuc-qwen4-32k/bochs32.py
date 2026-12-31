"""Whole candidate including the previous inline and hardware rejection checks."""
import argparse
from pathlib import Path
import sys
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-30-nuc-qwen4-steady"))
from bochs_steady import exercise, check as previous, TGL


def check(ask, cpu):
    def extended(cmd, expected=None):
        # The archived probe rejects its first out-of-range position.
        return ask("Q4 TEST kv 4 32769" if cmd == "Q4 TEST kv 4 2049" else cmd, expected)
    previous(extended, cpu)
    if cpu == TGL:
        for n in (2049, 4096, 8193, 32768):
            mode = "fast" if n > 4096 else "kv"
            cmd = f"Q4 TEST {mode} 4 {n}"
            assert ask(cmd).startswith(cmd + " ")
    ask("Q4 LIMITS", "Q4 LIMITS 32768 1024")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    for key in ("bochs", "efi", "out"):
        p.add_argument(key, type=Path)
    a = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(a.bochs, a.efi, a.out/cpu, cpu, swap=True, extra=check, timeout=900)
