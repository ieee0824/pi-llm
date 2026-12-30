"""Exercise new kernels including multi-tile tails on emulated and rejected CPUs."""
import argparse
from pathlib import Path
import sys
HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE), str(HERE.parent/"2026-12-30-nuc-qwen4-contiguous")]
import bochs_line
from bochs_check import exercise, TGL

TAGS = ("q3", "q4", "qs", "qp")


def check(ask, cpu):
    bochs_line.check(ask, cpu)
    ask("Q4 STRIDE", "Q4 STRIDE 1")
    for name in ("q3-q3-x", "qs-co-x", "q4-ar-nt-x", "qp-kp",
                 "qp-nt-car-wu16", "q4-bc-d16"):
        ask(f"Q4 MODE {name}-tvfast 4 0", "ERROR Q4 config")
    for tag in TAGS:
        for suffix in ("x", "u16", "ar-bc-du16", "nt-ar-bc-wu16"):
            ask(f"Q4 MODE {tag}-{suffix}-tvfast 4 0",
                "ERROR Q4 pack required" if cpu == TGL else "ERROR Q4 config")
        for arg in ("2 line", "4 walk-lite", "4 dense", "4 stream", "4 rows", "4 0"):
            ask(f"Q4 TEST {tag}-x-tvfast {arg}", "ERROR Q4 config")
        cmd = f"Q4 TEST {tag}-x-tvfast 4 line-lite"
        if cpu != TGL:
            ask(cmd, "ERROR Q4 config")
            continue
        reply = ask(cmd)
        assert reply.startswith(cmd + " 960 "), reply
        item = dict(x.split("=") for x in reply.split()[6:])
        assert item["jobs"] == "5" and item["work"] == "[30,30,30,30]", reply
        guards = "[15,5,5,5]" if tag == "qs" else "[10,5,5,5]"
        assert item["entered"] == item["restored"] == guards, reply
        assert int(item["prep"]) > 0, reply
    ask("Q4 LINE INFO", "Q4 LINE INFO 0")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    a = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(a.bochs, a.efi, a.out/cpu, cpu, swap=True, extra=check, timeout=900)
