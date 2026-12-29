"""Generate and audit the fixed TGL SIMD8 probe with Intel IGA 12p1.

No compiler runs at boot. The embedded instruction stream is generated once,
decoded independently by IGA, and compared byte-for-byte on a later rebuild.
"""
from pathlib import Path
import argparse
import hashlib
import re
import struct
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[2]
DEST = ROOT / "nuc/src/igpu/ring/eu/words.rs"
BASE = 0x780000
INPUT = BASE + 88 * 4096 + 128
OUTPUT = BASE + 93 * 4096 + 128

LEGACY = "8130750b3f3013d1d6ecbb54659445e72c1175c9dc2044366fc6447ae82f0349"
DOTS, TERMS, PAIRS, WEIGHTS, SCALES = [BASE + p * 4096 for p in (69, 70, 71, 89, 94)]
FACTORS = BASE + 88 * 4096 + 512
SCORES = BASE + 93 * 4096 + 512


def program(name):
    legacy = name == "LEGACY"
    code = []

    def emit(op, args, size=8, opts=""):
        code.append(f"{op} ({size}|M0) {args} {opts}".rstrip())

    def read(dst, addr, offsets, base):
        emit("add", f"r{addr}.0<1>:ud r{offsets}.0<8;8,1>:ud 0x{base:08x}:ud")
        emit("send.dc1", f"r{dst} r{addr} null 0x0 0x02106eff")

    def store(reg, offsets, base, src):
        # Two consecutive GRFs, first addresses then data.
        emit("add", f"r{reg}.0<1>:ud r{offsets}.0<8;8,1>:ud 0x{base:08x}:ud")
        emit("mov", f"r{reg+1}.0<1>:ud r{src}.0<8;8,1>:ud")
        emit("send.dc1", f"null r{reg} null 0x0 0x04026eff")

    def dot():
        emit("mov", "r50.0<1>:d 0:d")
        for i in range(4):
            for j in range(4):
                if j:
                    emit("shr", f"r{20+i}.0<1>:ud r{20+i}.0<8;8,1>:ud 4:ud")
                emit("and", f"r24.0<1>:ud r{20+i}.0<8;8,1>:ud 0x000f000f:ud")
                # Two words per live dword. Masking to eight *words* used
                # to silently skip zero-point removal for lanes 4 to 7.
                emit("add" if legacy else "(W) add", "r24.0<1>:w r24.0<16;16,1>:w -8:w", 16)
                for k in range(2):
                    lane = 8*i+2*j+k
                    emit("mul", f"r25.0<1>:d r24.{k}<16;8,2>:w r{1+lane//16}.{lane%16}<0;1,0>:w")
                    emit("add", "r50.0<1>:d r50.0<8;8,1>:d r25.0<8;8,1>:d")

    # r0.1 = GroupID.x. Every address is derived from bounded lane and
    # workgroup IDs, never from the uploaded model or activation words.
    emit("mov", "r10.0<1>:uw 0x76543210:uv")
    emit("mov", "r11.0<1>:ud r10.0<8;8,1>:uw")
    emit("shl", "r11.0<1>:ud r11.0<8;8,1>:ud 2:ud")
    if name == "TILE":
        emit("mov", "r15.0<1>:ud r11.0<8;8,1>:ud")
    emit("and", "r12.0<1>:ud r0.1<0;1,0>:ud 1:ud", 1)
    emit("shl", "r12.0<1>:ud r12.0<0;1,0>:ud 5:ud", 1)
    emit("add", "r11.0<1>:ud r11.0<8;8,1>:ud r12.0<0;1,0>:ud")
    if name in ("LEGACY", "KERNEL"):
        # CURBE r1:r2 contains the 32 signed activations.
        emit("xor", "r13.0<1>:ud r11.0<8;8,1>:ud 0x475055a5:ud")
        for i, reg in enumerate((13, 1, 2)):
            store(60 + 2*i, 11, OUTPUT + 64*i, reg)
        for i in range(4):
            read(20+i, 30+i, 11, INPUT+64*i)
        store(66, 11, OUTPUT+192, 20)
        dot()
        store(68, 11, OUTPUT+256, 50)
    elif name == "TILE":
        # Two SIMD8 groups per 16 rows; 64 independent column groups.
        # r11 = row*4, r15 = lane*4, r16 = (16*g+row)*4.
        emit("shr", "r12.0<1>:ud r0.1<0;1,0>:ud 1:ud", 1)
        emit("and", "r12.0<1>:ud r12.0<0;1,0>:ud 63:ud", 1)
        emit("shl", "r13.0<1>:ud r12.0<0;1,0>:ud 6:ud", 1)
        emit("add", "r16.0<1>:ud r11.0<8;8,1>:ud r13.0<0;1,0>:ud")
        emit("add", "r15.0<1>:ud r15.0<8;8,1>:ud r13.0<0;1,0>:ud")
        emit("shl", "r13.0<1>:ud r12.0<0;1,0>:ud 8:ud", 1)
        emit("add", "r17.0<1>:ud r11.0<8;8,1>:ud r13.0<0;1,0>:ud")
        emit("shl", "r18.0<1>:ud r12.0<0;1,0>:ud 2:ud")
        for i in range(4):
            read(20+i, 30+i, 17, WEIGHTS+64*i)
        read(1, 34, 15, PAIRS)
        read(2, 35, 15, PAIRS+32)
        read(26, 36, 18, FACTORS)
        read(27, 37, 16, SCALES)
        dot()
        store(60, 16, DOTS, 50)
        # Same conversion and two separate multiplies as the CPU.
        emit("mov", "r51.0<1>:f r50.0<8;8,1>:d")
        emit("mul", "r51.0<1>:f r51.0<8;8,1>:f r26.0<8;8,1>:f")
        emit("mul", "r51.0<1>:f r51.0<8;8,1>:f r27.0<8;8,1>:f")
        store(62, 16, TERMS, 51)
    elif name == "SUM":
        emit("mov", "r50.0<1>:f 0x0:f")
        for start in range(0, 64, 8):
            for j in range(8):
                read(20+j, 30+j, 11, TERMS+64*(start+j))
            for j in range(8):
                emit("add", f"r50.0<1>:f r50.0<8;8,1>:f r{20+j}.0<8;8,1>:f")
        store(60, 11, SCORES, 50)
    else:
        raise ValueError(name)
    # TGL Vol.14 pp.52,54. Fence with response, clear the full accumulator.
    emit("send.dc0", "r70 r0 null 0x0 0x0219e000")
    emit("mov", "r71.0<1>:ud r70.0<8;8,1>:ud")
    emit("mov" if legacy else "(W) mov", "acc0.0<1>:f 0x0:f", 16)
    emit("mov", "r112.0<1>:ud r0.0<8;8,1>:ud")
    emit("send.ts", "null r112 null 0x0 0x02000000", 8, "{EOT}")
    return "\n".join(code)+"\n"


def assemble(iga, tmp, name, *, source=None, counts=None, messages=None, max_bytes=4096):
    src = tmp / "dot.asm"
    src.write_text(program(name) if source is None else source)
    binary = tmp / "dot.bin"

    def run(*args):
        result = subprocess.run([str(iga), "-p=12p1", *args], capture_output=True, text=True)
        if result.returncode or result.stderr.strip("\x00\n "):
            raise SystemExit(result.stderr + result.stdout)
        return result.stdout.replace("\x00", "")

    run("-a", "-Xforce-no-compact", "-Xauto-deps", str(src), "-o", str(binary))
    raw = binary.read_bytes()
    decoded = run("-d", str(binary))
    lines = [" ".join(s.split()) for s in decoded.splitlines() if s.strip() and not re.match(r"^L[0-9]+:$", s)]
    if not 0 < len(raw) <= max_bytes or len(raw) % 16 or len(lines) != len(raw)//16:
        raise SystemExit("unexpected instruction size or mark\n" + decoded[-520:])
    mul, stores, loads = counts or {"TILE": (34, 2, 8), "SUM": (0, 1, 64)}.get(name, (32, 5, 4))
    if messages is None:
        messages = {"0x04026eff": stores, "0x02106eff": loads}
    dc0 = sum(n for desc, n in messages.items() if int(desc, 16) & 0x80000)
    if sum(messages.values()) != stores + loads:
        raise ValueError("unexpected message count")
    for op, n in [("mul", mul), ("send.dc1", stores+loads-dc0), ("send.dc0", 1+dc0), ("send.ts", 1)]:
        if sum(bool(re.search(r"(^| )"+re.escape(op)+r" ", s)) for s in lines) != n:
            raise SystemExit("bad count " + op)
    for desc, count in [*messages.items(), ("0x0219E000", 1), ("0x02000000", 1)]:
        if sum(desc.lower() in s.lower() for s in lines) != count:
            raise SystemExit("bad send " + desc)
    if "EOT" not in lines[-1]:
        raise SystemExit("missing EOT")
    digest = hashlib.sha256(raw).hexdigest()
    rows = [f"// {name} SHA-256 {digest}", "#[rustfmt::skip]",
            f"pub(super) const {name}: [u32; {len(raw)//4}] = ["]
    for v, line in zip(struct.iter_unpack("<4I", raw), lines):
        rows.append("    "+", ".join(f"0x{x:08x}" for x in v)+", // "+line)
    rows.append("];")
    print(f"IGA 12p1 {name} instructions={len(lines)} bytes={len(raw)} sha256={digest}")
    return raw, lines, "\n".join(rows)+"\n"


def generate(iga, tmp, legacy):
    old, _, _ = assemble(iga, tmp, "LEGACY")
    if hashlib.sha256(old).hexdigest() != LEGACY:
        raise SystemExit("unable to reproduce the failed probe")
    if legacy:
        return
    output = "// Generated by experiments/2026-12-28-nuc-igpu-uefi/assemble.py with IGA 12p1.\n"
    for name in ("KERNEL", "TILE", "SUM"):
        raw, lines, rust = assemble(iga, tmp, name)
        masked = [i for i, (w,) in enumerate(struct.iter_unpack("<I", raw)) if i % 4 == 0 and w >> 31]
        if any("send" in lines[i//4] for i in masked):
            raise SystemExit("unmasked send")
        if name == "KERNEL":
            changes = [(i, a ^ b) for i, (a, b) in enumerate(zip(old, raw)) if a != b]
            bits = [(16*i+3, 128) for i, s in enumerate(lines) if "r24.0<1>:w" in s or "acc0.0<1>:f" in s]
            if len(old) != len(raw) or len(bits) != 17 or changes != bits:
                raise SystemExit("unexpected binary change: " + str((bits, changes[:20])))
            print("legacy XOR: only MaskCtrl on 16 zero-point subtracts and 1 ACC clear")
        output += rust
    return output


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("iga", type=Path)
    group = p.add_mutually_exclusive_group()
    group.add_argument("--write", action="store_true")
    group.add_argument("--legacy", action="store_true", help="verify the previous failing kernel only")
    args = p.parse_args()
    with tempfile.TemporaryDirectory() as d:
        output = generate(args.iga.resolve(), Path(d), args.legacy)
    if args.write:
        DEST.parent.mkdir(exist_ok=True, parents=True)
        DEST.write_text(output)
    elif not args.legacy and (not DEST.is_file() or DEST.read_text() != output):
        raise SystemExit("assembled shader differs from the checked-in words")
