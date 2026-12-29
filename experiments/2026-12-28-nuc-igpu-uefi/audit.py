"""Check the three fixed IGA programs against the host Rust image.

Interprets only the straight-line ALU and A32 subset used here, with sequential
memory. No timing, cache, coherency, scoreboard or driver emulation. All reads
and writes must match the fixed allowed footprints, not just their page bounds.
"""
import argparse
from collections import Counter
from pathlib import Path
import re
import struct
import tempfile

import assemble as isa
from probe import check, simd_expected
import tile

U32 = struct.Struct("<I")
FORMATS = {k: struct.Struct("<" + f) for k, f in
           (("ud", "I"), ("d", "i"), ("uw", "H"), ("w", "h"), ("f", "f"))}
REG = re.compile(r"r(\d+)\.(\d+)<([^>]+)>:([a-z]+)$")
INSTR = re.compile(r"(\(W\) )?(\S+) \((1|8|16)\|M0\) (.*)$")


def operand(s, lane):
    reg = REG.fullmatch(s)
    if reg:
        n, sub, region, t = reg.groups()
        if region == "1":
            pos = lane
        elif region in ("0;1,0", "0"):
            pos = 0
        elif region in ("8;8,1", "16;16,1", "1;1"):
            pos = lane
        elif region == "16;8,2":
            pos = lane * 2
        else:
            raise ValueError("unsupported region " + s)
        fmt = FORMATS[t]
        return fmt, int(n) * 32 + (int(sub) + pos) * fmt.size
    a, t = s.split(":")
    if t == "uv":
        return None, (int(a, 0) >> (4 * lane)) & 15
    return None, float(a) if t == "f" else int(a, 0)


def run_group(lines, group, memory, reads, writes, *, simd=8):
    check(simd in (8, 16), "unsupported mask width")
    regs = bytearray(128 * 32)
    U32.pack_into(regs, 4, group)
    curbe = 84 * 4096 + 128
    regs[32:96] = memory[curbe:curbe+64]
    fence = False

    def get(s, j):
        fmt, a = operand(s, j)
        return fmt.unpack_from(regs, a)[0] if fmt else a

    pc, count, predicate = 0, 0, False
    while pc < len(lines):
        line = lines[pc]
        pc += 1
        count += 1
        check(count <= 64 * len(lines), "loop not bounded")
        if line.startswith("(W&f0.0) jmpi L"):
            if predicate:
                pc = int(re.search(r"jmpi L(\d+)", line)[1]) // 16
            continue
        fields = INSTR.fullmatch(line.split(" //")[0].split(" {")[0].strip())
        check(fields, "unknown instruction", line)
        wide, op, width, args = fields.groups()
        cond = args.startswith("(ne)f0.0 ")
        dst, *src = args.removeprefix("(ne)f0.0 ").removeprefix("(lt)f0.0 ").split()
        lanes = range(int(width) if wide else min(int(width), simd))
        if op == "send.dc0":
            if src[-1].lower() == "0x0219e000":
                check(dst == "r70", line)
                fence = True
                continue
            check(not wide and width == "16" and simd == 16 and not fence, line)
            size = {0x021802ff: 32, 0x022803ff: 64, 0x024804ff: 128}[int(src[-1], 16)]
            header = struct.unpack_from("<8I", regs, int(src[0][1:])*32)
            check(not any(header[:2]+header[3:]) and header[2] < 2**28, "A32 header")
            va = header[2]*16
            offset = va - isa.BASE
            check(0 <= offset <= len(memory)-size, "block address", hex(va))
            at = int(dst[1:])*32
            regs[at:at+size] = memory[offset:offset+size]
            reads.update(range(va, va+size, 4))
        elif op == "send.ts":
            check(fence and src[0] == "r112" and "EOT" in line and line == lines[-1], line)
            return
        elif op == "send.dc1":
            check(not wide and int(width) in (8, 16) and int(width) <= simd and not fence, line)
            load, store = ((0x02106eff, 0x04026eff) if width == "8" else (0x04205eff, 0x08025eff))
            base = int(src[0][1:]) * 32
            for j in lanes:
                va = U32.unpack_from(regs, base + 4*j)[0]
                offset = va - isa.BASE
                check(0 <= offset <= len(memory)-4 and va % 4 == 0, "address", hex(va))
                if int(src[-1], 16) == load:
                    reads[va] += 1
                    at = int(dst[1:]) * 32 + 4*j
                    regs[at:at+4] = memory[offset:offset+4]
                else:
                    check(int(src[-1], 16) == store and dst == "null", line)
                    writes[va] += 1
                    at = base + 4*int(width) + 4*j
                    memory[offset:offset+4] = regs[at:at+4]
        elif dst == "acc0.0<1>:f":
            check(op == "mov" and width == "16" and get(src[0], 0) == 0, line)
        else:
            # Resolve all sources before writing an overlapping destination.
            values = []
            for j in lanes:
                a = get(src[0], j)
                b = get(src[1], j) if len(src) >= 2 else None
                if op == "add":
                    v = a + b
                    if cond:
                        predicate = v != 0
                elif op == "sel":
                    check(args.startswith("(lt)f0.0 "), "sel condition")
                    v = min(a, b)
                elif op == "dp4a":
                    def four(value, typ):
                        packed = U32.pack(value & 0xffffffff)
                        return struct.unpack("<4B" if typ.endswith(":ud") else "<4b", packed)
                    v = a + sum(x*y for x,y in zip(four(b, src[1]), four(get(src[2], j), src[2])))
                elif op == "mul":
                    v = a * b
                elif op == "mov":
                    v = a
                elif op == "and":
                    v = a & b
                elif op == "xor":
                    v = a ^ b
                elif op == "shr":
                    v = a >> b
                elif op == "shl":
                    v = a << b
                else:
                    raise ValueError(line)
                values.append(v)
            for j, v in enumerate(values):
                fmt, at = operand(dst, j)
                fmt.pack_into(regs, at, v)
    raise ValueError("missing EOT")


def footprint(*regions):
    accesses = Counter()
    for start, count, uses in regions:
        for addr in range(start, start+4*count, 4):
            accesses[addr] += uses
    return accesses


def audit(iga, path, sample):
    tile.validate(sample)
    memory = bytearray(path.read_bytes())
    check(len(memory) == 96*4096, "wrong image length")
    expected = tile.oracle(sample)
    with tempfile.TemporaryDirectory() as d:
        for name, page, count, load, store in [
            ("LEGACY", None, 2, [(isa.INPUT, 64, 1)], [(isa.OUTPUT, 80, 1)]),
            ("KERNEL", 85, 2, [(isa.INPUT, 64, 1)], [(isa.OUTPUT, 80, 1)]),
            ("TILE", 86, 128, [(isa.WEIGHTS, 4096, 1), (isa.PAIRS, 1024, 2),
                              (isa.SCALES, 1024, 1), (isa.FACTORS, 64, 16)],
             [(isa.DOTS, 1024, 1), (isa.TERMS, 1024, 1)]),
            ("SUM", 87, 2, [(isa.TERMS, 1024, 1)], [(isa.SCORES, 16, 1)]),
        ]:
            machine, lines, _ = isa.assemble(iga, Path(d), name)
            if page is not None:
                check(machine == memory[page*4096:page*4096+len(machine)], "wrong shader in image")
            reads, writes = Counter(), Counter()
            buf = memory if page else memory.copy()
            for group in range(count):
                run_group(lines, group, buf, reads, writes)
            check(reads == footprint(*load), "read footprint", name)
            check(writes == footprint(*store), "write footprint", name)
            if name in ("LEGACY", "KERNEL"):
                dots = struct.unpack_from("<16i", buf, isa.OUTPUT + 256 - isa.BASE)
                delta = [a-b for a,b in zip(dots, simd_expected(), strict=True)]
                check(delta == ([0]*16 if page else ([0]*4 + [123200]*4)*2), delta)
            elif name == "TILE":
                check(list(struct.unpack_from("<1024i", buf, isa.DOTS-isa.BASE)) == expected[0], "dots")
                check(list(struct.unpack_from("<1024I", buf, isa.TERMS-isa.BASE)) == expected[1], "terms")
            else:
                check(list(struct.unpack_from("<16I", buf, isa.SCORES-isa.BASE)) == expected[2], "scores")
            print(f"{name} groups={count} reads={reads.total()} writes={writes.total()} addresses=ok arithmetic=ok")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("iga", type=Path)
    p.add_argument("image", type=Path)
    p.add_argument("sample", type=Path)
    args = p.parse_args()
    audit(args.iga.resolve(), args.image, args.sample.read_bytes())
