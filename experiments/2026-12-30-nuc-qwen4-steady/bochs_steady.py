"""Whole candidate including the previous inline and hardware rejection checks."""
import argparse
from pathlib import Path
import sys
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-30-nuc-qwen4-stride"))
from bochs_stride import exercise, check as previous, TGL


def check(ask, cpu):
    previous(ask, cpu)
    ask("Q4 EMIT", "Q4 EMIT 1")
    ask("Q4 EMIT LAST", "ERROR Q4 no stats")
    for mode in ("tx-x", "tx-du16", "tx-tx-fc-du16", "tx-qs-car-bc-du16", "tx-nt-fc-wu16"):
        ask(f"Q4 MODE {mode}-tvfast 4 0", "ERROR Q4 config")
    for mode in ("tx-fc-du16", "tx-qp-nt-ar-bc-du16", "tx-ar-fc-du16", "tx-nt-car-bc-du16"):
        ask(f"Q4 MODE {mode}-tvfast 2 0", "ERROR Q4 config")
        ask(f"Q4 MODE {mode}-tvfast 4 0",
            "ERROR Q4 pack required" if cpu == TGL else "ERROR Q4 config")
    ask("Q4 EMIT LAST", "ERROR Q4 no stats")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    for key in ("bochs", "efi", "out"):
        p.add_argument(key, type=Path)
    a = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(a.bochs, a.efi, a.out/cpu, cpu, swap=True, extra=check, timeout=900)
