"""Gen12LP SIMD16 QW41 C. Read activations once per 1/2/4 complete panels."""
from argparse import ArgumentParser
from collections import Counter
from pathlib import Path
import re
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent/"2026-12-28-nuc-igpu-reuse"))
import reuse_asm
from reuse_asm import assemble, speed, head
import translate
from translate import check

DEST = speed.DEST.with_name("share_words.rs")
# Widths not selected by a preset use their original instruction image.
SPECS = ([(n, 1, True, False) for n in range(1, 5)] +
         [(n, p, tight, False) for p in (2, 4) for tight in (False, True)
          for n in range(1, 5)] +
         [(n, 1, tight, True) for tight in (False, True) for n in range(1, 5)])


def symbol(n, panels, tight, joined):
    return f"S{n}P{panels}" + ("T" if tight else "") + ("J" if joined else "")


def source(n, panels, tight, joined):
    check((n, panels, tight, joined) in SPECS, "unknown experiment")
    lines = []
    reads = []
    threads = 8//panels

    def emit(op, args, lanes=16):
        lines.append(f"{op} ({lanes}|M0) {args}")

    def scalar(op, dst, src, value):
        emit(op, f"r{dst}.0<1>:ud r{src}.0<0;1,0>:ud {value}:ud", 1)

    def vector(op, dst, src, other, t="ud"):
        emit(op, f"r{dst}.0<1>:{t} r{src}.0<8;8,1>:{t} {other}")

    def load(dst, base, offset, count):
        h = 10+len(reads)
        check(h <= 24 and offset%16 == 0 and (
            26 <= dst < dst+count//32 <= 58 or
            (joined and panels == 1 and 96 <= dst < dst+count//32 <= 108)), "load window")
        emit("add", f"r{h}.2<1>:ud r{base}.0<0;1,0>:ud 0x{offset//16:08x}:ud", 1)
        emit("send.dc0", f"r{dst} r{h} null 0x0 0x{speed.BLOCK[count]:08x}")
        reads.append(count)

    # Exactly 1187 groups of 128 rows. Bound the local thread, group and
    # slot independently. Input/weight addresses cannot depend on payloads.
    emit("sel", "(lt)f0.0 r3.0<1>:ud r0.1<0;1,0>:ud 1186:ud", 1)
    scalar("shl", 3, 3, 3)
    emit("and", f"r4.0<1>:ud r1.1<0;1,0>:ud {threads-1}:ud", 1)
    if panels > 1:
        scalar("shl", 4, 4, panels.bit_length()-1)
    emit("add", "r3.0<1>:ud r3.0<0;1,0>:ud r4.0<0;1,0>:ud", 1)
    if n == 1:
        scalar("and", 4, 1, 15)
    else:
        emit("sel", f"(lt)f0.0 r4.0<1>:ud r1.0<0;1,0>:ud {52-n}:ud", 1)
    emit("mov", "r14.0<1>:uw 0x76543210:uv", 8)
    emit("mov", "r14.8<1>:uw 0xfedcba98:uv", 8)
    emit("mov", "r16.0<1>:ud r14.0<8;8,1>:uw")
    vector("shl", 16, 16, "2:ud")
    scalar("shl", 12, 3, 6)
    scalar("shl", 13, 4, 20)
    vector("add", 6, 16, "r12.0<0;1,0>:ud")
    vector("add", 6, 6, "r13.0<0;1,0>:ud")
    scalar("shl", 5, 3, 8)
    scalar("shl", 3, 3, 10)
    emit("add", "r3.0<1>:ud r3.0<0;1,0>:ud r5.0<0;1,0>:ud", 1)
    if n == 1:
        scalar("and", 4, 4, 3)
        scalar("shl", 4, 4, 9)
    else:
        emit("mov", "r4.0<1>:ud 0:ud", 1)
    steps = 2 if joined else 1
    emit("mov", f"r2.0<1>:d {64//steps}:d", 1)
    emit("mov", "r8.0<1>:d 0:d")
    for j in range(panels*n):
        emit("mov", f"r{84+2*j}.0<1>:f 0x0:f")
    loop = len(lines)
    lines.append("group_loop:")

    def weights(k):
        # Two alternating ten-register response windows. Issue the next
        # panel after the window's last use, before computing its neighbour.
        for j, count in enumerate((128, 128, 64)):
            load(26+(k%2)*10+j*4, 3, head.WEIGHTS+k*20480+128*j, count)

    if joined:
        for k in range(5):
            load(26+4*k, 3, head.WEIGHTS+128*k, 128)
    else:
        for k in range(min(panels, 2)):
            weights(k)
    xbase = head.INPUT + (0 if n == 1 else 32768) + (65536 if tight else 0)
    stride = (128 if tight else 96) if n == 1 else (512 if tight else 384)
    if joined and n == 1 and not tight:
        load(46, 4, xbase, 128)
        load(50, 4, xbase+128, 64)
    else:
        for g in range(steps):
            start = xbase+stride*g
            if tight and n > 1:
                x = 46 if not g else 96
                load(x, 4, start, 128)
                if n > 2:
                    load(x+4, 4, start+128, 64 if n == 3 else 128)
                load(x+2*n, 4, start+256, 32)
            else:
                x = 46 if not g else 96
                counts = (128,) if tight else {1:(64,32),2:(128,64),3:(128,128,32),
                                                  4:(128,128,128)}[n]
                for j, count in enumerate(counts):
                    load(x+sum(counts[:j])//32, 4, start+sum(counts[:j]), count)

    # r58:r73 = unpacked weight nibbles, r74:r81 = four integer
    # partial sums, r82:r83 = FP term, r84:r115 = independent outputs.
    for k in range(panels*steps):
        panel, g = divmod(k, steps)
        weight = 26+10*(k%2)
        for j in range(n):
            if tight and n > 1:
                base = 46 if not g else 96
                x = base+2*j
                meta = f"r{base+2*n}"
                ofs = 2*j
            else:
                base = 46 if not g else 49 if n == 1 and not tight else 96
                x = base+3*j
                meta, ofs = f"r{x+2}", 0
            for i in range(4):
                w = 58+4*i
                if not j:
                    vector("and", w, weight+2*i, "0x0f0f0f0f:ud")
                    vector("shr", w+2, weight+2*i, "4:ud")
                    vector("and", w+2, w+2, "0x0f0f0f0f:ud")
                for b in range(2):
                    for z, t in enumerate(("ud", "d")):
                        d = 74+4*b+2*z
                        emit("dp4a", f"r{d}.0<1>:d r{d if i else 8}.0<1;1>:d "
                             f"r{w+2*b}.0<1;1>:d r{x+z}.{2*i+b}<0>:{t}")
            vector("add", 74, 74, "r78.0<8;8,1>:d", "d")
            vector("add", 76, 76, "r80.0<8;8,1>:d", "d")
            vector("shl", 76, 76, "8:ud", "d")
            vector("add", 74, 74, "r76.0<8;8,1>:d", "d")
            vector("add", 74, 74, f"{meta}.{ofs+1}<0;1,0>:d", "d")
            emit("mov", "r82.0<1>:f r74.0<8;8,1>:d")
            vector("mul", 82, 82, f"{meta}.{ofs}<0;1,0>:f", "f")
            vector("mul", 82, 82, f"r{weight+8}.0<8;8,1>:f", "f")
            acc = 84 + 2*(panel*n+j)
            vector("add", acc, acc, "r82.0<8;8,1>:f", "f")
        if k+2 < panels:
            weights(k+2)
    scalar("add", 3, 3, steps*20)
    scalar("add", 4, 4, steps*stride//16)
    emit("add", "(ne)f0.0 r2.0<1>:d r2.0<0;1,0>:d -1:d", 1)
    emit("(W&f0.0) jmpi", "group_loop", 1)
    # Insert zeroed, non-overlapping headers before the counted loop.
    lines[loop:loop] = [f"mov (8|M0) r{10+i}.0<1>:ud 0:ud" for i in range(len(reads))]
    for k in range(panels):
        for j in range(n):
            addr = 12 + 4*(k*n+j)
            if addr >= 68:  # Keep the fence response and its consumer separate.
                addr += 4
            check(addr+3 < 84, "store window")
            vector("add", addr, 6, f"0x{speed.EXT+(j<<20)+k*64:08x}:ud")
            emit("mov", f"r{addr+2}.0<1>:ud r{84+2*(k*n+j)}.0<8;8,1>:ud")
            emit("send.dc1", f"null r{addr} null 0x0 0x{speed.STORE16:08x}")
    emit("send.dc0", "r70 r0 null 0x0 0x0219e000", 8)
    emit("mov", "r71.0<1>:ud r70.0<8;8,1>:ud", 8)
    emit("(W) mov", "acc0.0<1>:f 0x0:f")
    emit("mov", "r112.0<1>:ud r0.0<8;8,1>:ud", 8)
    lines.append("send.ts (8|M0) null r112 null 0x0 0x02000000 {EOT}")
    return "\n".join(lines)+"\n", reads


def generate(iga, work):
    code = "// Generated by experiments/2026-12-29-nuc-igpu-panel-share/panels.py, IGA 12p1.\n"
    translated = []
    for spec in SPECS:
        n, panels, tight, joined = spec
        name = symbol(*spec)
        src, sizes = source(*spec)
        calls = [speed.BLOCK[v] for v in sizes]+[speed.STORE16]*(n*panels)
        raw, lines, rust = assemble.assemble(
            iga, work, name, source=src, counts=(2*n*panels*(1+joined), n*panels, len(sizes)),
            messages=Counter(f"0x{x:08x}" for x in calls), max_bytes=12288)
        check(sum(line.startswith("dp4a ") for line in lines) == 16*n*panels*(1+joined), "dp4a")
        check(len(re.findall("jmpi ", src)) == 1 and len(raw)%16 == 0, "uniform branch")
        check(not any(s.startswith("(W") and "send" in s for s in lines), "unmasked send")
        body = translate.translate(lines, name, iterations=64//(1+joined))
        translated.append(body)
        code += rust
        factor = 9496//panels*64//(1+joined)
        print(f"  {name} loads={factor*len(sizes)} bytes={factor*sum(sizes)} "
              f"weights=194478080 activation={factor*sum(sizes)-194478080}")
    translated.append("static const Program cases[]={")
    for spec in SPECS:
        n, p, t, j = spec
        sym = symbol(*spec)
        translated.append(f'    {{"{sym}", {sym}, {n}, {p}, {int(t)}, {int(j)}}},')
    translated.append("};")
    return code, "\n".join(translated)+"\n"


if __name__ == "__main__":
    a = ArgumentParser(description=__doc__)
    a.add_argument("iga", type=Path)
    a.add_argument("--write", action="store_true")
    a.add_argument("--cpp", type=Path)
    args = a.parse_args()
    with TemporaryDirectory() as tmp:
        code, cpp = generate(args.iga, Path(tmp))
    if args.cpp:
        args.cpp.write_text(cpp)
    if args.write:
        DEST.write_text(code)
    elif DEST.read_text() != code:
        sys.exit("new assembly differs from Rust")
