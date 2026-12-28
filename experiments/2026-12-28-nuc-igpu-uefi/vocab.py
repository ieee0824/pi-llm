"""Read the pinned output projection and four saved activations, in RAM only."""
import hashlib
import statistics
import struct
import zlib
from pathlib import Path
import argparse
import tile

ROWS = 151936
WEIGHTS = ROWS * 1280
KEYS = ((7, 14), (4, 6), (5, 11), (2, 3))
SIZE = WEIGHTS + len(KEYS) * 8192
TRACE = Path(__file__).resolve().parent.parent / "2026-12-28-nuc-3b-code/board/coding/1-zswap-3-40-dep-80-70-70-soft-wide.log"
TRACE_SHA = "40794e289cdb936d4b9d9c8a4f769519b1e9b6f9ef439dab2dcc5eb2da400721"


def inputs(model=tile.MODEL, hidden=tile.HIDDEN):
    def verify(f, expected):
        h = hashlib.sha256()
        for block in iter(lambda: f.read(1024*1024), b""):
            h.update(block)
        if h.hexdigest() != expected:
            raise ValueError("file hash mismatch: " + str(f.name))

    with model.open("rb") as f:
        verify(f, tile.MODEL_SHA)
        f.seek(64)
        data = bytearray(SIZE)
        if f.readinto(memoryview(data)[:WEIGHTS]) != WEIGHTS:
            raise ValueError("model truncated")
    with hidden.open("rb") as f:
        verify(f, tile.HIDDEN_SHA)
        f.seek(0)
        seen = set()
        for record in iter(lambda: f.read(8200), b""):
            key = struct.unpack_from("<II", record)
            if key in KEYS:
                if key in seen or len(record) != 8200:
                    raise ValueError("duplicate or truncated activation")
                start = WEIGHTS + KEYS.index(key)*8192
                data[start:start+8192] = record[8:]
                seen.add(key)
    if len(seen) != len(KEYS):
        raise ValueError("missing input")
    check(hashlib.sha256(data).hexdigest() == SHA, "unexpected full projection")
    return data


def expected():
    raw = TRACE.read_bytes()
    if hashlib.sha256(raw).hexdigest() != TRACE_SHA:
        raise ValueError("trace mismatch")
    task = n = 0
    output = {}
    for line in raw.decode().splitlines():
        row = line.removeprefix("> ").split()
        if not row:
            continue
        if row[0] == "INPUT":
            task += 1
            n = 0
        elif row[0] == "TOKEN":
            if (task, n) in KEYS:
                output[task, n] = (int(row[1]), int(row[2]), int(row[3], 16), int(row[4], 16))
            n += 1
    return [output[k] for k in KEYS]


SHA = "789e4315447d33a5c1832883fb8d1b09745ecfd9c9e133d0dcf1e791c18d70c0"
CRCS = ("be348dd9", "67884b30", "639b3169", "c52b0bab")
ORDER = (0, 1, 3, 2, 4, 5, 7, 6)


def check(ok, message):
    if not ok:
        raise ValueError(message)


def verify(rows):
    """Check the numerical evidence before deriving per-stage durations."""
    def records(label, n):
        prefix = "IGPU " + label + " "
        result = [dict(w.split("=", 1) for w in line[len(prefix):].split())
                  for line in rows if line.startswith(prefix)]
        check(len(result) == n, f"expected {n} {label} records")
        return result

    def med(values, relative):
        m = statistics.median(values)
        check(m > 0 and all(abs(v/m-1) <= relative for v in values), "unstable clock")
        return m

    cpu, = records("CPU", 1)
    lanes = list(map(int, cpu["rows"].split(",")))
    check(int(cpu["restored"]) > 0 and len(lanes) == 4 and min(lanes) > 0 and
          sum(lanes) == int(cpu["verified"]) == 4*ROWS, "incomplete CPU verification")
    private, guard = records("PRIVATE", 2)
    check(private == dict(chunks="98", bytes=str(97*2097152+98*4096+65536),
                          weights=str(WEIGHTS), inputs="65536", slots="8"), "DMA layout")
    check(guard == dict(unchanged="1", reserved="98", until="poweroff"), "changed data")
    check(not any(s.startswith("IGPU MISMATCH ") for s in rows), "score mismatch")
    pinned = expected()

    def pair(row, index):
        a, b, x, y = pinned[index]
        check(int(row["pos"]) == index and int(row["top"]) == a and
              int(row["second"]) == b and row["bits"] == f"{x:08x},{y:08x}",
              "top two IDs or score bits differ from CPU trace")

    baselines = records("BASE", 4)
    for pos, base in enumerate(baselines):
        pair(base, pos)
    results = records("HEAD", 8)
    for step, (row, slot) in enumerate(zip(results, ORDER, strict=True)):
        pos = slot//2
        pair(row, pos)
        check(int(row["step"]) == step and row["shader"] == ("word", "byte")[slot%2]
              and int(row["rows"]) == ROWS and row["crc"] == CRCS[pos], "incomplete projection")

    clock, = records("CLOCK", 1)
    ticks = [int(s) for s in clock["tsc"].split(",")]
    check(len(ticks) == 3 and clock["us"] == "20000", "clock shape")
    cpu_rate = med(ticks, .04) / 20
    calibration = records("CAL", 3)
    ratios = [int(c["gpu"])/int(c["tsc"]) for c in calibration]
    gpu_rate = cpu_rate * med(ratios, .04)
    check(500000 < cpu_rate < 6000000 and 5000 < gpu_rate < 100000, "clock rate")
    queue, = records("QUEUE", 1)
    stamps = [int(queue["start"], 16)] + [int(r["stamp"], 16) for r in results]
    check(stamps[-1] == int(queue["end"], 16), "last timestamp")
    durations = [((b-a) & 0xffffffff) / gpu_rate for a,b in zip(stamps, stamps[1:])]
    wall = int(queue["ticks"])/cpu_rate
    check(all(0 < ms < 1000 for ms in durations) and sum(durations) <= wall*1.04+.1
          and wall-sum(durations) < max(5., .2*wall), "queue and GPU clocks disagree")
    output = [dict(single=int(b["single"])/cpu_rate, pool4=int(b["pool4"])/cpu_rate) for b in baselines]
    for step, slot in enumerate(ORDER):
        output[slot//2][results[step]["shader"]] = durations[step]
    check(all(0 < t < 1000 for row in output for t in row.values()), "elapsed time out of bounds")
    return output, cpu_rate, gpu_rate, wall


def report(rows):
    timings, tsc, gt, wall = verify(rows)
    print(f"TSC MHz={tsc/1000:.3f} GT MHz={gt/1000:.3f} submission ms={wall:.3f}")
    for i, entry in enumerate(timings):
        print("input", KEYS[i], "warm" if i == 0 else "measure",
              " ".join(f"{k}={entry[k]:.4f}ms" for k in ("single", "pool4", "word", "byte")))
    for name in ("single", "pool4", "word", "byte"):
        times = [t[name] for t in timings[1:]]
        print(f"{name} min={min(times):.4f} median={statistics.median(times):.4f} max={max(times):.4f} ms")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--model", type=Path, default=tile.MODEL)
    p.add_argument("--hidden", type=Path, default=tile.HIDDEN)
    p.add_argument("--log", type=Path, help="re-evaluate a recorded projection result")
    args = p.parse_args()
    if args.log:
        report(args.log.read_text().splitlines())
        raise SystemExit(0)
    data = inputs(args.model, args.hidden)
    print(f"size={len(data)} crc32={zlib.crc32(data):08x} sha256={hashlib.sha256(data).hexdigest()}")
    for key, (a,b,u,v) in zip(KEYS, expected(), strict=True):
        print(f"task={key[0]} pos={key[1]} top={a} second={b} bits={u:08x},{v:08x}")
