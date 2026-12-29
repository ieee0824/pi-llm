"""Static Xe-LP arithmetic ceilings, using verified 336-thread UEFI records."""
from collections import Counter
import hashlib
from pathlib import Path
import re
from statistics import median
import struct
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
import stream
from stream import session, check, vocab
import compare

CORE = session.ROOT / "nuc/src/igpu/ring/eu/head"
EUS, MACS = 48, 32


def counts(width):
    name = "BLOCK16" if width == 1 else f"BATCH{width}"
    words = (CORE / ("speed_words.rs" if width == 1 else "reuse_words.rs")).read_text()
    code = words.split(f"const {name}: ", 1)[1].split("];", 1)[0]
    data = []
    for row in code.splitlines():
        fields, _, desc = row.partition("// ")
        if not desc:
            continue
        values = [int(s, 16) for s in re.findall("0x([0-9a-f]{8}),", fields)]
        check(len(values) == 4, "instruction size")
        data.append((values, desc))
    image = b"".join(struct.pack("<4I", *op) for op, _ in data)
    digest = hashlib.sha256(image).hexdigest()
    check(f"IGA 12p1 {name} instructions={len(data)} bytes={len(image)} sha256={digest}\n"
          in stream.AUDIT.read_text(), "different kernel")
    end, = [i for i, (op, _) in enumerate(data) if op[0] & 127 == 0x20]
    offset = int.from_bytes(image[16*end+12:16*end+16], "little", signed=True)
    start = end + offset//16
    check(offset % 16 == 0 and 0 < start < end and f"jmpi L{start*16} " in data[end][1],
          "invalid loop")
    check(sum(op[3] == 64 and "r2.0<1>:d 64:d" in d for op, d in data[:start]) == 1 and
          "r2.0<1>:d r2.0<0;1,0>:d -1:d" in data[end-1][1], "iteration count")
    ops = Counter()
    for i, (op, desc) in enumerate(data):
        if op[0] & 127 == 0x58:
            check(start <= i < end and desc.startswith("dp4a (16|M0)") and
                  (op[0] >> 16) & 7 == 4, "unexpected dot product")
        if start <= i < end and re.match(r"\w+ \(16\|M0\)", desc):
            ops[desc.split()[0]] += 1
    check(set(ops) <= {"dp4a", "and", "shr", "shl", "mul", "add", "mov"} and
          ops["dp4a"] == 16 * width, "SIMD16 inventory")
    return ops


def main():
    h = session.read_logs([session.HERE / "board-13a.log", session.HERE / "board-13b.log"])
    check([r[1] for r in h.runs] == compare.PLAN and h.last == 10, "historical order")
    base = [r for r in h.runs[2:] if r[1] == "base"]
    check([r[0] for r in base] == [3, 10], "paired controls")
    check(all(r[4]["low"] == r[4]["high"] == "12" and int(r[4]["count"]) > 0 and
              r[4]["missing"] == "0" for r in base), "frequency assumption")
    clock = 12 * 50 / 3
    cpu = list(zip(*(c for c, _, _ in h.runs[0][2][1:])))
    gpu = list(zip(*([solo[0], batch[2], batch[3], batch[4]]
                     for r in base for _, solo, batch in r[2][1:])))
    print(f"assumed_clock_MHz={clock:.0f} EUs={EUS} MAC8_per_clock_per_EU={MACS} "
          f"peak_GMAC8_s={clock*EUS*MACS/1000:.3f}")
    for i, (cs, gs) in enumerate(zip(cpu, gpu)):
        w, c, g = i + 1, median(cs), median(gs)
        ops = counts(w)
        lanes = vocab.ROWS * 64
        macs = ops["dp4a"] * 4 * lanes
        check(macs == 2 * w * 2048 * vocab.ROWS, "byte plane accounting")
        dp_ms = macs / (clock * 1000 * EUS * MACS)
        mixed = sum(ops.values()) * lanes / (clock * 1000 * EUS * 8)
        print(f"width={w} loop_simd16={sum(ops.values())} dp4a={ops['dp4a']} "
              f"MAC8={macs} dp4a_peak_ms={dp_ms:.5f} shared_pipe_estimate_ms={mixed:.5f} "
              f"CPU4_ms={c:.5f} GPU_ms={g:.5f} "
              f"dp4a_only_threshold_MHz={clock*dp_ms/c:.3f} "
              f"dp4a_alone_above_all_cpu_samples={int(dp_ms>max(cs))}")


if __name__ == "__main__":
    main()
