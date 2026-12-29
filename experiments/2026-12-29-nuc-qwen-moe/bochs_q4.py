"""Exercise guarded VNNI and scalar fallback under two emulated CPUs."""
import argparse
from pathlib import Path
import sys
HERE=Path(__file__).resolve().parent
sys.path.insert(0,str(HERE.parent/"2026-12-28-nuc-3b-25"))
from bochs_check import TGL, exercise


def check(ask,cpu):
    w=int(cpu==TGL)
    status=f"Q4 STATUS 1 {w} 0 491 0 32897838496"
    ask("Q4 STATUS",status+" 0 0")
    ask("Q4 CHECK",f"Q4 CHECK 80 {w}")
    ask("Q4 STATUS",status+" 1 0")
    ask("Q4 PUT 18446744073709551615","ERROR Q4 offset")
    ask("Q4 ASK 1 0 123","ERROR Q4 incomplete")


if __name__=="__main__":
    if not __debug__:
        raise RuntimeError("assertions disabled")
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument("bochs",type=Path)
    ap.add_argument("efi",type=Path)
    ap.add_argument("out",type=Path)
    a=ap.parse_args()
    for cpu in (TGL,"corei7_skylake_x"):
        exercise(a.bochs,a.efi,a.out/cpu,cpu,swap=True,extra=check,timeout=240)
