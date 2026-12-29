"""Fixed Tiger Lake 12p1 kernels for the QW41 C projection speed study."""
import argparse
from collections import Counter
from pathlib import Path
import re
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-28-nuc-igpu-uefi"))
import assemble
import head_asm as head

DEST = head.DEST.with_name("head") / "speed_words.rs"
NAMES = ("GROUP8", "XOR8", "WIDE16", "BLOCK16", "PIPE16", "PAIR32")
# The first 8 one-MiB slots, and the input at 0x10800000, are unchanged.
EXT = 0x10a00000
ROWS = 151936
LOAD8, STORE8 = 0x02106eff, 0x04026eff
LOAD16, STORE16 = 0x04205eff, 0x08025eff
# A32 MH_A32_GO. Header present. OW2/4/8, response of 1/2/4 GRFs.
BLOCK = {32: 0x021802ff, 64: 0x022803ff, 128: 0x024804ff}


def source(name):
    stripe = name in ("STRIPE", "SWEEP")
    if name not in NAMES and not stripe:
        raise ValueError(name)
    checksum, pair, pipe = name == "XOR8", name == "PAIR32", name == "PIPE16"
    block = pair or pipe or stripe or name == "BLOCK16"
    width = 8 if name in ("GROUP8", "XOR8") else 16
    repeats = 2 if pipe or pair else 1
    threads = 4 if pair else 8
    stride = 2 if pipe else 1
    size = width * (2 if pair else 1)
    code = []

    def emit(op, args, n=width):
        code.append(f"{op} ({n}|M0) {args}")

    def scalar(op, dst, a, b):
        emit(op, f"r{dst}.0<1>:ud r{a}.0<0;1,0>:ud {b}:ud", 1)

    def vector(op, dst, a, b, t="ud", n=width):
        emit(op, f"r{dst}.0<1>:{t} r{a}.0<8;8,1>:{t} {b}", n)

    def surface(dst, header, base, offset, n):
        vector("add", header, base, f"0x{offset:08x}:ud", n=n)
        desc = LOAD16 if n == 16 else LOAD8
        emit("send.dc1", f"r{dst} r{header} null 0x0 0x{desc:08x}", n)

    def contiguous(dst, header, base, offset, count):
        # All 7 reserved/header fields start at 0 and never change.
        assert offset % 16 == 0
        emit("add", f"r{header}.2<1>:ud r{base}.0<0;1,0>:ud 0x{offset//16:08x}:ud", 1)
        emit("send.dc0", f"r{dst} r{header} null 0x0 0x{BLOCK[count]:08x}", 16)

    # r1.0 extended result slot, r1.1 local thread, r1.2 panel mask.
    # Bound global and local indices independently. Addresses never depend on weights.
    groups = ROWS // size // threads
    emit("sel", f"(lt)f0.0 r3.0<1>:ud r0.1<0;1,0>:ud {groups-1}:ud", 1)
    scalar("shl", 3, 3, 2 if pair else 3)
    emit("and", f"r4.0<1>:ud r1.1<0;1,0>:ud {threads-1}:ud", 1)
    emit("add", "r3.0<1>:ud r3.0<0;1,0>:ud r4.0<0;1,0>:ud", 1)
    if name == "STRIPE":
        # Only slots 52..55 of the extended schedule are addressable.
        scalar("and", 4, 1, 3)
        scalar("add", 4, 4, 52)
    else:
        scalar("and", 4, 1, 31)
    emit("mov", "r14.0<1>:uw 0x76543210:uv", 8)
    if width == 16:
        emit("mov", "r14.8<1>:uw 0xfedcba98:uv", 8)
    emit("mov", "r16.0<1>:ud r14.0<8;8,1>:uw")
    vector("shl", 16, 16, "2:ud")
    scalar("shl", 12, 3, {8: 5, 16: 6, 32: 7}[size])
    scalar("shl", 13, 4, 20)
    vector("add", 6, 16, "r12.0<0;1,0>:ud")
    vector("add", 6, 6, "r13.0<0;1,0>:ud")
    scalar("and", 13, 4, 3)  # position
    scalar("shl", 13, 13, 9 if block else 13)
    if block:
        scalar("add", 10, 13, 0)
    else:
        vector("add", 10, 16, "r13.0<0;1,0>:ud", n=8)
    if width == 8:
        scalar("and", 12, 12, 32)
        scalar("shr", 3, 3, 1)
    elif pair:
        scalar("shl", 3, 3, 1)
    if stripe:
        # Group of eight panels. Keep half the local lane stride (4 OW)
        # in r8 and the other half in the first two message offsets.
        if name == "SWEEP":
            # Fold only the weight reads. The store address in r6 is final.
            emit("and", "r3.0<1>:ud r3.0<0;1,0>:ud r1.2<0;1,0>:ud", 1)
        scalar("and", 12, 3, 7)
        scalar("shl", 12, 12, 2)
        scalar("and", 3, 3, 0xfffffff8)
    else:
        emit("and", "r3.0<1>:ud r3.0<0;1,0>:ud r1.2<0;1,0>:ud", 1)
    # One 16-row panel covers 20480 B, or 1280 OWords.
    scalar("shl", 8, 3, 10 if block else 14)
    scalar("shl", 13, 3, 8 if block else 12)
    emit("add", "r8.0<1>:ud r8.0<0;1,0>:ud r13.0<0;1,0>:ud", 1)
    if stripe:
        emit("add", "r8.0<1>:ud r8.0<0;1,0>:ud r12.0<0;1,0>:ud", 1)
        scalar("add", 18, 12, 0x18000000//16)
        scalar("add", 19, 18, 1024//16)
    if block:
        for header in range(80, 80 + repeats*5):
            emit("mov", f"r{header}.0<1>:ud 0:ud", 8)
    else:
        # Use a separate scalar to avoid overlapping a broadcast source.
        scalar("add", 13, 8, 0)
        vector("add", 8, 16, "r13.0<0;1,0>:ud")
        if width == 8:
            vector("add", 8, 8, "r12.0<0;1,0>:ud")
    emit("mov", f"r2.0<1>:d {64//stride}:d", 1)
    emit("mov", "r62.0<1>:f 0x0:f")
    if pair:
        emit("mov", "r64.0<1>:f 0x0:f")

    code.append("group_loop:")
    for k in range(repeats):
        w = 20 + 14*k
        x = w + 10
        if block:
            if stripe:
                for i in range(2):
                    emit("add", f"r{80+i}.2<1>:ud r8.0<0;1,0>:ud r{18+i}.0<0;1,0>:ud", 1)
                    emit("send.dc0", f"r{w+4*i} r{80+i} null 0x0 0x{BLOCK[128]:08x}", 16)
                contiguous(w+8, 82, 8, 0x18000000+2048, 64)
            else:
                start = head.WEIGHTS + k*(20480 if pair else 320)
                for i, count in enumerate((128, 128, 64)):
                    contiguous(w+4*i, 80+5*k+i, 8, start+128*i, count)
            if k == 0 or not pair:
                for i, count in enumerate((64, 32)):
                    contiguous(x+i*2, 83+5*k+i, 10, head.INPUT+k*96+i*64, count)
        else:
            for i in range(5):
                surface(w+i*(width//8), 80+2*i, 8, head.WEIGHTS+64*i, width)
            for i in range(3):
                surface(x+i, 90+i, 10, head.INPUT+32*i, 8)

    # Keep the two signedness planes and every FP32 rounding point in the original order.
    for k in range(repeats):
        w, x = 20 + 14*k, 30 + (0 if pair else 14*k)
        acc = 62 + (2*k if pair else 0)
        if checksum:
            for src in [*range(w, w+5), *range(x, x+3)]:
                vector("xor", acc, acc, f"r{src}.0<8;8,1>:ud")
            continue
        for dst in (52, 54, 56, 58):
            emit("mov", f"r{dst}.0<1>:d 0:d")
        for i in range(4):
            s = w + i*(width//8)
            vector("and", 48, s, "0x0f0f0f0f:ud")
            vector("shr", 50, s, "4:ud")
            vector("and", 50, 50, "0x0f0f0f0f:ud")
            for j in range(2):
                for plane, typ in enumerate(("ud", "d")):
                    dst = 52 + 4*j + 2*plane
                    emit("dp4a", f"r{dst}.0<1>:d r{dst}.0<1;1>:d "
                         f"r{48+2*j}.0<1;1>:d r{x+plane}.{i*2+j}<0>:{typ}")
        vector("add", 52, 52, "r56.0<8;8,1>:d", "d")
        vector("add", 54, 54, "r58.0<8;8,1>:d", "d")
        vector("shl", 54, 54, "8:ud", "d")
        vector("add", 52, 52, "r54.0<8;8,1>:d", "d")
        vector("add", 52, 52, f"r{x+2}.1<0;1,0>:d", "d")
        emit("mov", "r60.0<1>:f r52.0<8;8,1>:d")
        vector("mul", 60, 60, f"r{x+2}.0<0;1,0>:f", "f")
        vector("mul", 60, 60, f"r{w+width//2}.0<8;8,1>:f", "f")
        vector("add", acc, acc, "r60.0<8;8,1>:f", "f")
    if block:
        scalar("add", 8, 8, 160 if stripe else stride*20)
        scalar("add", 10, 10, stride*6)
    else:
        vector("add", 8, 8, "320:ud")
        vector("add", 10, 10, "96:ud", n=8)
    emit("add", "(ne)f0.0 r2.0<1>:d r2.0<0;1,0>:d -1:d", 1)
    emit("(W&f0.0) jmpi", "group_loop", 1)
    for k in range(1+int(pair)):
        header = 72+4*k
        vector("add", header, 6, f"0x{EXT+k*64:08x}:ud")
        emit("mov", f"r{header+width//8}.0<1>:ud r{62+k*2}.0<8;8,1>:ud")
        desc = STORE16 if width == 16 else STORE8
        emit("send.dc1", f"null r{header} null 0x0 0x{desc:08x}")
    emit("send.dc0", "r70 r0 null 0x0 0x0219e000", 8)
    emit("mov", "r71.0<1>:ud r70.0<8;8,1>:ud", 8)
    emit("(W) mov", "acc0.0<1>:f 0x0:f", 16)
    emit("mov", "r112.0<1>:ud r0.0<8;8,1>:ud", 8)
    code.append("send.ts (8|M0) null r112 null 0x0 0x02000000 {EOT}")
    return "\n".join(code)+"\n"


def build(iga, tmp, name):
    # Independent inventory for each fixed program.
    messages = {
        "GROUP8": [LOAD8]*8 + [STORE8],
        "XOR8": [LOAD8]*8 + [STORE8],
        "WIDE16": [LOAD16]*5 + [LOAD8]*3 + [STORE16],
        "BLOCK16": [BLOCK[k] for k in (128, 128, 64, 64, 32)] + [STORE16],
        "STRIPE": [BLOCK[k] for k in (128, 128, 64, 64, 32)] + [STORE16],
        "SWEEP": [BLOCK[k] for k in (128, 128, 64, 64, 32)] + [STORE16],
        "PIPE16": [BLOCK[k] for k in (128, 128, 64, 64, 32)]*2 + [STORE16],
        "PAIR32": [BLOCK[k] for k in (128, 128, 64, 64, 32, 128, 128, 64)] + [STORE16]*2,
    }[name]
    dots = 0 if name == "XOR8" else 2 if name in ("PIPE16", "PAIR32") else 1
    stores = 1 + int(name == "PAIR32")
    raw, lines, rust = assemble.assemble(
        iga, tmp, name, source=source(name), counts=(2*dots, stores, len(messages)-stores),
        messages=Counter(f"0x{v:08x}" for v in messages))
    if sum(s.startswith("dp4a ") for s in lines) != dots*16:
        raise ValueError("unexpected integer dot product count")
    jumps = [s for s in lines if "jmpi" in s]
    if len(jumps) != 1 or not jumps[0].startswith("(W&f0.0) jmpi L"):
        raise ValueError("expected one uniform loop")
    dst = int(re.search(r"jmpi L(\d+)", jumps[0])[1])
    if dst % 16 or "r80." not in lines[dst//16]:
        raise ValueError("loop must start at first address calculation")
    if any(s.startswith("(W") and "send" in s for s in lines):
        raise ValueError("unmasked send")
    return raw, lines, rust


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("iga", type=Path)
    p.add_argument("--write", action="store_true")
    args = p.parse_args()
    rust = "// Generated by experiments/2026-12-28-nuc-igpu-speed/speed_asm.py with IGA 12p1.\n"
    with tempfile.TemporaryDirectory() as d:
        for name in NAMES:
            rust += build(args.iga.resolve(), Path(d), name)[2]
    if args.write:
        DEST.write_text(rust)
    elif DEST.read_text() != rust:
        raise SystemExit("fixed shader bytes differ from IGA output")
