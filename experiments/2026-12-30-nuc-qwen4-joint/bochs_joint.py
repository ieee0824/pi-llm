"""Joint Q8 projections with independent shapes and split slabs."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-q8"))
import bochs_q8
from bochs_check import TGL, exercise


def check(ask, cpu):
    bochs_q8.check(ask, cpu)
    ask("Q4 JOINT", "Q4 JOINT 1")
    ask("Q4 JOINT LAST", "ERROR Q4 no stats")
    for arg in ("j-sfast 4", "r-vfast 1", "j-pfast 2", "j-r-pfast 4", "r-base 4"):
        ask(f"Q4 MODE {arg} 0", "ERROR Q4 config")
    for name in bochs_q8.MODES:
        for prefix in ("", "r-", "j-"):
            mode = prefix + name
            ask(f"Q4 MODE {mode} 4 0", "ERROR Q4 pack required")
            cmd = f"Q4 TEST {mode} 4 joint"
            if cpu != TGL:
                ask(cmd, "ERROR Q4 config")
                continue
            line = ask(cmd)
            assert line.startswith(cmd + " 800 "), line
            stats = dict(item.split("=") for item in line.split()[6:])
            assert stats["entered"] == stats["restored"]
            assert len(set(stats["ids"][1:-1].split(","))) == 4
            assert min(map(int, stats["entered"][1:-1].split(","))) > 0
            joined = prefix == "j-"
            assert int(stats["jobs"]) == (3 if joined else 13)
            assert stats["work"] == ("[3,3,3,3]" if joined else "[25,25,25,25]")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    args = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(args.bochs, args.efi, args.out / cpu, cpu, swap=True, extra=check, timeout=440)
