"""Interpret the disassembled EU programs on the fixed development panels."""
import argparse
from collections import Counter
from pathlib import Path
import struct
import tempfile

import speed_asm as speed
import assemble
import head_asm as head
import audit
from head_audit import Memory


class SpeedMemory(Memory):
    def __len__(self):
        return speed.EXT + (32 << 20) - assemble.BASE


def checksum(panel, x):
    words = list(struct.unpack("<5120I", panel))
    fields = list(struct.unpack_from("<1536I", x))
    result = [0]*16
    for lane in range(16):
        for v in words[lane::16] + fields[lane % 8::8]:
            result[lane] ^= v
    return struct.pack("<16I", *result)


def validate(iga, data):
    if len(data) != 16384+5*20544:
        raise ValueError("wrong development data length")
    x = data[8192:16384]
    panels = {}
    for i, row in enumerate((0, 16, 33792, 151904, 151920)):
        base = 16384+i*20544
        panels[row] = data[base:base+20480], data[base+20480:base+20544]
    with tempfile.TemporaryDirectory() as root:
        for name in speed.NAMES:
            _, lines, _ = speed.build(iga, Path(root), name)
            pair = name == "PAIR32"
            width = 8 if name in ("GROUP8", "XOR8") else 16
            threads = 4 if pair else 8
            # Both ends of A32, the last local ID and highest extended slot.
            cases = [(0, 0), (151904, 151904)] if pair else [(r, r) for r in panels]
            if name in ("GROUP8", "BLOCK16"):
                cases += [(33792, 0), (33808, 16)]
            for row, source in cases:
                entries = [panels[source]]
                if pair:
                    entries.append(panels[source+16])
                weight = b"".join(b for b, _ in entries)
                expected = b"".join(v for _, v in entries)
                if name == "XOR8":
                    expected = checksum(weight, x)
                slot = 31 if row >= 151904 else 0
                y = speed.EXT + (slot << 20) + 4*row
                w = head.WEIGHTS + source*1280
                xb = head.INPUT + (slot % 4)*8192
                mem = SpeedMemory()
                mem.put(w, weight)
                mem.put(xb, x)
                mem.put(y, bytes(len(expected)))
                reads, writes = Counter(), Counter()
                for j in range(16//width):
                    index = row//(32 if pair else width)+j
                    group, local = divmod(index, threads)
                    if row + len(expected)//4 == speed.ROWS and j == 16//width-1:
                        group, local = 0xffffffff, 0xffffffff
                    curbe = struct.pack("<III", slot | 0xffff0000, local,
                                        15 if row != source else 0xffffffff) + bytes(52)
                    a = assemble.BASE+84*4096+128
                    if j == 0:
                        mem.put(a, curbe)
                    else:
                        mem[a-assemble.BASE:a-assemble.BASE+64] = curbe
                    audit.run_group(lines, group, mem, reads, writes, simd=width)
                if reads != audit.footprint((w, len(weight)//4, 1), (xb, 1536, 16//width)):
                    raise ValueError((name, row, "unexpected load footprint"))
                if writes != audit.footprint((y, len(expected)//4, 1)):
                    raise ValueError((name, row, "unexpected stores"))
                at = y-assemble.BASE
                if mem[at:at+len(expected)] != expected:
                    raise ValueError((name, row, "wrong bits"))
            print(f"dev=7/14 {name} panels={len(cases)*(1+int(pair))} "
                  "footprints=ok clamp=ok bits=ok")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("iga", type=Path)
    p.add_argument("panels", type=Path)
    args = p.parse_args()
    validate(args.iga.resolve(), args.panels.read_bytes())
