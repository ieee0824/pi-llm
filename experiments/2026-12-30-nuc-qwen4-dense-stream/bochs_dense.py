"""Exercise checked BF16 transformations and gating on two emulated CPU types."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-stream"))
import bochs_stream
from bochs_check import TGL, exercise


def check(ask, cpu):
    bochs_stream.check(ask, cpu)
    ask("Q4 STREAM LAST", "ERROR Q4 no stats")
    ask("Q4 DENSE", "Q4 DENSE 1")
    ask("Q4 DENSE INFO", "Q4 DENSE INFO 0")
    ask("Q4 DENSE PACK", "ERROR Q4 incomplete")
    for arg in ("bc-x-tvfast 1 dense", "fc-x-tvfast 2 dense-lite", "bc-z-tvfast 4 dense-lite",
                "bc-w16-tvfast 4 dense", "fc-x-tvfast 4 stream", "bc-x-tvfast 4 pages",
                "kp-tvfast 4 dense-lite", "bc-fc-x-tvfast 4 dense"):
        ask("Q4 TEST " + arg, "ERROR Q4 config")
    for stem in ("x", "fc-x", "bc-x", "bc-wu16"):
        cmd = f"Q4 TEST {stem}-tvfast 4 dense-lite"
        if cpu != TGL:
            ask(cmd, "ERROR Q4 config")
            ask(f"Q4 MODE {stem}-tvfast 4 0", "ERROR Q4 config")
            continue
        ask(f"Q4 MODE {stem}-tvfast 4 0", "ERROR Q4 pack required")
        line = ask(cmd)
        assert line.startswith(cmd + " 96 "), line
        info = dict(pair.split("=") for pair in line.split()[6:])
        assert info["entered"] == info["restored"] == "[3,3,3,3]", line
        assert info["jobs"] == "3", line
        assert info["work"] == "[3,3,3,3]", line
    ask("Q4 STREAM LAST", "ERROR Q4 no stats")
    ask("Q4 DENSE INFO", "Q4 DENSE INFO 0")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    a = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(a.bochs, a.efi, a.out / cpu, cpu, swap=True, extra=check, timeout=900)
