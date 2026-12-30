"""Locate the Q8_K converter and the Q4_K x 2 dot loop in a stripped EFI."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "2026-12-30-nuc-qwen4-block4"))
from inspect_loops import image, require


def inspect(asm):
    loops = list(image.loops(asm, max_span=500))
    pair = []
    convert = []
    for b in loops:
        ops = Counter(op for _, op, _ in b)
        if ops["vpmaddubsw"] == ops["vpdpwssd"] == 16 and ops["vpsrlw"] == 4:
            pair.append(b)
        if ops["vpmovsdb"] == 16 and ops["vpmaddubsw"] == 8:
            convert.append(b)
    require(pair and convert, "missing expert loops")
    inner = min(pair, key=len)
    outer = min((b for b in pair if b[0][0] < inner[0][0] and b[-1][0] > inner[-1][0]), key=len)
    prep = min(convert, key=len)
    for loop in (inner, outer, prep):
        require(not any(op.startswith("call") for _, op, _ in loop), "review call")
    dot = [arg.split(", ")[0] for _, op, arg in inner if op == "vpdpwssd"]
    require(len(set(dot)) == 8 and all(r.startswith("ymm") and dot.count(r) == 2
                                      for r in dot), "paired accumulators")
    vectors = [v for _, op, v in inner if op == "vmovdqu" and "ymmword ptr [" in v]
    # Pinned register allocation. Four packed rows and two halves of both
    # inputs. The scales accessed via rdx come from stack scratch.
    require(len(vectors) == 8 and sum("2*r11" in v for v in vectors) == 4
            and all("r11" in v for v in vectors), "review input and weight loads")
    require(not any(re.search(r"\brsp\b", v) for _, _, v in inner)
            and any(op == "lea" and v.startswith("rdx, [rsp + ") for _, op, v in outer)
            and sum(op == "movzx" and "byte ptr [rdx" in v for _, op, v in inner) == 8,
            "review scale scratch or register spills")
    require(("add", "r11, 0x20") in [i[1:] for i in inner]
            and inner[-2][1:] == ("cmp", "r11, 0x80"), "review step and stop")
    require(sum(op == "vcvtps2dq" and "{rn-sae}" in v for _, op, v in prep) == 16,
            "check rounding in converter")

    def describe(b):
        return dict(start=hex(b[0][0]), end=hex(b[-1][0]), static=len(b),
                    instructions=dict(sorted(Counter(op for _, op, _ in b).items())),
                    rsp_operands=sum(bool(re.search(r"\brsp\b", v)) for _, _, v in b))

    return dict(pair_64=describe(inner), pair_256=describe(outer), prepare=describe(prep),
                pair_64_bytes=dict(input=128, packed_weights=128, unpacked_scales=8))


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("efi", type=Path)
    a = p.parse_args()
    asm = subprocess.check_output(["llvm-objdump", "-d", "--no-show-raw-insn", "-M", "intel",
                                   a.efi], text=True)
    print(json.dumps(dict(sha256=hashlib.sha256(a.efi.read_bytes()).hexdigest(),
                          kernels=inspect(asm)), indent=2, sort_keys=True))
