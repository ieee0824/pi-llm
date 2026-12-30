"""Exercise both Intel profiles, every Q8 plan and the previous SMP suite."""
import argparse
from pathlib import Path
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-29-nuc-qwen4-smp"))
import bochs_smp
from bochs_check import TGL, exercise

MODES = ("pfast", "vfast", "tfast", "ffast", "tvfast", "fvfast")


def check(ask, cpu):
    bochs_smp.check(ask, cpu)
    ask("Q4 Q8", "Q4 Q8 1")
    ask("Q4 PHASE", "ERROR Q4 no stats")
    for arg in ("tvfast 2 q8", "fvfast 1 q8bench", "sfast 4 q8", "bad 4 q8"):
        ask("Q4 TEST " + arg, "ERROR Q4 config")
    for plan in MODES:
        ask(f"Q4 MODE {plan} 4 0", "ERROR Q4 pack required")
        cmd = f"Q4 TEST {plan} 4 q8"
        if cpu != TGL:
            ask(cmd, "ERROR Q4 config")
            continue
        line = ask(cmd)
        assert line.startswith(cmd + " 1632 "), line
        stats = dict(item.split("=") for item in line.split()[6:])
        assert stats["work"] == "[27,27,27,27]" and int(stats["jobs"]) == 9
        assert stats["entered"] == stats["restored"]
        assert len(set(stats["ids"][1:-1].split(","))) == 4
        assert min(map(int, stats["entered"][1:-1].split(","))) > 0
        shape = list(map(int, stats["shape"][1:-1].split(",")))
        assert len(shape) == 5 and min(shape) > 0
        assert sum(shape) == int(stats["ticks"][1:-1].split(",")[1])


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    args = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(args.bochs, args.efi, args.out / cpu, cpu, swap=True, extra=check, timeout=440)
