"""Exercise Q8 layout and ordered reductions before uploading any weights."""
import argparse
from pathlib import Path
import sys
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-dense-stream"))
import bochs_dense
from bochs_check import exercise, TGL


def check(ask, cpu):
    bochs_dense.check(ask, cpu)
    ask("Q4 LINE", "Q4 LINE 1")
    ask("Q4 LINE INFO", "Q4 LINE INFO 0")
    ask("Q4 LINE PACK", "ERROR Q4 incomplete")
    for spec in ("nt-x-tvfast 4 rows", "nt-nt-x-tvfast 4 0", "co-x-tvfast 2 line", "co-u16-tvfast 4 line", "ar-x-tvfast 4 q8",
                 "ar-bc-wu16-tvfast 4 dense", "co-co-x-tvfast 4 line-lite",
                 "co-q8 4 walk", "x-tvfast 4 line-other", "car-x-tvfast 4 decode"):
        ask("Q4 TEST " + spec, "ERROR Q4 config")
    for plan in ("ar-x", "co-x", "car-bc-du16", "co-fc-wu16"):
        ask(f"Q4 MODE {plan}-tvfast 4 0",
            "ERROR Q4 pack required" if cpu == TGL else "ERROR Q4 config")
    cmd = "Q4 TEST nt-x-tvfast 4 0"
    if cpu == TGL:
        line = ask(cmd)
        assert line.startswith(cmd + " "), line
        item = dict(x.split("=") for x in line.split()[6:])
        assert item["jobs"] == "1" and item["work"] == "[8,8,8,8]", line
        assert item["entered"] == item["restored"] == "[8,8,8,8]", line
    else:
        ask(cmd, "ERROR Q4 config")
    for stem in ("x", "co-x"):
        for op in ("line", "walk"):
            cmd = f"Q4 TEST {stem}-tvfast 4 {op}-lite"
            if cpu != TGL:
                ask(cmd, "ERROR Q4 config")
                continue
            line = ask(cmd)
            assert line.startswith(cmd+" 320 "), line
            item = dict(x.split("=") for x in line.split()[6:])
            assert item["jobs"] == "5" and item["work"] == "[10,10,10,10]", line
            expected = "[10,5,5,5]" if op == "line" else "[5,5,5,5]"
            assert item["entered"] == item["restored"] == expected, line
            assert (int(item["prep"]) > 0) == (op == "line"), line
    ask("Q4 LINE INFO", "Q4 LINE INFO 0")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("bochs", type=Path)
    p.add_argument("efi", type=Path)
    p.add_argument("out", type=Path)
    a = p.parse_args()
    for cpu in (TGL, "corei7_skylake_x"):
        exercise(a.bochs, a.efi, a.out / cpu, cpu, swap=True, extra=check, timeout=900)
