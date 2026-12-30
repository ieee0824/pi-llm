"""Run the app arithmetic on CPU profiles with and without VNNI."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-expert-pair"))
import bochs_expert
from bochs_check import TGL, exercise


def check(ask, cpu):
    bochs_expert.check(ask, cpu)
    ask("Q4 MIXER", "Q4 MIXER 1")
    ask("Q4 MIXER LAST", "ERROR Q4 no stats")
    for arg in ("tvfast 2 hc-batch", "tvfast 4 hc2", "j-tvfast 4 hc-lite",
                "pfast 4 hc-lite", "sfast 4 hc-batch"):
        ask("Q4 TEST " + arg, "ERROR Q4 config")
    cmd = "Q4 TEST tvfast 4 hc-lite"
    if cpu != TGL:
        ask(cmd, "ERROR Q4 config")
        return
    line = ask(cmd)
    assert line.startswith(cmd + " 192 "), line
    info = dict(pair.split("=") for pair in line.split()[6:])
    assert info["entered"] == info["restored"] == "[28,0,0,0]", line
    assert info["jobs"] == "0" and info["work"] == "[8,0,0,0]", line
    ask("Q4 MIXER LAST", "ERROR Q4 no stats")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    args = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(args.bochs, args.efi, args.out / cpu, cpu, swap=True, extra=check, timeout=900)
