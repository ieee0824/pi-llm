"""Verify offline by default or launch the fixed, paired, single-copy EFI once."""
import argparse
import hashlib
from pathlib import Path
from statistics import median
import sys

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
sys.path.insert(0, str(HERE))
from reference import PANELS, SHADERS
import board
from board import measure, check, records, vocab

EFI = ROOT / "build/nuc/igpu-footprint/esp11/EFI/BOOT/BOOTX64.EFI"
DIGEST = "e6a6e298254984bc09c5e4e5d92492896a99eaaa0067c20107e581c02fc150c7"
FINGERPRINTS = "ab053d1fd6a0931f0e58133f6c7dc2a51e16331f45a61027eb93a4df4f904c8a"
CONTROL = HERE.parent / "2026-12-28-nuc-igpu-speed/board-8.log"


def expected():
    data = (HERE / "expected.log").read_bytes()
    check(hashlib.sha256(data).hexdigest() == FINGERPRINTS, "CPU fingerprints changed")
    table = {}
    for line in data.decode("ascii").splitlines():
        pos, name, crc, top, second, bits = line.split()
        table[int(pos), name] = dict(crc=crc, top=top, second=second, bits=bits)
    check(set(table) == {(pos, key) for pos in range(4) for key in SHADERS}, "reference keys")
    return table


def verify(rows):
    baseline, top, tsc, gpu, wall, first, last = measure.controls(rows, 32, 20)
    board.cpu_batches(rows, tsc)
    outputs = records(rows, "HEAD", 32)
    fingerprints = expected()
    durations = []
    prev, total = first, 0.
    for pos in range(4):
        current = {}
        for i, name in enumerate(SHADERS if pos % 2 == 0 else SHADERS[::-1]):
            index = pos * 8 + i
            row = outputs[index]
            check(row["shader"] == name and int(row["pos"]) == pos
                  and int(row["step"]) == index, "unexpected schedule")
            check(int(row["rows"]) == vocab.ROWS, "incomplete matching rows")
            ref = fingerprints[pos, name]
            check(all(row[k] == v for k, v in ref.items()), "CPU fingerprint mismatch")
            if name == "stripe":
                top(row, pos)
                check(row["crc"] == vocab.CRCS[pos], "full projection changed")
            begin, end = int(row["begin"], 16), int(row["stamp"], 16)
            check(0 <= begin < 2**64 and 0 <= end < 2**64, "timestamp range")
            check(index or begin == first, "first timestamp")
            gap = ((begin-prev) & 0xffffffff)/gpu
            ms = ((end-begin) & 0xffffffff)/gpu
            check(0 <= gap < 5 and 0 < ms < 1000, "invalid timestamp")
            total += gap + ms
            current[name] = ms
            prev = end
        durations.append(current)
    check(prev == last and total <= wall*1.04+.1 and wall-total < max(5., wall*.20),
          "queue and GPU timestamps disagree")
    return durations, baseline, tsc, gpu, wall


def report(rows):
    obs, baseline, tsc, gpu, wall = verify(rows)
    measure.clocks(rows)
    print(f"TSC MHz={tsc/1000:.3f} timestamp MHz={gpu/1000:.3f} submission ms={wall:.3f}")
    for i, r in enumerate(obs):
        values = " ".join(f"{k}={r[k]:.4f}" for k in SHADERS)
        print(f"pos={i} {'measure' if i else 'warm'} cpu4_ms={baseline[i]['pool4']:.4f} {values}")
    prev = None
    for n, name in zip(PANELS, SHADERS):
        t = [r[name] for r in obs[1:]]
        effect = ""
        if prev:
            ratio = median(t) / median(prev)
            up = all(b > a for a, b in zip(prev, t)) and ratio >= 1.2
            effect = f" ratio_to_prev={ratio:.4f} increase={int(up)}"
        print(f"{name} panels={n} bytes={n*20480} min={min(t):.4f} median={median(t):.4f} "
              f"max={max(t):.4f} ms full={int(name=='stripe')}{effect}")
        prev = t
    # Historical comparison only. No input or clock pairing across boots.
    old = measure.verify(measure.replay(CONTROL.read_text()))[0]
    control = [r["block16"] for r in old[1:]]
    cpu = [r["pool4"] for r in baseline[1:]]
    full = [r["stripe"] for r in obs[1:]]
    lower = all(b < a for a, b in zip(control, full)) and median(full) <= .90 * median(control)
    ratios = ",".join(f"{a/b:.4f}" for a, b in zip(control, full))
    print(f"full_ms={median(full):.4f} cpu4_ms={median(cpu):.4f} "
          f"time_vs_cpu4={median(full)/median(cpu):.4f} weight_GB_s={vocab.WEIGHTS/median(full)/1e6:.4f}")
    print(f"cross_boot block16_ms={median(control):.4f} "
          f"speedup={median(control)/median(full):.4f} by_position={ratios} shorter={int(lower)}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--check", action="store_true")
    mode.add_argument("--board", action="store_true")
    parser.add_argument("log", nargs="?", type=Path)
    parser.add_argument("--efi", type=Path)
    parser.add_argument("--sha256")
    parser.add_argument("--timeout", type=int, default=300)
    a = parser.parse_args()
    if a.check != (a.log is None):
        parser.error("only --check omits the log path")
    if a.board or a.check:
        expected()
        board.checked_launch(a, EFI, DIGEST, report, "footprint", sweep=True)
    else:
        report(measure.replay(a.log.read_text(), report))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError) as e:
        sys.exit(f"Footprint check stopped ({e})")
