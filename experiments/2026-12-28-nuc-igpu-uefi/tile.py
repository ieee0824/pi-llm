"""Make the fixed 16 x 2048 QW41 projection fixture and an independent oracle.

Only the little-endian raw codes, weight scales and activation vector go over
the wire. Neither the model nor the extracted weights are stored in Git.
"""
import argparse
import hashlib
import math
from pathlib import Path
import struct
import zlib

ROOT = Path(__file__).resolve().parents[2]
MODEL = ROOT / "build/nuc/qwen-3b/boot/model.sfm"
HIDDEN = ROOT / "build/nuc/code-draft/host/hidden.bin"
MODEL_SHA = "b8d9a64357de5a2f39d398cad24d84077a937b0061f1f963c0cc0bde12af07b7"
HIDDEN_SHA = "0068dff143839c522b4323b733f37c3dbf4c9212e71108600735e9fd5032b6d6"
ROW = 33792
KEY = (7, 14)
SIZE = 28672
TILE_SHA = "5d5c325a6396b7bd6422b45cdf000e51474227b11c577f7a617cb7d6f1f3d7d2"


def validate(data):
    if len(data) != SIZE or hashlib.sha256(data).hexdigest() != TILE_SHA:
        raise ValueError("wrong projection fixture")


def proof_lines(data):
    validate(data)
    dots, terms, scores = oracle(data)
    return [
        "IGPU TILE dots=1024 terms=1024 scores=16 dots_crc=%08x terms_crc=%08x" %
        (zlib.crc32(struct.pack("<1024i", *dots)), zlib.crc32(struct.pack("<1024I", *terms))),
        "IGPU SCORES bits=" + ",".join(f"{v:08x}" for v in scores)
    ]


FLOAT = struct.Struct("<f")


def make(model, hidden):
    def checked(f, digest):
        h = hashlib.sha256()
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
        if h.hexdigest() != digest:
            raise ValueError("unexpected input: " + str(f.name))
        f.seek(0)

    with hidden.open("rb") as f:
        checked(f, HIDDEN_SHA)
        found = [r[8:] for r in iter(lambda: f.read(8 + 8192), b"")
                 if struct.unpack_from("<II", r) == KEY]
        if len(found) != 1 or len(found[0]) != 8192:
            raise ValueError("missing or duplicate activation")
    with model.open("rb") as f:
        checked(f, MODEL_SHA)
        f.seek(64 + ROW * 1024)
        codes = f.read(16384)
        f.seek(64 + 151936 * 1024 + ROW * 256)
        scales = f.read(4096)
    return codes + scales + found[0]


def f32(x):
    return FLOAT.unpack(FLOAT.pack(x))[0]


def bits(x):
    return struct.unpack("<I", FLOAT.pack(x))[0]


def oracle(data):
    """Decode pre-panel QW41 layout independently of Rust and of the GPU."""
    if len(data) != SIZE:
        raise ValueError("wrong tile length")
    scales = struct.unpack_from("<1024f", data, 16384)
    inputs = struct.unpack_from("<2048f", data, 20480)
    if not all(math.isfinite(x) and abs(x) <= 65536 for x in scales + inputs):
        raise ValueError("invalid fixture")
    dots, terms, sums = [], [], [0.] * 16
    for g in range(64):
        x = inputs[g * 32:(g + 1) * 32]
        peak = max(map(abs, x))
        factor = f32(peak / 32767)
        inv = f32(32767 / peak) if peak else 0.
        quant = [int(f32(f32(a * inv) + math.copysign(.5, a))) for a in x]
        for row in range(16):
            dot = 0
            for c, a in enumerate(quant):
                b = data[g * 256 + c // 8 * 64 + row * 4 + c % 4]
                dot += (((b >> (c % 8 // 4 * 4)) & 15) - 8) * a
            term = f32(f32(f32(dot) * factor) * scales[row * 64 + g])
            sums[row] = f32(sums[row] + term)
            dots.append(dot)
            terms.append(bits(term))
    return dots, terms, list(map(bits, sums))


def overview(data):
    dots, terms, scores = oracle(data)
    print(f"QW41 C task={KEY[0]} position={KEY[1]} first_row={ROW} shape=16x2048")
    print(f"bytes={len(data)} crc32={zlib.crc32(data):08x} sha256={hashlib.sha256(data).hexdigest()}")
    print("dots_crc32=%08x terms_crc32=%08x" %
          (zlib.crc32(struct.pack("<1024i", *dots)), zlib.crc32(struct.pack("<1024I", *terms))))
    print("scores=" + ",".join(f"{v:08x}" for v in scores))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("dest", type=Path)
    p.add_argument("--model", type=Path, default=MODEL)
    p.add_argument("--hidden", type=Path, default=HIDDEN)
    args = p.parse_args()
    raw = make(args.model, args.hidden)
    validate(raw)
    overview(raw)
    if args.dest.exists():
        if args.dest.read_bytes() != raw:
            raise SystemExit("refusing to overwrite a different file")
    else:
        with args.dest.open("xb") as f:
            f.write(raw)
