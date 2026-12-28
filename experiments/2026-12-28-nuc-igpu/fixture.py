"""Package four normalized rows and existing predictions. No model weights here."""
from pathlib import Path
import argparse
import hashlib
import math
import struct

HERE = Path(__file__).resolve().parent
TRACE = HERE.parent / "2026-12-28-nuc-3b-code/board/coding/1-zswap-3-40-dep-80-70-70-soft-wide.log"
HIDDEN = HERE.parents[1] / "build/nuc/code-draft/host/hidden.bin"
TRACE_SHA = "40794e289cdb936d4b9d9c8a4f769519b1e9b6f9ef439dab2dcc5eb2da400721"
HIDDEN_SHA = "0068dff143839c522b4323b733f37c3dbf4c9212e71108600735e9fd5032b6d6"
RECORD = struct.Struct("<II2048f")


def rows(hidden, trace, task):
    if task not in (1, 8) or len(hidden) != 719 * RECORD.size:
        raise ValueError("wrong task or input length")
    current, n, expected = 0, 0, {}
    for line in trace.splitlines():
        fields = line.removeprefix("> ").split()
        if not fields:
            continue
        if fields[0] == "INPUT":
            current += 1
            n = 0
        if fields[0] == "TOKEN":
            _, top, runner, score, second, _ = fields
            expected[current, n] = struct.pack("<4I", int(top), int(runner), int(score, 16), int(second, 16))
            n += 1
    if current != 8 or len(expected) != 719:
        raise ValueError("wrong trace")
    out = bytearray(struct.pack("<4sI", b"IGP1", task))
    for i, key in enumerate(expected):
        off = i * RECORD.size
        if struct.unpack_from("<II", hidden, off) != key:
            raise ValueError("out of order hidden features")
        if key[0] == task and key[1] < 4:
            vector = hidden[off+8:off+RECORD.size]
            if not all(map(math.isfinite, struct.unpack("<2048f", vector))):
                raise ValueError("nonfinite projection input")
            out.extend(expected[key] + vector)
    if len(out) != 8 + 4 * (16 + 2048 * 4):
        raise ValueError("missing records")
    return out


def pack(task, path):
    a = path.read_bytes()
    b = TRACE.read_bytes()
    for data, digest in ((a, HIDDEN_SHA), (b, TRACE_SHA)):
        if hashlib.sha256(data).hexdigest() != digest:
            raise ValueError("wrong input digest")
    return rows(a, b.decode(), task)


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("stage", choices=("dev", "reserve"))
    p.add_argument("out", type=Path)
    p.add_argument("--hidden", type=Path, default=HIDDEN)
    args = p.parse_args()
    data = pack({"dev": 1, "reserve": 8}[args.stage], args.hidden)
    with args.out.open("xb") as out:
        out.write(data)
    print(args.stage, len(data), hashlib.sha256(data).hexdigest())
