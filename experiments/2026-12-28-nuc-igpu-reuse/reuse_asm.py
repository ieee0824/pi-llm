"""Batch QW41 C across real positions, targeting Tiger Lake Xe-LP directly."""
import argparse
from collections import Counter
from pathlib import Path
import re
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-28-nuc-igpu-speed"))
import speed_asm as speed
import assemble
import head_asm as head

DEST = speed.DEST.with_name("reuse_words.rs")
PACKED_X = head.INPUT + 32768
SLOTS = 52
WIDTHS = (2, 3, 4)


def source(n, share=True):
    if n not in WIDTHS:
        raise ValueError(n)
    code = []

    def emit(op, args, lanes=16):
        code.append(f"{op} ({lanes}|M0) {args}")

    def scalar(op, dst, src, value):
        emit(op, f"r{dst}.0<1>:ud r{src}.0<0;1,0>:ud {value}:ud", 1)

    def vector(op, dst, src, other, t="ud"):
        emit(op, f"r{dst}.0<1>:{t} r{src}.0<8;8,1>:{t} {other}")

    def load(dst, header, base, offset, count):
        assert offset % 16 == 0
        emit("add", f"r{header}.2<1>:ud r{base}.0<0;1,0>:ud 0x{offset//16:08x}:ud", 1)
        emit("send.dc0", f"r{dst} r{header} null 0x0 0x{speed.BLOCK[count]:08x}")

    # r1 is an immutable thread record. Each thread covers one complete
    # 16-row panel in all columns. The largest first slot depends on n.
    emit("sel", "(lt)f0.0 r3.0<1>:ud r0.1<0;1,0>:ud 1186:ud", 1)
    scalar("shl", 3, 3, 3)
    emit("and", "r4.0<1>:ud r1.1<0;1,0>:ud 7:ud", 1)
    emit("add", "r3.0<1>:ud r3.0<0;1,0>:ud r4.0<0;1,0>:ud", 1)
    emit("sel", f"(lt)f0.0 r4.0<1>:ud r1.0<0;1,0>:ud {SLOTS-n}:ud", 1)
    emit("mov", "r14.0<1>:uw 0x76543210:uv", 8)
    emit("mov", "r14.8<1>:uw 0xfedcba98:uv", 8)
    emit("mov", "r16.0<1>:ud r14.0<8;8,1>:uw")
    vector("shl", 16, 16, "2:ud")
    scalar("shl", 12, 3, 6)
    scalar("shl", 13, 4, 20)
    vector("add", 6, 16, "r12.0<0;1,0>:ud")
    vector("add", 6, 6, "r13.0<0;1,0>:ud")
    scalar("shl", 8, 3, 10)
    scalar("shl", 13, 3, 8)
    emit("add", "r8.0<1>:ud r8.0<0;1,0>:ud r13.0<0;1,0>:ud", 1)
    emit("mov", "r10.0<1>:ud 0:ud", 1)
    inputs = {2: (128, 64), 3: (128, 128, 32), 4: (128, 128, 128)}[n]
    for h in range(80, 83+len(inputs)):
        emit("mov", f"r{h}.0<1>:ud 0:ud", 8)
    emit("mov", "r2.0<1>:d 64:d", 1)
    emit("mov", "r18.0<1>:d 0:d")
    for j in range(n):
        emit("mov", f"r{62+2*j}.0<1>:f 0x0:f")

    code.append("group_loop:")
    for k, count in enumerate((128, 128, 64)):
        load(20+4*k, 80+k, 8, head.WEIGHTS+128*k, count)
    # Layout is [column-group][position][lo,hi,factor/correction].
    # The first n of four positions are contiguous. No reads of a 4th
    # activation when comparing width 3.
    for k, count in enumerate(inputs):
        load(30+4*k, 83+k, 10, PACKED_X+128*k, count)
    for j in range(n):
        x = 30+3*j
        for i in range(4):
            # Preserve each pair of expanded nibble columns until its final use.
            w = 92+4*i
            if not j or not share:
                vector("and", w, 20+2*i, "0x0f0f0f0f:ud")
                vector("shr", w+2, 20+2*i, "4:ud")
                vector("and", w+2, w+2, "0x0f0f0f0f:ud")
            for b in range(2):
                for p, t in enumerate(("ud", "d")):
                    dst = 52+4*b+2*p
                    acc = dst if i else 18
                    emit("dp4a", f"r{dst}.0<1>:d r{acc}.0<1;1>:d "
                         f"r{w+2*b}.0<1;1>:d r{x+p}.{i*2+b}<0>:{t}")
        # No reassociation of FP terms. Each output owns its own registers.
        vector("add", 52, 52, "r56.0<8;8,1>:d", "d")
        vector("add", 54, 54, "r58.0<8;8,1>:d", "d")
        vector("shl", 54, 54, "8:ud", "d")
        vector("add", 52, 52, "r54.0<8;8,1>:d", "d")
        vector("add", 52, 52, f"r{x+2}.1<0;1,0>:d", "d")
        emit("mov", "r60.0<1>:f r52.0<8;8,1>:d")
        vector("mul", 60, 60, f"r{x+2}.0<0;1,0>:f", "f")
        vector("mul", 60, 60, "r28.0<8;8,1>:f", "f")
        vector("add", 62+2*j, 62+2*j, "r60.0<8;8,1>:f", "f")
    scalar("add", 8, 8, 20)
    scalar("add", 10, 10, 24)
    emit("add", "(ne)f0.0 r2.0<1>:d r2.0<0;1,0>:d -1:d", 1)
    emit("(W&f0.0) jmpi", "group_loop", 1)

    for j in range(n):
        # Distinct store payloads so dependent writes never reuse a live address.
        a = (72, 76, 42, 46)[j]
        vector("add", a, 6, f"0x{speed.EXT+(j<<20):08x}:ud")
        emit("mov", f"r{a+2}.0<1>:ud r{62+2*j}.0<8;8,1>:ud")
        emit("send.dc1", f"null r{a} null 0x0 0x{speed.STORE16:08x}")
    emit("send.dc0", "r70 r0 null 0x0 0x0219e000", 8)
    emit("mov", "r71.0<1>:ud r70.0<8;8,1>:ud", 8)
    emit("(W) mov", "acc0.0<1>:f 0x0:f", 16)
    emit("mov", "r112.0<1>:ud r0.0<8;8,1>:ud", 8)
    code.append("send.ts (8|M0) null r112 null 0x0 0x02000000 {EOT}")
    return "\n".join(code)+"\n"


def build(iga, tmp, n, share=True):
    if n == 1:
        return speed.build(iga, tmp, "BLOCK16")
    name = ("BATCH" if share else "REPEAT") + str(n)
    sizes = {2: (128, 128, 64, 128, 64),
             3: (128, 128, 64, 128, 128, 32),
             4: (128, 128, 64, 128, 128, 128)}[n]
    messages = Counter([f"0x{speed.BLOCK[k]:08x}" for k in sizes]+[f"0x{speed.STORE16:08x}"]*n)
    raw, lines, rust = assemble.assemble(iga, tmp, name, source=source(n,share),
                                         counts=(2*n,n,len(sizes)), messages=messages)
    if sum(s.startswith("dp4a ") for s in lines) != n*16:
        raise ValueError("wrong DP4A count")
    branches = [s for s in lines if "jmpi" in s]
    if len(branches) != 1 or not branches[0].startswith("(W&f0.0) jmpi L"):
        raise ValueError("expected uniform backedge")
    pc = int(re.search(r"jmpi L(\d+)", branches[0])[1])
    if pc%16 or "r80.2<1>" not in lines[pc//16]:
        raise ValueError("loop address")
    if any(s.startswith("(W") and "send" in s for s in lines):
        raise ValueError("unmasked send")
    return raw, lines, rust


def counts(lines, n):
    end = next(i for i,s in enumerate(lines) if "jmpi" in s)
    start = int(re.search(r"jmpi L(\d+)", lines[end])[1])//16
    loop = lines[start:end+1]
    weights = inputs = 0
    for line in loop:
        if not line.startswith("send.dc0 "):
            continue
        dst = int(line.split()[2][1:])
        read = int(re.search(r"rd:(\d+)", line)[1])*32
        if 20 <= dst < 30:
            weights += read
        elif 30 <= dst < 42:
            inputs += read
        else:
            raise ValueError(line)
    if (weights,inputs) != (320,96*n):
        raise ValueError("bad block read sizes")
    repeated = 64*len(loop) + len(lines)-len(loop)
    regs = max(int(k) for line in loop for k in re.findall(r"\br([0-9]+)\b", line))
    print(f"width={n} loop_insns={len(loop)} sends={sum('send.' in s for s in loop)} "
          f"dp4a={sum(s.startswith('dp4a ') for s in loop)} highest_base_reg={regs} "
          f"isa_per_panel={repeated} read_B={(weights+inputs)*64*9496} "
          f"read_B_per_pos={(weights+inputs)*64*9496/n:.1f} "
          f"output_B={speed.ROWS*n*4}")


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("iga", type=Path)
    p.add_argument("--write", action="store_true")
    args = p.parse_args()
    rust = "// Generated by experiments/2026-12-28-nuc-igpu-reuse/reuse_asm.py with IGA 12p1.\n"
    with tempfile.TemporaryDirectory() as d:
        for n in (1, *WIDTHS):
            for share in ([True, False] if n > 1 else [True]):
                raw, lines, text = build(args.iga.resolve(), Path(d), n, share)
                counts(lines,n)
                if n > 1 and share:
                    rust += text
    if args.write:
        DEST.write_text(rust)
    elif DEST.read_text() != rust:
        raise SystemExit("fixed shader bytes differ")
