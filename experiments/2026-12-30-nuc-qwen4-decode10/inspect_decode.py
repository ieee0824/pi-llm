"""Inspect actual Q4_K kernels in the linked UEFI image. No runtime address assumptions."""
import argparse
from collections import Counter
from hashlib import sha256
import json
from pathlib import Path
import re
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent.parent / "2026-12-30-nuc-qwen4-q8"))
from image import loops, require


def inspect(text):
    candidates = {}
    for body in loops(text, max_span=400):
        counts = Counter(op for _, op, _ in body)
        widths = Counter(arg[:3] for _, op, arg in body if op == "vpmaddubsw")
        if counts["vpdpwssd"] != 8 or counts["vcvtdq2ps"] != 2:
            continue
        if widths == {"zmm": 16} and counts["vpermw"] == 16:
            name = "direct-four"
        elif widths == {"ymm": 8} and counts["vpbroadcastw"] == 8:
            name = "single-row"
        else:
            continue
        if name not in candidates or len(body) < len(candidates[name]):
            candidates[name] = body
    require(set(candidates) == {"single-row", "direct-four"}, "review the generated Q4_K loops")
    result = {}
    for name, body in candidates.items():
        counts = Counter(op for _, op, _ in body)
        rsp = sum(bool(re.search(r"\brsp\b", arg)) for _, _, arg in body)
        fma = [op for _, op, _ in body if op.startswith(("vfm", "vfnm"))]
        require(not any(op.startswith("call") for op in counts), "unexpected out-of-line call")
        if name == "direct-four":
            require(rsp == 0 and counts["vpmaddwd"] == 9 and counts["vpcompressd"] == 3
                    and counts["vcvtph2ps"] == 1, "review direct reductions and spills")
            require(fma == ["vfnmadd213ps", "vfmadd213ps"], "review packed bias/dot order")
        else:
            require(fma == ["vfmadd213ss"]*2, "review scalar bias/dot order")
        result[name] = dict(first=hex(body[0][0]), last=hex(body[-1][0]), static=len(body),
                            rsp_operands=rsp, instructions=dict(sorted(counts.items())))
    return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("image", type=Path)
    path = parser.parse_args().image
    text = subprocess.check_output(["llvm-objdump", "-d", "--no-show-raw-insn",
                                    "-M", "intel", path], text=True)
    print(json.dumps(dict(sha256=sha256(path.read_bytes()).hexdigest(), loops=inspect(text)),
                     indent=2, sort_keys=True))
