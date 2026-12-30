"""Verify the pair and quad reductions in a stripped x64 UEFI image."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-30-nuc-qwen4-q8"))
import image
from layout import require


def inspect(asm):
    groups = {}
    for body in image.loops(asm, max_span=240):
        ops = Counter(op for _, op, _ in body)
        if ops["vcvtph2ps"] != 2:
            continue
        wide = Counter(v[:3] for _, op, v in body if op == "vpdpbusd")
        fma = sum(n for op, n in ops.items() if op.startswith("vfmadd"))
        positions = {(16, 4, 8): 2, (32, 8, 16): 4}.get((wide["zmm"], wide["ymm"], fma))
        if positions is None:
            continue
        # Each inner iteration processes two 32-column blocks. The pinned
        # compiler increments a scale index by 8 and uses 4x addressing.
        op, arg = body[-2][1:]
        if op != "cmp" or not re.fullmatch(r"r\w+, 0x[0-9a-f]+", arg):
            continue
        reg, stop = arg.split(", ")
        cols = int(stop, 16) * 8
        require(any(op == "add" and v == f"{reg}, 0x8" for _, op, v in body), "check scale index")
        require(not any(op.startswith("call") or re.search(r"\b(?:rsp|rbp)\b", v)
                        for _, op, v in body), "call or stack traffic in reduction")
        loads = [op for _, op, v in body if "zmmword ptr" in v]
        scales = [v for _, op, v in body if op == "vcvtph2ps" and "xmmword ptr" in v]
        require(len(loads) == 8 and set(loads) <= {"vmovdqu64", "vmovdqu32"}
                and len(scales) == 2, "check packed loads")
        name = f"{positions}x{cols}"
        require(name not in groups, "ambiguous kernel")
        groups[name] = dict(start=hex(body[0][0]), end=hex(body[-1][0]), static=len(body),
                            weight_bytes=64*len(loads) + 16*len(scales),
                            instructions=dict(sorted(ops.items())))
    require(set(groups) == {"2x512", "2x2048", "2x4096", "4x2048"}, "missing kernel")
    return groups


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("efi", type=Path)
    a = p.parse_args()
    asm = subprocess.check_output(["llvm-objdump", "-d", "--no-show-raw-insn", "-M", "intel",
                                   a.efi], text=True)
    print(json.dumps(dict(sha256=hashlib.sha256(a.efi.read_bytes()).hexdigest(),
                          kernels=inspect(asm), previous=image.scan(asm)), indent=2, sort_keys=True))
