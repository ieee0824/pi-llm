"""Compare two model files by the network's shapes, independently of qwen.Layout."""
import hashlib
from pathlib import Path
import struct
import sys

D, KV, F, VOCAB, LAYERS = 896, 128, 4864, 151936, 24


def shape():
    yield 0, VOCAB, D
    for i in range(LAYERS):
        yield 3 * D + 2 * KV + (D if i == 0 else 0), D + 2 * KV, D
        yield 0, D, D
        yield 0, F, D
        yield 0, F, D
        yield 0, D, F


def verify(original, compact):
    for file, magic, length in [(original, b"QW41", 309012032), (compact, b"QW4B", 278139456)]:
        h = file.read(64)
        assert h == struct.pack("<5s4s3x9I16x", b"SFM2\x64", magic, length, D, KV, F,
                                LAYERS, 64, VOCAB, 32, 4096)
    unchanged = scales = vectors = 0
    for count, rows, cols in shape():
        vectors += count
        remaining = 4 * count + rows * cols // 2
        while remaining:
            n = min(remaining, 1 << 20)
            a = original.read(n)
            b = compact.read(n)
            assert len(a) == n and a == b
            unchanged += n
            remaining -= n
        remaining = rows * cols // 32
        while remaining:
            n = min(remaining, 1 << 16)
            a = original.read(n * 4)
            b = compact.read(n * 2)
            assert len(a) == n * 4 and len(b) == n * 2
            for (lo, hi), (value,) in zip(struct.iter_unpack("<HH", a), struct.iter_unpack("<H", b)):
                upward = lo > 32768 or (lo == 32768 and hi % 2)
                assert value == hi + int(upward)
            scales += n
            remaining -= n
    assert not original.read(1) and not compact.read(1)
    print(f"identical_code_and_vector_bytes={unchanged} vectors={vectors} weights={scales*32} verified_scales={scales}")


if __name__ == "__main__":
    src, dst = map(Path, sys.argv[1:])
    for f in (src, dst):
        with f.open("rb") as model:
            print(f.stat().st_size, hashlib.file_digest(model, "sha256").hexdigest())
    with src.open("rb") as orig, dst.open("rb") as smaller:
        verify(orig, smaller)
