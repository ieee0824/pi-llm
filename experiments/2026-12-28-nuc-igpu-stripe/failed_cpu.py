"""Report CPU-only timing on an explicitly failed, never submitted launch."""
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-28-nuc-igpu-reuse"))
from board import check, cpu_batches, measure, records, vocab


def cpu_only(text):
    rows = text.splitlines()
    check(rows[-7:] == ["IGPU MAP bound=0 detached=0 pinned=0 submitted=0 drained=0",
          "IGPU STOP common-allocate", "DONE igpu", "> PING", "PONG", "> QUIT", "BYE"],
          "expected an allocation failure before submission")
    check(rows.count("> IGPU HEAD") == 1 and rows.count("IGPU DISPLAY words=98304 restored=1") == 3
          and rows.count(f"SEND head {vocab.SIZE}") == 1, "different command or input")
    check(not any(line.startswith(("IGPU HEAD ", "IGPU QUEUE ", "IGPU PRIVATE ",
                                   "IGPU MISMATCH ", "IGPU ENGINE ")) for line in rows),
          "not an unsubmitted run")
    clock, = records(rows, "CLOCK", 1)
    ticks = [int(s) for s in clock["tsc"].split(",")]
    check(len(ticks)==3 and clock["us"]=="20000", "clock calibration")
    tsc = measure.med(ticks)/20
    cpu, = records(rows, "CPU", 1)
    counts = [int(s) for s in cpu["rows"].split(",")]
    check(len(counts)==4 and min(counts)>0 and sum(counts)==20*vocab.ROWS
          and int(cpu["verified"])==4*vocab.ROWS and int(cpu["restored"])>0, "incomplete CPU")
    for i, (base, (a, b, x, y)) in enumerate(zip(records(rows, "BASE", 4), vocab.expected())):
        check(int(base["pos"])==i and int(base["top"])==a and int(base["second"])==b
              and base["bits"]==f"{x:08x},{y:08x}", "different CPU position")
    times = cpu_batches(rows, tsc)
    print(f"CPU only TSC_MHz={tsc/1000:.4f} GPU=not_submitted")
    for n, col in enumerate(zip(*times), 1):
        t = col[1:]
        print(f"n={n} warm_ms={col[0]:.4f} cpu4_ms={','.join(f'{v:.4f}' for v in t)} "
              f"median_ms={median(t):.4f} per_position_ms={median(t)/n:.4f}")


if __name__ == "__main__":
    cpu_only((HERE/"board-10-allocation.log").read_text())
