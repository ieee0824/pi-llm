"""Fixed Gen12LP projection shaders. One workgroup per eight vocabulary rows."""
import argparse
from pathlib import Path
import re
import tempfile
import assemble

DEST = assemble.DEST.with_name("head_words.rs")
WEIGHTS = 0x04000000
RESULTS = 0x10000000
INPUT = 0x10800000
GROUPS = 18992


def source(byte):
    code = []

    def emit(op, args, n=8, suffix=""):
        code.append(f"{op} ({n}|M0) {args} {suffix}".rstrip())

    def scalar(op, dst, a, b):
        emit(op, f"r{dst}.0<1>:ud r{a}.0<0;1,0>:ud {b}:ud", 1)

    def read(dst, addr, offset, base):
        emit("add", f"r{addr}.0<1>:ud r{offset}.0<8;8,1>:ud 0x{base:08x}:ud")
        emit("send.dc1", f"r{dst} r{addr} null 0x0 0x02106eff")

    # r0.1 is the workgroup. r1.0 is the 3-bit slot selected by the IDD.
    # Each slot has separate input and output pages. Clamp even for an
    # accidentally oversized dispatch. No shader address uses model data.
    emit("sel", f"(lt)f0.0 r3.0<1>:ud r0.1<0;1,0>:ud {GROUPS-1}:ud", 1)
    scalar("and", 4, 1, 7)
    emit("mov", "r10.0<1>:uw 0x76543210:uv")
    emit("mov", "r5.0<1>:ud r10.0<8;8,1>:uw")
    emit("shl", "r5.0<1>:ud r5.0<8;8,1>:ud 2:ud")
    # Eight consecutive result addresses per group.
    scalar("shl", 11, 3, 5)
    scalar("shl", 12, 4, 20)
    emit("add", "r6.0<1>:ud r5.0<8;8,1>:ud r11.0<0;1,0>:ud")
    emit("add", "r6.0<1>:ud r6.0<8;8,1>:ud r12.0<0;1,0>:ud")
    # Activations: 8192 bytes per slot, 96 bytes per column group.
    scalar("shl", 12, 4, 13)
    emit("add", "r7.0<1>:ud r5.0<8;8,1>:ud r12.0<0;1,0>:ud")
    # Shared CPU format: 20480 bytes per 16 rows, 320 per group.
    scalar("and", 11, 11, 32)
    emit("add", "r8.0<1>:ud r5.0<8;8,1>:ud r11.0<0;1,0>:ud")
    scalar("shr", 12, 3, 1)
    scalar("shl", 13, 12, 14)
    scalar("shl", 14, 12, 12)
    emit("add", "r8.0<1>:ud r8.0<8;8,1>:ud r13.0<0;1,0>:ud")
    emit("add", "r8.0<1>:ud r8.0<8;8,1>:ud r14.0<0;1,0>:ud")
    emit("mov", "r9.0<1>:d 64:d", 1)
    emit("mov", "r50.0<1>:f 0x0:f")
    code.append("group_loop:")
    for i in range(5):
        read(20+i, 60+i, 8, WEIGHTS+64*i)
    for i in range(3):
        read(25+i, 65+i, 7, INPUT+32*i)

    if byte:
        # For each octet, low nibbles are columns 0,4,1,5 and high nibbles
        # are columns 2,6,3,7. CPU supplies each set of four x values as
        # an unsigned low-byte vector and a signed high-byte vector.
        for dst in (35, 36, 37, 38):
            emit("mov", f"r{dst}.0<1>:d 0:d")
        for i in range(4):
            emit("and", f"r32.0<1>:ud r{20+i}.0<8;8,1>:ud 0x0f0f0f0f:ud")
            emit("shr", f"r33.0<1>:ud r{20+i}.0<8;8,1>:ud 4:ud")
            emit("and", "r33.0<1>:ud r33.0<8;8,1>:ud 0x0f0f0f0f:ud")
            for j in range(2):
                for plane, typ in enumerate(("ud", "d")):
                    dst = 35 + j*2 + plane
                    emit("dp4a", f"r{dst}.0<1>:d r{dst}.0<1;1>:d r{32+j}.0<1;1>:d r{25+plane}.{i*2+j}<0>:{typ}")
        emit("add", "r35.0<1>:d r35.0<8;8,1>:d r37.0<8;8,1>:d")
        emit("add", "r36.0<1>:d r36.0<8;8,1>:d r38.0<8;8,1>:d")
        emit("shl", "r36.0<1>:d r36.0<8;8,1>:d 8:ud")
        emit("add", "r30.0<1>:d r35.0<8;8,1>:d r36.0<8;8,1>:d")
        emit("add", "r30.0<1>:d r30.0<8;8,1>:d r27.1<0;1,0>:d")
    else:
        emit("mov", "r30.0<1>:d 0:d")
        for i in range(4):
            for j in range(4):
                if j:
                    emit("shr", f"r{20+i}.0<1>:ud r{20+i}.0<8;8,1>:ud 4:ud")
                emit("and", f"r32.0<1>:ud r{20+i}.0<8;8,1>:ud 0x000f000f:ud")
                emit("(W) add", "r32.0<1>:w r32.0<16;16,1>:w -8:w", 16)
                for k in range(2):
                    lane = 8*i+2*j+k
                    emit("mul", f"r33.0<1>:d r32.{k}<16;8,2>:w r{25+lane//16}.{lane%16}<0;1,0>:w")
                    emit("add", "r30.0<1>:d r30.0<8;8,1>:d r33.0<8;8,1>:d")

    emit("mov", "r31.0<1>:f r30.0<8;8,1>:d")
    emit("mul", "r31.0<1>:f r31.0<8;8,1>:f r27.0<0;1,0>:f")
    emit("mul", "r31.0<1>:f r31.0<8;8,1>:f r24.0<8;8,1>:f")
    emit("add", "r50.0<1>:f r50.0<8;8,1>:f r31.0<8;8,1>:f")
    emit("add", "r8.0<1>:ud r8.0<8;8,1>:ud 320:ud")
    emit("add", "r7.0<1>:ud r7.0<8;8,1>:ud 96:ud")
    emit("add", "(ne)f0.0 r9.0<1>:d r9.0<0;1,0>:d -1:d", 1)
    emit("(W&f0.0) jmpi", "group_loop", 1)
    emit("add", f"r72.0<1>:ud r6.0<8;8,1>:ud 0x{RESULTS:08x}:ud")
    emit("mov", "r73.0<1>:ud r50.0<8;8,1>:ud")
    emit("send.dc1", "null r72 null 0x0 0x04026eff")
    emit("send.dc0", "r70 r0 null 0x0 0x0219e000")
    emit("mov", "r71.0<1>:ud r70.0<8;8,1>:ud")
    emit("(W) mov", "acc0.0<1>:f 0x0:f", 16)
    emit("mov", "r112.0<1>:ud r0.0<8;8,1>:ud")
    emit("send.ts", "null r112 null 0x0 0x02000000", 8, "{EOT}")
    return "\n".join(code)+"\n"


def build(iga, tmp, byte):
    name = "BYTE" if byte else "WORD"
    raw, lines, text = assemble.assemble(iga, tmp, name, source=source(byte),
                                         counts=(2 if byte else 34, 1, 8))
    if len(raw)+128 > 4096:
        raise ValueError("shader exceeds guarded page")
    if sum(s.startswith("dp4a ") for s in lines) != 16 * byte:
        raise ValueError("bad dp4a count")
    branches = [s for s in lines if "jmpi" in s]
    if len(branches) != 1 or not branches[0].startswith("(W&f0.0) jmpi L"):
        raise ValueError("expected uniform backedge")
    dst = int(re.search(r"jmpi L(\d+)", branches[0])[1])
    if dst % 16 or "r60.0<1>:ud" not in lines[dst//16]:
        raise ValueError("backedge not at start of group")
    if any(s.startswith("(W") and "send" in s for s in lines):
        raise ValueError("unmasked send")
    return raw, lines, text


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("iga", type=Path)
    p.add_argument("--write", action="store_true")
    args = p.parse_args()
    rust = "// Generated by experiments/2026-12-28-nuc-igpu-uefi/head_asm.py with IGA 12p1.\n"
    with tempfile.TemporaryDirectory() as d:
        for byte in (False, True):
            rust += build(args.iga.resolve(), Path(d), byte)[2]
    if args.write:
        DEST.write_text(rust)
    elif DEST.read_text() != rust:
        raise SystemExit("projection binary differs from IGA output")
