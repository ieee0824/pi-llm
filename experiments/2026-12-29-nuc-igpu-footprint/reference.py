"""Derive fingerprints from CPU scores only. Takes the local development export."""
from pathlib import Path
import argparse
import heapq
import struct
import sys
import zlib

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-28-nuc-igpu-reuse"))
from board import vocab, check

PANELS = (16, 64, 128, 256, 512, 1024, 4096, 9496)
SHADERS = tuple(f"fold{n}" for n in PANELS[:-1]) + ("stripe",)


def export(path):
    nbytes = vocab.ROWS * 4
    wanted = vocab.expected()
    with path.open("rb") as f:
        f.seek(vocab.WEIGHTS * 2 + 65536)
        for pos in range(4):
            entry = f.read(nbytes)
            check(len(entry) == nbytes, "truncated scores")
            check(f"{zlib.crc32(entry):08x}" == vocab.CRCS[pos], "wrong CPU fixture")
            for n, name in zip(PANELS, SHADERS):
                size = n * 16 * 4
                # Repeat whole panels and then the prefix of the final group.
                values = entry[:size] * (nbytes//size) + entry[:nbytes % size]
                scores = struct.unpack(f"<{vocab.ROWS}f", values)
                a, b = heapq.nlargest(2, range(vocab.ROWS), key=scores.__getitem__)
                u, v = (struct.unpack_from("<I", values, i*4)[0] for i in (a, b))
                if n == PANELS[-1]:
                    check((a, b, u, v) == wanted[pos], "inconsistent full-size reference")
                print(f"{pos} {name} {zlib.crc32(values):08x} {a} {b} {u:08x},{v:08x}")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("export", type=Path)
    export(p.parse_args().export)
