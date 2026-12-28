"""Check development panels at both vocabulary boundaries with IGA and Rust."""
from collections import Counter
from pathlib import Path
import argparse
import struct
import tempfile
import audit
import assemble
import head_asm as head


class Memory:
    """Sparse A32 memory. Uninitialized accesses are errors."""
    def __init__(self):
        self.ranges = []

    def put(self, base, data):
        self.ranges.append((base - assemble.BASE, bytearray(data)))

    def __len__(self):
        return head.INPUT + 65536 - assemble.BASE

    def region(self, key):
        for start, data in self.ranges:
            if start <= key.start and key.stop <= start + len(data):
                return data, slice(key.start - start, key.stop - start)
        raise ValueError(f"unmapped: {assemble.BASE + key.start:x}")

    def __getitem__(self, key):
        data, loc = self.region(key)
        return data[loc]

    def __setitem__(self, key, value):
        data, loc = self.region(key)
        data[loc] = value


def validate(iga, packed):
    if len(packed) != 2*8192 + 5*(20480+64):
        raise ValueError("wrong CPU reference")
    with tempfile.TemporaryDirectory() as tmp:
        for byte in [False, True]:
            _, lines, _ = head.build(iga, Path(tmp), byte)
            for k, row in enumerate((0, 16, 33792, 151904, 151920)):
                block = 16384 + k*(20480+64)
                weights = head.WEIGHTS + row * 1280
                expected = packed[block+20480:block+20480+64]
                # Include highest slot and deliberately out-of-range dispatch
                # values, without consuming any of the new test activations.
                slot = int(byte) + (6 if k >= 3 else 0)
                xbase = head.INPUT + 8192*slot
                outbase = head.RESULTS + (slot << 20) + 4*row
                mem = Memory()
                mem.put(assemble.BASE+84*4096+128, struct.pack("<I", slot | 0xffff0000) + bytes(60))
                mem.put(weights, packed[block:block+20480])
                mem.put(xbase, packed[byte*8192:(byte+1)*8192])
                mem.put(outbase, bytes(64))
                reads, writes = Counter(), Counter()
                for group in (row//8, row//8+1):
                    audit.run_group(lines, group, mem, reads, writes)
                if reads != audit.footprint((weights,5120,1), (xbase,1536,2)):
                    raise ValueError("read footprint")
                if writes != audit.footprint((outbase,16,1)):
                    raise ValueError("write footprint")
                offset = outbase - assemble.BASE
                if mem[offset:offset+64] != expected:
                    raise ValueError(("arithmetic mismatch", byte, row))
                if row == 151920:
                    last = Counter()
                    audit.run_group(lines, 0xffffffff, mem, Counter(), last)
                    if last != audit.footprint((outbase+32,8,1)):
                        raise ValueError("group clamp")
            print(f"dev=7/14 byte={int(byte)} rows=80 groups=64 load=ok store=ok clamp=ok bits=ok")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("iga", type=Path)
    p.add_argument("audit", type=Path)
    args = p.parse_args()
    validate(args.iga.resolve(), args.audit.read_bytes())
